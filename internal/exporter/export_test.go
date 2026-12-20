package exporter

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xuufaa/huiyin/internal/store"
)

type recordSource []store.ExportRecord

func (s recordSource) ExportRecords(ctx context.Context, visit func(store.ExportRecord) error) error {
	for _, record := range s {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := visit(record); err != nil {
			return err
		}
	}
	return nil
}

type failingSource struct {
	record store.ExportRecord
	err    error
}

func (s failingSource) ExportRecords(_ context.Context, visit func(store.ExportRecord) error) error {
	if err := visit(s.record); err != nil {
		return err
	}
	return s.err
}

func sampleRecords() recordSource {
	createdAt := time.Date(2026, 12, 20, 1, 2, 3, 0, time.FixedZone("CST", 8*60*60))
	return recordSource{
		{
			ConversationID:   "M20261220-123456",
			ChannelID:        "support",
			ChannelLabel:     "售后",
			Nickname:         "访客",
			Title:            "订单问题",
			Status:           "pending",
			CreatedAt:        createdAt,
			UpdatedAt:        createdAt,
			Email:            "guest@example.test",
			ReplyRequested:   true,
			HasMessage:       true,
			MessageSender:    "visitor",
			MessageBody:      "请帮忙",
			MessageCreatedAt: createdAt,
		},
		{
			ConversationID:   "M20261220-123456",
			ChannelID:        "support",
			ChannelLabel:     "售后",
			Nickname:         "访客",
			Title:            "订单问题",
			Status:           "pending",
			CreatedAt:        createdAt,
			UpdatedAt:        createdAt,
			Email:            "guest@example.test",
			ReplyRequested:   true,
			HasMessage:       true,
			MessageSender:    "admin",
			MessageBody:      "已收到",
			MessageCreatedAt: createdAt.Add(time.Minute),
		},
	}
}

func TestWriteJSONGroupsMessagesAndOmitsCredentials(t *testing.T) {
	var output strings.Builder
	if err := Write(context.Background(), sampleRecords(), FormatJSON, &output); err != nil {
		t.Fatal(err)
	}
	var conversations []struct {
		ID       string `json:"id"`
		Email    string `json:"email"`
		Messages []struct {
			Sender string `json:"sender"`
			Body   string `json:"body"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(output.String()), &conversations); err != nil {
		t.Fatal(err)
	}
	if len(conversations) != 1 || conversations[0].ID != "M20261220-123456" ||
		conversations[0].Email != "guest@example.test" || len(conversations[0].Messages) != 2 ||
		conversations[0].Messages[1].Sender != "admin" || conversations[0].Messages[1].Body != "已收到" {
		t.Fatalf("unexpected JSON export structure: %#v", conversations)
	}
	if strings.Contains(output.String(), "credential") || strings.Contains(output.String(), "argon2id") {
		t.Fatal("JSON export unexpectedly contains a credential field")
	}
}

func TestWriteCSVNeutralizesFormulaCells(t *testing.T) {
	records := sampleRecords()
	records[0].Nickname = " =1+1"
	records[0].MessageBody = "\t=HYPERLINK(\"https://example.test\")"

	var output strings.Builder
	if err := Write(context.Background(), records, FormatCSV, &output); err != nil {
		t.Fatal(err)
	}
	csvText := strings.TrimPrefix(output.String(), "\ufeff")
	rows, err := csv.NewReader(strings.NewReader(csvText)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[1][6] != "' =1+1" || rows[1][12] != "'\t=HYPERLINK(\"https://example.test\")" {
		t.Fatalf("spreadsheet formula cells were not neutralized: %#v", rows)
	}
}

func TestWriteFileIsPrivateAndDoesNotOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "export.json")
	if err := WriteFile(context.Background(), sampleRecords(), FormatJSON, path); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("export permissions = %o, want 600", info.Mode().Perm())
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(context.Background(), sampleRecords(), FormatCSV, path); err == nil {
		t.Fatal("expected existing export destination to be rejected")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("existing export destination was modified")
	}
}

func TestWriteFileRemovesPartialOutputOnFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "partial.csv")
	source := failingSource{
		record: sampleRecords()[0],
		err:    errors.New("source failure"),
	}
	if err := WriteFile(context.Background(), source, FormatCSV, path); err == nil {
		t.Fatal("expected source failure to abort export")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial export still exists, stat error=%v", err)
	}
}

func TestWriteEmptyJSONExport(t *testing.T) {
	var output strings.Builder
	if err := Write(context.Background(), recordSource{}, FormatJSON, &output); err != nil {
		t.Fatal(err)
	}
	if output.String() != "[]\n" {
		t.Fatalf("empty JSON export = %q, want []", output.String())
	}
}
