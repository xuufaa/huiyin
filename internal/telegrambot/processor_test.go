package telegrambot

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xuufaa/huiyin/internal/config"
	"github.com/xuufaa/huiyin/internal/notify"
	"github.com/xuufaa/huiyin/internal/store"
)

func TestWebhookAuthenticatesAdminAndAppliesRepliesIdempotently(t *testing.T) {
	database := openBotTestStore(t)
	now := time.Now().UTC()
	if err := database.CreateSubmission(context.Background(), store.Submission{
		ID:             "M20261220-123456",
		CredentialHash: "hash",
		ChannelID:      "default",
		Nickname:       "访客",
		Title:          "问题",
		Email:          "guest@example.test",
		ReplyRequested: true,
		Body:           "初始留言",
		CreatedAt:      now,
		Recipients:     []int64{1234},
	}); err != nil {
		t.Fatal(err)
	}
	items, err := database.DueNotifications(context.Background(), now.Add(time.Second), 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("outbox items=%#v err=%v", items, err)
	}
	if err := database.MarkNotificationDelivered(context.Background(), items[0].ID, 800, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	sender := &fakeAdminSender{nextID: 900}
	processor := NewProcessor(database, []int64{1234}, sender, slog.New(slog.NewTextHandler(&strings.Builder{}, nil)))
	handler := processor.Webhook("a-very-long-random-webhook-secret-value")
	update := notify.TelegramUpdate{
		UpdateID: 100,
		Message: &notify.TelegramMessage{
			MessageID: 810,
			From:      &notify.TelegramUser{ID: 1234},
			Chat:      notify.TelegramChat{ID: 1234, Type: "private"},
			Text:      "管理员回复",
			ReplyToMessage: &notify.TelegramReplyTarget{
				MessageID: 800,
			},
		},
	}

	unauthorized := postUpdate(t, handler, "wrong-secret", update)
	if unauthorized.Code != http.StatusForbidden {
		t.Fatalf("wrong webhook secret status=%d", unauthorized.Code)
	}
	authorized := postUpdate(t, handler, "a-very-long-random-webhook-secret-value", update)
	if authorized.Code != http.StatusNoContent {
		t.Fatalf("authorized webhook status=%d body=%s", authorized.Code, authorized.Body.String())
	}
	duplicate := postUpdate(t, handler, "a-very-long-random-webhook-secret-value", update)
	if duplicate.Code != http.StatusNoContent {
		t.Fatalf("duplicate webhook status=%d body=%s", duplicate.Code, duplicate.Body.String())
	}

	conversation, err := database.GetConversation(context.Background(), "M20261220-123456")
	if err != nil {
		t.Fatal(err)
	}
	if conversation.Status != "in_progress" {
		t.Fatalf("status=%q, want in_progress", conversation.Status)
	}
	messages, err := database.ListMessages(context.Background(), conversation.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 || messages[1].Sender != "admin" || messages[1].Body != "管理员回复" {
		t.Fatalf("unexpected messages after duplicate webhook update: %#v", messages)
	}

	replyToAcknowledgment := update
	replyToAcknowledgment.UpdateID = 101
	replyToAcknowledgment.Message = &notify.TelegramMessage{
		MessageID:      812,
		From:           &notify.TelegramUser{ID: 1234},
		Chat:           notify.TelegramChat{ID: 1234, Type: "private"},
		Text:           "继续补充",
		ReplyToMessage: &notify.TelegramReplyTarget{MessageID: 901},
	}
	response := postUpdate(t, handler, "a-very-long-random-webhook-secret-value", replyToAcknowledgment)
	if response.Code != http.StatusNoContent {
		t.Fatalf("reply-to-acknowledgment status=%d body=%s", response.Code, response.Body.String())
	}

	statusUpdate := update
	statusUpdate.UpdateID = 102
	statusUpdate.Message = &notify.TelegramMessage{
		MessageID:      811,
		From:           &notify.TelegramUser{ID: 1234},
		Chat:           notify.TelegramChat{ID: 1234, Type: "private"},
		Text:           "/status archived",
		ReplyToMessage: &notify.TelegramReplyTarget{MessageID: 800},
	}
	response = postUpdate(t, handler, "a-very-long-random-webhook-secret-value", statusUpdate)
	if response.Code != http.StatusNoContent {
		t.Fatalf("status webhook status=%d body=%s", response.Code, response.Body.String())
	}
	conversation, err = database.GetConversation(context.Background(), "M20261220-123456")
	if err != nil || conversation.Status != "archived" {
		t.Fatalf("archived status=%q err=%v", conversation.Status, err)
	}
	showUpdate := update
	showUpdate.UpdateID = 103
	showUpdate.Message = &notify.TelegramMessage{
		MessageID:      813,
		From:           &notify.TelegramUser{ID: 1234},
		Chat:           notify.TelegramChat{ID: 1234, Type: "private"},
		Text:           "/show",
		ReplyToMessage: &notify.TelegramReplyTarget{MessageID: 800},
	}
	response = postUpdate(t, handler, "a-very-long-random-webhook-secret-value", showUpdate)
	if response.Code != http.StatusNoContent {
		t.Fatalf("show conversation status=%d body=%s", response.Code, response.Body.String())
	}
	if len(sender.messages) != 4 || !strings.Contains(sender.messages[3], "管理员回复") ||
		!strings.Contains(sender.messages[3], "继续补充") || !strings.Contains(sender.messages[3], "guest@example.test") {
		t.Fatalf("admin conversation response missing messages: %#v", sender.messages)
	}
}

func TestWebhookIgnoresNonAdminAndNonPrivateMessages(t *testing.T) {
	database := openBotTestStore(t)
	now := time.Now().UTC()
	if err := database.CreateSubmission(context.Background(), store.Submission{
		ID:             "M20261220-123456",
		CredentialHash: "hash",
		ChannelID:      "default",
		Nickname:       "访客",
		Title:          "问题",
		Body:           "初始留言",
		CreatedAt:      now,
		Recipients:     []int64{1234},
	}); err != nil {
		t.Fatal(err)
	}
	items, err := database.DueNotifications(context.Background(), now.Add(time.Second), 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("outbox items=%#v err=%v", items, err)
	}
	if err := database.MarkNotificationDelivered(context.Background(), items[0].ID, 801, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	processor := NewProcessor(database, []int64{1234}, nil, nil)
	update := notify.TelegramUpdate{
		UpdateID: 200,
		Message: &notify.TelegramMessage{
			MessageID:      820,
			From:           &notify.TelegramUser{ID: 9999},
			Chat:           notify.TelegramChat{ID: 9999, Type: "private"},
			Text:           "非管理员内容",
			ReplyToMessage: &notify.TelegramReplyTarget{MessageID: 801},
		},
	}
	if err := processor.HandleUpdate(context.Background(), update); err != nil {
		t.Fatal(err)
	}
	update.UpdateID = 201
	update.Message.From.ID = 1234
	update.Message.Chat = notify.TelegramChat{ID: -1001, Type: "supergroup"}
	if err := processor.HandleUpdate(context.Background(), update); err != nil {
		t.Fatal(err)
	}
	messages, err := database.ListMessages(context.Background(), "M20261220-123456")
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 {
		t.Fatalf("unauthorized messages were persisted: %#v", messages)
	}
}

func TestPollingUsesDurableOffsetAndRemovesWebhook(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	database := &fakeUpdateStore{offset: 42}
	api := &fakePollingAPI{cancel: cancel}
	processor := NewProcessor(database, nil, nil, nil)
	processor.RunPolling(ctx, api)
	if !api.deletedWebhook {
		t.Fatal("polling did not remove the configured webhook")
	}
	if api.offset != 42 || api.timeout != 25 || api.calls != 1 {
		t.Fatalf("polling call offset=%d timeout=%d calls=%d", api.offset, api.timeout, api.calls)
	}
	if status, ok := parseStatusCommand("/status@huiyin_bot archived"); !ok || status != "archived" {
		t.Fatalf("parseStatusCommand() = %q, %t", status, ok)
	}
	if _, ok := parseStatusCommand("/status completed extra"); !ok {
		t.Fatal("expected malformed /status command to be recognized and safely ignored")
	}
}

type fakeUpdateStore struct {
	offset int64
}

func (s *fakeUpdateStore) MarkTelegramUpdateProcessed(context.Context, int64, time.Time) error {
	return nil
}

func (s *fakeUpdateStore) AddAdminReply(context.Context, int64, int64, int64, string, time.Time) (bool, error) {
	return false, nil
}

func (s *fakeUpdateStore) SetConversationStatus(context.Context, int64, int64, int64, string, time.Time) (bool, error) {
	return false, nil
}

func (s *fakeUpdateStore) GetConversationForTelegramReply(context.Context, int64, int64, int64, time.Time) (store.Conversation, bool, error) {
	return store.Conversation{}, false, nil
}

func (s *fakeUpdateStore) BindTelegramReplyMessage(context.Context, int64, int64, int64, time.Time) error {
	return nil
}

func (s *fakeUpdateStore) TelegramUpdateOffset(context.Context) (int64, error) {
	return s.offset, nil
}

type fakeAdminSender struct {
	nextID   int64
	messages []string
}

func (s *fakeAdminSender) Send(_ context.Context, _ int64, text string) (int64, error) {
	s.nextID++
	s.messages = append(s.messages, text)
	return s.nextID, nil
}

type fakePollingAPI struct {
	cancel         context.CancelFunc
	deletedWebhook bool
	offset         int64
	timeout        int
	calls          int
}

func (a *fakePollingAPI) GetUpdates(_ context.Context, offset int64, timeout int) ([]notify.TelegramUpdate, error) {
	a.offset = offset
	a.timeout = timeout
	a.calls++
	a.cancel()
	return nil, nil
}

func (a *fakePollingAPI) DeleteWebhook(context.Context) error {
	a.deletedWebhook = true
	return nil
}

func openBotTestStore(t *testing.T) *store.Store {
	t.Helper()
	database, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "huiyin.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := database.EnsureChannels(context.Background(), []config.Channel{{ID: "default", Label: "默认"}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})
	return database
}

func postUpdate(t *testing.T, handler http.Handler, secret string, update notify.TelegramUpdate) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(update)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/webhooks/telegram", strings.NewReader(string(body)))
	request.Header.Set("X-Telegram-Bot-Api-Secret-Token", secret)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
