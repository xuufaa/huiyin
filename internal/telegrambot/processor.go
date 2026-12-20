package telegrambot

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xuufaa/huiyin/internal/notify"
	"github.com/xuufaa/huiyin/internal/store"
)

const webhookBodyLimit = 1024 * 1024

type updateStore interface {
	MarkTelegramUpdateProcessed(ctx context.Context, updateID int64, now time.Time) error
	AddAdminReply(ctx context.Context, updateID, chatID, replyToMessageID int64, body string, now time.Time) (bool, error)
	SetConversationStatus(ctx context.Context, updateID, chatID, replyToMessageID int64, status string, now time.Time) (bool, error)
	GetConversationForTelegramReply(ctx context.Context, updateID, chatID, replyToMessageID int64, now time.Time) (store.Conversation, bool, error)
	BindTelegramReplyMessage(ctx context.Context, chatID, parentMessageID, newMessageID int64, now time.Time) error
	TelegramUpdateOffset(ctx context.Context) (int64, error)
}

type pollingAPI interface {
	GetUpdates(ctx context.Context, offset int64, timeoutSeconds int) ([]notify.TelegramUpdate, error)
	DeleteWebhook(ctx context.Context) error
}

type Processor struct {
	store  updateStore
	admins map[int64]struct{}
	sender notify.Sender
	logger *slog.Logger
}

func NewProcessor(database updateStore, adminIDs []int64, sender notify.Sender, logger *slog.Logger) *Processor {
	if logger == nil {
		logger = slog.Default()
	}
	admins := make(map[int64]struct{}, len(adminIDs))
	for _, id := range adminIDs {
		admins[id] = struct{}{}
	}
	return &Processor{store: database, admins: admins, sender: sender, logger: logger}
}

