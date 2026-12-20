package notify

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"log/slog"

	"github.com/xuufaa/huiyin/internal/store"
)

func TestTelegramSendDoesNotExposeTokenInError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/botprivate-token/sendMessage") {
			t.Errorf("unexpected Telegram endpoint path %q", r.URL.Path)
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("failure"))
	}))
	defer server.Close()

	client := NewTelegram("private-token")
	client.apiBaseURL = server.URL
	client.client = server.Client()
	_, err := client.Send(context.Background(), 1234, "test")
	if err == nil || strings.Contains(err.Error(), "private-token") {
		t.Fatalf("Send error = %v; expected generic error without token", err)
	}
}

func TestTelegramSendReturnsMessageID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/botprivate-token/sendMessage" {
			t.Errorf("unexpected Telegram endpoint path %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":456}}`))
	}))
	defer server.Close()
	client := NewTelegram("private-token")
	client.apiBaseURL = server.URL
	client.client = server.Client()
	messageID, err := client.Send(context.Background(), 1234, "test")
	if err != nil || messageID != 456 {
		t.Fatalf("Send() = %d, %v; want 456, nil", messageID, err)
	}
}

func TestTelegramPollingAndWebhookAPIRequests(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/botprivate-token/getUpdates":
			query := r.URL.Query()
			if query.Get("offset") != "42" || query.Get("timeout") != "25" {
				t.Errorf("unexpected polling query: %v", query)
			}
			var allowed []string
			if err := json.Unmarshal([]byte(query.Get("allowed_updates")), &allowed); err != nil || len(allowed) != 1 || allowed[0] != "message" {
				t.Errorf("unexpected allowed updates: %#v, %v", allowed, err)
			}
			_, _ = w.Write([]byte(`{"ok":true,"result":[{"update_id":42,"message":{"message_id":5,"from":{"id":1234,"is_bot":false},"chat":{"id":1234,"type":"private"},"text":"hello"}}]}`))
		case "/botprivate-token/setWebhook":
			var payload struct {
				URL         string   `json:"url"`
				SecretToken string   `json:"secret_token"`
				Allowed     []string `json:"allowed_updates"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			if payload.URL != "https://huiyin.example/webhooks/telegram" || payload.SecretToken != "webhook-secret" {
				t.Errorf("unexpected webhook config: %#v", payload)
			}
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		case "/botprivate-token/deleteWebhook":
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != `{"drop_pending_updates":false}` {
				t.Errorf("unexpected deleteWebhook body=%s err=%v", body, err)
			}
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		default:
			t.Errorf("unexpected Telegram endpoint path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := NewTelegram("private-token")
	client.apiBaseURL = server.URL
	client.client = server.Client()
	updates, err := client.GetUpdates(context.Background(), 42, 25)
	if err != nil || len(updates) != 1 || updates[0].UpdateID != 42 || updates[0].Message.From.ID != 1234 {
		t.Fatalf("GetUpdates() = %#v, %v", updates, err)
	}
	if err := client.SetWebhook(context.Background(), "https://huiyin.example/webhooks/telegram", "webhook-secret"); err != nil {
		t.Fatal(err)
	}
	if err := client.DeleteWebhook(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestFormatNotificationUsesPlainTextAndNoCredential(t *testing.T) {
	message := FormatNotification(OutboxItem{
		ConversationID: "M20261220-123456",
		ChannelID:      "default",
		Nickname:       "访客",
		Title:          "标题",
		Body:           "第一行\n第二行",
	})
	if !strings.Contains(message, "M20261220-123456") || !strings.Contains(message, "第二行") || !strings.Contains(message, "/status") {
		t.Fatalf("notification missing expected content: %q", message)
	}
	if strings.Contains(message, "凭证") {
		t.Fatalf("notification unexpectedly mentions credentials: %q", message)
	}
}

type fakeOutbox struct {
	items     []store.OutboxItem
	delivered []int64
	failed    []int64
}

func (o *fakeOutbox) DueNotifications(context.Context, time.Time, int) ([]store.OutboxItem, error) {
	return o.items, nil
}

func (o *fakeOutbox) MarkNotificationDelivered(_ context.Context, id, _ int64, _ time.Time) error {
	o.delivered = append(o.delivered, id)
	return nil
}

func (o *fakeOutbox) MarkNotificationFailed(_ context.Context, id int64, _ time.Time, _ string) error {
	o.failed = append(o.failed, id)
	return nil
}

type fakeSender struct {
	recipient int64
	message   string
	err       error
}

func (s *fakeSender) Send(_ context.Context, recipient int64, message string) (int64, error) {
	s.recipient = recipient
	s.message = message
	if s.err != nil {
		return 0, s.err
	}
	return 99, nil
}

func TestDispatchBatchMarksDeliveryAndSchedulesFailure(t *testing.T) {
	outbox := &fakeOutbox{items: []store.OutboxItem{{
		ID:             7,
		RecipientID:    1234,
		ConversationID: "M20261220-123456",
		ChannelID:      "default",
		Nickname:       "访客",
		Title:          "标题",
		Body:           "正文",
	}}}
	sender := &fakeSender{}
	dispatchBatch(context.Background(), outbox, sender, slog.New(slog.NewTextHandler(&strings.Builder{}, nil)))
	if sender.recipient != 1234 || !strings.Contains(sender.message, "正文") {
		t.Fatalf("unexpected Telegram notification recipient=%d message=%q", sender.recipient, sender.message)
	}
	if len(outbox.delivered) != 1 || outbox.delivered[0] != 7 || len(outbox.failed) != 0 {
		t.Fatalf("unexpected delivery updates: %#v", outbox)
	}

	outbox.delivered = nil
	sender.err = errors.New("temporary failure")
	dispatchBatch(context.Background(), outbox, sender, slog.New(slog.NewTextHandler(&strings.Builder{}, nil)))
	if len(outbox.failed) != 1 || outbox.failed[0] != 7 || len(outbox.delivered) != 0 {
		t.Fatalf("failed send was not scheduled for retry: %#v", outbox)
	}
}
