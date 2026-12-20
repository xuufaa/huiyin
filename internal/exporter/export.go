package exporter

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/xuufaa/huiyin/internal/store"
)

type Source interface {
	ExportRecords(context.Context, func(store.ExportRecord) error) error
}

const (
	FormatCSV  = "csv"
	FormatJSON = "json"
)

func Write(ctx context.Context, source Source, format string, output io.Writer) error {
	if source == nil {
		return fmt.Errorf("export source is nil")
	}
	if output == nil {
		return fmt.Errorf("export writer is nil")
	}
	switch strings.ToLower(strings.TrimSpace(format)) {
	case FormatCSV:
		return writeCSV(ctx, source, output)
	case FormatJSON:
		return writeJSON(ctx, source, output)
	default:
		return fmt.Errorf("unsupported export format %q", format)
	}
}

func WriteFile(ctx context.Context, source Source, format, path string) (result error) {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("export output path is empty")
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("create export output: %w", err)
	}
	completed := false
	defer func() {
		if completed {
			return
		}
		_ = file.Close()
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			result = errors.Join(result, fmt.Errorf("remove incomplete export: %w", err))
		}
	}()

	if err := Write(ctx, source, format, file); err != nil {
		return fmt.Errorf("write export: %w", err)
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("sync export output: %w", err)
	}
	if err := file.Chmod(0600); err != nil {
		return fmt.Errorf("secure export output: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close export output: %w", err)
	}
	completed = true
	return nil
}

type exportedConversation struct {
	ID             string    `json:"id"`
	ChannelID      string    `json:"channel_id"`
	ChannelLabel   string    `json:"channel_label"`
	Nickname       string    `json:"nickname"`
	Title          string    `json:"title"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	Email          string    `json:"email,omitempty"`
	ReplyRequested bool      `json:"reply_requested"`
}

type exportedMessage struct {
	Sender    string    `json:"sender"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

func writeJSON(ctx context.Context, source Source, output io.Writer) error {
	if _, err := io.WriteString(output, "["); err != nil {
		return fmt.Errorf("write JSON export: %w", err)
	}
	var currentID string
	conversationOpen := false
	firstConversation := true
	firstMessage := true
	closeConversation := func() error {
		if !conversationOpen {
			return nil
		}
		if _, err := io.WriteString(output, "]}"); err != nil {
			return fmt.Errorf("finish JSON conversation: %w", err)
		}
		conversationOpen = false
		return nil
	}
	openConversation := func(record store.ExportRecord) error {
		if !firstConversation {
			if _, err := io.WriteString(output, ","); err != nil {
				return fmt.Errorf("write JSON conversation separator: %w", err)
			}
		}
		metadata := exportedConversation{
			ID:             record.ConversationID,
			ChannelID:      record.ChannelID,
			ChannelLabel:   record.ChannelLabel,
			Nickname:       record.Nickname,
			Title:          record.Title,
			Status:         record.Status,
			CreatedAt:      record.CreatedAt.UTC(),
			UpdatedAt:      record.UpdatedAt.UTC(),
			Email:          record.Email,
			ReplyRequested: record.ReplyRequested,
		}
		encoded, err := json.Marshal(metadata)
		if err != nil {
			return fmt.Errorf("encode JSON conversation metadata: %w", err)
		}
		if _, err := output.Write(encoded[:len(encoded)-1]); err != nil {
			return fmt.Errorf("write JSON conversation metadata: %w", err)
		}
		if _, err := io.WriteString(output, `,"messages":[`); err != nil {
			return fmt.Errorf("start JSON conversation messages: %w", err)
		}
		currentID = record.ConversationID
		conversationOpen = true
		firstConversation = false
		firstMessage = true
		return nil
	}
	err := source.ExportRecords(ctx, func(record store.ExportRecord) error {
		if !conversationOpen || currentID != record.ConversationID {
			if err := closeConversation(); err != nil {
				return err
			}
			if err := openConversation(record); err != nil {
				return err
			}
		}
		if record.HasMessage {
			message := exportedMessage{
				Sender:    record.MessageSender,
				Body:      record.MessageBody,
				CreatedAt: record.MessageCreatedAt.UTC(),
			}
			if !firstMessage {
				if _, err := io.WriteString(output, ","); err != nil {
					return fmt.Errorf("write JSON message separator: %w", err)
				}
			}
			encoded, err := json.Marshal(message)
			if err != nil {
				return fmt.Errorf("encode JSON message: %w", err)
			}
			if _, err := output.Write(encoded); err != nil {
				return fmt.Errorf("write JSON message: %w", err)
			}
			firstMessage = false
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := closeConversation(); err != nil {
		return err
	}
	if _, err := io.WriteString(output, "]\n"); err != nil {
		return fmt.Errorf("finish JSON export: %w", err)
	}
	return nil
}

func writeCSV(ctx context.Context, source Source, output io.Writer) error {
	if _, err := io.WriteString(output, "\ufeff"); err != nil {
		return fmt.Errorf("write CSV export signature: %w", err)
	}
	writer := csv.NewWriter(output)
	if err := writer.Write([]string{
		"conversation_id", "channel_id", "channel_label", "status",
		"created_at", "updated_at", "nickname", "title", "email",
		"reply_requested", "message_sender", "message_created_at", "message_body",
	}); err != nil {
		return fmt.Errorf("write CSV export header: %w", err)
	}
	exportErr := source.ExportRecords(ctx, func(record store.ExportRecord) error {
		messageSender, messageBody, messageCreatedAt := "", "", ""
		if record.HasMessage {
			messageSender = record.MessageSender
			messageBody = record.MessageBody
			messageCreatedAt = formatTime(record.MessageCreatedAt)
		}
		return writer.Write([]string{
			safeSpreadsheetCell(record.ConversationID),
			safeSpreadsheetCell(record.ChannelID),
			safeSpreadsheetCell(record.ChannelLabel),
			safeSpreadsheetCell(record.Status),
			formatTime(record.CreatedAt),
			formatTime(record.UpdatedAt),
			safeSpreadsheetCell(record.Nickname),
			safeSpreadsheetCell(record.Title),
			safeSpreadsheetCell(record.Email),
			fmt.Sprintf("%t", record.ReplyRequested),
			safeSpreadsheetCell(messageSender),
			messageCreatedAt,
			safeSpreadsheetCell(messageBody),
		})
	})
	writer.Flush()
	if err := writer.Error(); err != nil {
		return fmt.Errorf("write CSV export: %w", err)
	}
	if exportErr != nil {
		return exportErr
	}
	return nil
}

func formatTime(value time.Time) string {
	return value.UTC().Format(time.RFC3339Nano)
}

func safeSpreadsheetCell(value string) string {
	if value == "" {
		return value
	}
	first, _ := utf8.DecodeRuneInString(value)
	if first == '\t' || first == '\r' || first == '\n' {
		return "'" + value
	}
	trimmed := strings.TrimLeftFunc(value, unicode.IsSpace)
	if trimmed == "" {
		return value
	}
	first, _ = utf8.DecodeRuneInString(trimmed)
	if strings.ContainsRune("=+-@", first) {
		return "'" + value
	}
	return value
}