func (p *Processor) Webhook(secret string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !validSecretHeader(secret, r.Header.Get("X-Telegram-Bot-Api-Secret-Token")) {
			http.Error(w, "unauthorized", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, webhookBodyLimit)
		defer r.Body.Close()
		body, err := io.ReadAll(r.Body)
		if err != nil || len(body) > webhookBodyLimit {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		var update notify.TelegramUpdate
		if err := json.Unmarshal(body, &update); err != nil || update.UpdateID < 0 {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if err := p.HandleUpdate(r.Context(), update); err != nil {
			p.logger.Error("Telegram update processing failed", "update_id", update.UpdateID)
			http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func validSecretHeader(expected, provided string) bool {
	if expected == "" || len(expected) != len(provided) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) == 1
}

func (p *Processor) HandleUpdate(ctx context.Context, update notify.TelegramUpdate) error {
	if update.UpdateID < 0 {
		return fmt.Errorf("invalid Telegram update ID")
	}
	message := update.Message
	if message == nil || message.From == nil || message.From.IsBot ||
		message.Chat.Type != "private" || message.Chat.ID != message.From.ID {
		return p.store.MarkTelegramUpdateProcessed(ctx, update.UpdateID, time.Now())
	}
	if _, ok := p.admins[message.From.ID]; !ok {
		return p.store.MarkTelegramUpdateProcessed(ctx, update.UpdateID, time.Now())
	}
	text := strings.TrimSpace(message.Text)
	if text == "" || !utf8.ValidString(text) ||
		utf8.RuneCountInString(text) > 10000 {
		return p.store.MarkTelegramUpdateProcessed(ctx, update.UpdateID, time.Now())
	}

	command := parseCommand(text)
	if command == "/start" || command == "/help" {
		if err := p.store.MarkTelegramUpdateProcessed(ctx, update.UpdateID, time.Now()); err != nil {
			return err
		}
		p.sendAdminMessage(ctx, message.Chat.ID, 0,
			"回复回音的留言通知即可关联会话并回复访客。使用 /show 查看最近消息，或回复通知并发送 /status pending|in_progress|completed|archived 更改状态。")
		return nil
	}
	if message.ReplyToMessage == nil || message.ReplyToMessage.MessageID <= 0 {
		return p.store.MarkTelegramUpdateProcessed(ctx, update.UpdateID, time.Now())
	}
	status, isStatusCommand := parseStatusCommand(text)
	if isStatusCommand {
		if status == "" {
			return p.store.MarkTelegramUpdateProcessed(ctx, update.UpdateID, time.Now())
		}
		applied, err := p.store.SetConversationStatus(ctx, update.UpdateID, message.Chat.ID,
			message.ReplyToMessage.MessageID, status, time.Now())
		if err == nil && applied {
			p.sendAdminMessage(ctx, message.Chat.ID, message.ReplyToMessage.MessageID,
				"状态已更新为："+statusLabel(status))
		}
		return err
	}
	if command == "/show" {
		conversation, found, err := p.store.GetConversationForTelegramReply(ctx, update.UpdateID,
			message.Chat.ID, message.ReplyToMessage.MessageID, time.Now())
		if err != nil {
			return err
		}
		if found {
			p.sendAdminMessage(ctx, message.Chat.ID, message.ReplyToMessage.MessageID, formatConversation(conversation))
		}
		return nil
	}
	if strings.HasPrefix(text, "/") {
		return p.store.MarkTelegramUpdateProcessed(ctx, update.UpdateID, time.Now())
	}
	applied, err := p.store.AddAdminReply(ctx, update.UpdateID, message.Chat.ID,
		message.ReplyToMessage.MessageID, text, time.Now())
	if err == nil && applied {
		p.sendAdminMessage(ctx, message.Chat.ID, message.ReplyToMessage.MessageID, "回复已记录，访客下次查询时可以看到。")
	}
	return err
}

func parseCommand(text string) string {
	fields := strings.Fields(text)
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "/") {
		return ""
	}
	return strings.ToLower(strings.SplitN(fields[0], "@", 2)[0])
}

func parseStatusCommand(text string) (string, bool) {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return "", false
	}
	command := strings.SplitN(fields[0], "@", 2)[0]
	if command != "/status" {
		return "", false
	}
	if len(fields) != 2 {
		return "", true
	}
	switch fields[1] {
	case "pending", "in_progress", "completed", "archived":
		return fields[1], true
	default:
		return "", true
	}
}

func (p *Processor) sendAdminMessage(ctx context.Context, chatID, parentMessageID int64, text string) {
	if p.sender == nil {
		return
	}
	sendCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	messageID, err := p.sender.Send(sendCtx, chatID, text)
	cancel()
	if err != nil {
		p.logger.Error("Telegram administrator response failed")
		return
	}
	if parentMessageID > 0 {
		if err := p.store.BindTelegramReplyMessage(ctx, chatID, parentMessageID, messageID, time.Now()); err != nil {
			p.logger.Error("Telegram administrator response binding failed")
		}
	}
}

func formatConversation(conversation store.Conversation) string {
	status := statusLabel(conversation.Status)
	var builder strings.Builder
	replyRequested := "否"
	if conversation.ReplyRequested {
		replyRequested = "是"
	}
	fmt.Fprintf(&builder, "回音会话 %s\n标题：%s\n状态：%s\n频道：%s\n需要回复：%s\n",
		safeTelegramText(conversation.ID), safeTelegramText(conversation.Title), status,
		safeTelegramText(conversation.ChannelID), replyRequested)
	if conversation.Email != "" {
		fmt.Fprintf(&builder, "访客邮箱：%s\n", safeTelegramText(conversation.Email))
	}
	builder.WriteString("最近最多 25 条消息：\n")
	for _, message := range conversation.Messages {
		sender := "访客"
		if message.Sender == "admin" {
			sender = "管理员"
		}
		fmt.Fprintf(&builder, "\n%s · %s\n%s", sender, message.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"),
			safeTelegramText(message.Body))
		if utf8.RuneCountInString(builder.String()) > 3500 {
			builder.WriteString("\n…其余内容已省略。")
			break
		}
	}
	return truncateTelegramText(builder.String(), 3500)
}

func safeTelegramText(value string) string {
	var builder strings.Builder
	for _, char := range value {
		if char == '\n' || char == '\t' || char >= ' ' {
			builder.WriteRune(char)
		} else {
			builder.WriteByte(' ')
		}
	}
	return builder.String()
}

func truncateTelegramText(value string, maxRunes int) string {
	runes := []rune(value)
	if len(runes) <= maxRunes {
		return value
	}
	return string(runes[:maxRunes-1]) + "…"
}

func statusLabel(status string) string {
	switch status {
	case "pending":
		return "待处理"
	case "in_progress":
		return "处理中"
	case "completed":
		return "已完结"
	case "archived":
		return "已归档"
	default:
		return "未知状态"
	}
}

func (p *Processor) RunPolling(ctx context.Context, api pollingAPI) {
	offset, err := p.store.TelegramUpdateOffset(ctx)
	if err != nil {
		p.logger.Error("read Telegram polling offset failed")
		return
	}
	for {
		if err := api.DeleteWebhook(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			p.logger.Error("Telegram polling could not disable webhook")
			if !wait(ctx, 5*time.Second) {
				return
			}
			continue
		}
		break
	}

	for ctx.Err() == nil {
		updates, err := api.GetUpdates(ctx, offset, 25)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			p.logger.Error("Telegram long polling request failed")
			if !wait(ctx, 2*time.Second) {
				return
			}
			continue
		}
		processingFailed := false
		for _, update := range updates {
			if err := p.HandleUpdate(ctx, update); err != nil {
				if ctx.Err() != nil {
					return
				}
				p.logger.Error("Telegram update processing failed", "update_id", update.UpdateID)
				processingFailed = true
				break
			}
			if update.UpdateID >= offset {
				offset = update.UpdateID + 1
			}
		}
		if processingFailed && !wait(ctx, 2*time.Second) {
			return
		}
	}
}

func wait(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
