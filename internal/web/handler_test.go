package web

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"github.com/xuufaa/huiyin/internal/config"
	"github.com/xuufaa/huiyin/internal/security"
	"github.com/xuufaa/huiyin/internal/store"
	"github.com/xuufaa/huiyin/internal/turnstile"
)

type fakeVerifier struct {
	err   error
	calls int
}

func (v *fakeVerifier) Verify(context.Context, string) error {
	v.calls++
	return v.err
}

func testHandler(t *testing.T, verifier turnstile.Verifier, limit int) (http.Handler, *store.Store) {
	t.Helper()
	ctx := context.Background()
	database, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}

	if err := database.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := database.EnsureChannels(ctx, []config.Channel{{ID: "default", Label: "默认"}}); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		BrandName:             "惠音测试",
		TurnstileSiteKey:      "public-site-key",
		TurnstileSecret:       "server-secret-at-least-16",
		TelegramBotToken:      "private-bot-token",
		TelegramAdminIDs:      []int64{1234},
		Channels:              []config.Channel{{ID: "default", Label: "默认"}},
		SubmissionLimit:       limit,
		SubmissionLimitWindow: time.Minute,
		ConversationLimit:     20,
		ConversationWindow:    10 * time.Minute,
	}
	handler, err := NewHandler(cfg, database, verifier, nil, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})
	return handler, database
}

func TestSubmitPersistsAndReturnsOneTimeCredential(t *testing.T) {
	verifier := &fakeVerifier{}
	handler, database := testHandler(t, verifier, 5)
	payload, err := json.Marshal(map[string]any{
		"nickname":       "访客",
		"title":          "问题咨询",
		"body":           "请联系我",
		"email":          "guest@example.test",
		"replyRequested": true,
		"channel":        "default",
		"turnstileToken": "token",
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/conversations", bytes.NewReader(payload))
	request.RemoteAddr = "203.0.113.4:1234"
	request.Header.Set("Content-Type", "application/json")
	request.Host = "huiyin.example"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", response.Header().Get("Cache-Control"))
	}
	var result struct {
		ID         string `json:"id"`
		Credential string `json:"credential"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.ID == "" || len(result.Credential) != 12 {
		t.Fatalf("unexpected submission response: %#v", result)
	}
	count, err := database.CountConversations(context.Background())
	if err != nil || count != 1 {
		t.Fatalf("conversation count = %d, %v; want 1", count, err)
	}
	if verifier.calls != 1 {
		t.Fatalf("Turnstile calls = %d, want 1", verifier.calls)
	}
}

func TestVisitorCanLookUpAndContinueConversationWithBothCredentials(t *testing.T) {
	handler, database := testHandler(t, &fakeVerifier{}, 5)
	submission := map[string]any{
		"nickname": "访客", "title": "问题咨询", "body": "初始留言", "email": "guest@example.test",
		"channel": "default", "turnstileToken": "token",
	}
	submitResponse := postJSON(t, handler, "/api/v1/conversations", "203.0.113.40:1234", submission)
	if submitResponse.Code != http.StatusCreated {
		t.Fatalf("submit status=%d body=%s", submitResponse.Code, submitResponse.Body.String())
	}
	var credentials struct {
		ID         string `json:"id"`
		Credential string `json:"credential"`
	}
	if err := json.Unmarshal(submitResponse.Body.Bytes(), &credentials); err != nil {
		t.Fatal(err)
	}

	lookup := postJSON(t, handler, "/api/v1/conversations/lookup", "203.0.113.40:1234", map[string]string{
		"id": credentials.ID, "credential": credentials.Credential,
	})
	if lookup.Code != http.StatusOK {
		t.Fatalf("lookup status=%d body=%s", lookup.Code, lookup.Body.String())
	}
	var conversation store.Conversation
	if err := json.Unmarshal(lookup.Body.Bytes(), &conversation); err != nil {
		t.Fatal(err)
	}
	if conversation.ID != credentials.ID || len(conversation.Messages) != 1 || conversation.Messages[0].Body != "初始留言" {
		t.Fatalf("unexpected lookup conversation: %#v", conversation)
	}
	if bytes.Contains(lookup.Body.Bytes(), []byte("credentialHash")) || bytes.Contains(lookup.Body.Bytes(), []byte("argon2id")) {
		t.Fatal("lookup response exposed credential hash")
	}
	if bytes.Contains(lookup.Body.Bytes(), []byte("guest@example.test")) {
		t.Fatal("lookup response unexpectedly included the stored email address")
	}

	appended := postJSON(t, handler, "/api/v1/conversations/messages", "203.0.113.40:1234", map[string]string{
		"id": credentials.ID, "credential": credentials.Credential, "body": "补充问题",
	})
	if appended.Code != http.StatusCreated {
		t.Fatalf("append status=%d body=%s", appended.Code, appended.Body.String())
	}
	if err := json.Unmarshal(appended.Body.Bytes(), &conversation); err != nil {
		t.Fatal(err)
	}
	if len(conversation.Messages) != 2 || conversation.Messages[1].Sender != "visitor" || conversation.Messages[1].Body != "补充问题" {
		t.Fatalf("unexpected conversation after append: %#v", conversation.Messages)
	}
	items, err := database.DueNotifications(context.Background(), time.Now().Add(time.Minute), 10)
	if err != nil || len(items) != 2 || items[1].Body != "补充问题" {
		t.Fatalf("visitor reply outbox=%#v err=%v", items, err)
	}
}

func TestLookupUsesSameUnauthorizedResponseForUnknownIDAndWrongCredential(t *testing.T) {
	handler, _ := testHandler(t, &fakeVerifier{}, 5)
	validID, err := security.GenerateConversationID(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	wrongID := "M20261220-ABCDEFGH"
	if wrongID == validID {
		wrongID = "M20261220-JKLMNPQR"
	}
	wrongCredential := "AAAAAAAAAAAA"
	wrong := postJSON(t, handler, "/api/v1/conversations/lookup", "203.0.113.41:1234", map[string]string{
		"id": validID, "credential": wrongCredential,
	})
	missing := postJSON(t, handler, "/api/v1/conversations/lookup", "203.0.113.41:1234", map[string]string{
		"id": wrongID, "credential": wrongCredential,
	})
	if wrong.Code != http.StatusUnauthorized || missing.Code != http.StatusUnauthorized {
		t.Fatalf("wrong credential status=%d missing ID status=%d", wrong.Code, missing.Code)
	}
	if wrong.Body.String() != missing.Body.String() {
		t.Fatalf("unauthorized responses differ: wrong=%s missing=%s", wrong.Body.String(), missing.Body.String())
	}
}

func TestArchivedConversationCannotReceiveVisitorMessages(t *testing.T) {
	handler, database := testHandler(t, &fakeVerifier{}, 5)
	submit := postJSON(t, handler, "/api/v1/conversations", "203.0.113.42:1234", map[string]string{
		"nickname": "访客", "title": "问题", "body": "初始", "channel": "default", "turnstileToken": "token",
	})
	var credentials struct {
		ID         string `json:"id"`
		Credential string `json:"credential"`
	}
	if err := json.Unmarshal(submit.Body.Bytes(), &credentials); err != nil {
		t.Fatal(err)
	}
	items, err := database.DueNotifications(context.Background(), time.Now().Add(time.Minute), 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("initial notifications=%#v err=%v", items, err)
	}
	if err := database.MarkNotificationDelivered(context.Background(), items[0].ID, 99, time.Now()); err != nil {
		t.Fatal(err)
	}
	if applied, err := database.SetConversationStatus(context.Background(), 1, 1234, 99, "archived", time.Now()); err != nil || !applied {
		t.Fatalf("archive applied=%t err=%v", applied, err)
	}
	response := postJSON(t, handler, "/api/v1/conversations/messages", "203.0.113.42:1234", map[string]string{
		"id": credentials.ID, "credential": credentials.Credential, "body": "不能发送",
	})
	if response.Code != http.StatusConflict {
		t.Fatalf("append to archived status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestSubmitRejectsTurnstileFailureAndDoesNotPersist(t *testing.T) {
	verifier := &fakeVerifier{err: turnstile.ErrRejected}
	handler, database := testHandler(t, verifier, 5)
	payload, _ := json.Marshal(map[string]any{
		"nickname": "访客", "title": "标题", "body": "正文", "channel": "default", "turnstileToken": "bad",
	})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/conversations", bytes.NewReader(payload))
	request.RemoteAddr = "203.0.113.5:1234"
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	count, err := database.CountConversations(context.Background())
	if err != nil || count != 0 {
		t.Fatalf("conversation count = %d, %v; want 0", count, err)
	}
}

func TestSubmitAppliesRateLimitBeforeSiteverify(t *testing.T) {
	verifier := &fakeVerifier{}
	handler, _ := testHandler(t, verifier, 1)
	payload, _ := json.Marshal(map[string]any{
		"nickname": "访客", "title": "标题", "body": "正文", "channel": "default", "turnstileToken": "token",
	})
	submit := func() *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/conversations", bytes.NewReader(payload))
		request.RemoteAddr = "203.0.113.6:1234"
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	first := submit()
	if first.Code != http.StatusCreated {
		t.Fatalf("first status = %d, body = %s", first.Code, first.Body.String())
	}
	second := submit()
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, body = %s", second.Code, second.Body.String())
	}
	if verifier.calls != 1 {
		t.Fatalf("Turnstile calls = %d, want 1", verifier.calls)
	}
}

func TestSubmitRejectsCrossOriginAndInvalidEmail(t *testing.T) {
	verifier := &fakeVerifier{}
	handler, database := testHandler(t, verifier, 5)
	payload, _ := json.Marshal(map[string]any{
		"nickname": "访客", "title": "标题", "body": "正文", "email": "not-an-email",
		"channel": "default", "turnstileToken": "token",
	})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/conversations", bytes.NewReader(payload))
	request.RemoteAddr = "203.0.113.7:1234"
	request.Host = "huiyin.example"
	request.Header.Set("Origin", "https://attacker.example")
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("cross-origin status = %d, want 403", response.Code)
	}

	request = httptest.NewRequest(http.MethodPost, "/api/v1/conversations", bytes.NewReader(payload))
	request.RemoteAddr = "203.0.113.8:1234"
	request.Host = "huiyin.example"
	request.Header.Set("Origin", "https://huiyin.example")
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || verifier.calls != 0 {
		t.Fatalf("invalid email status = %d, verifier calls = %d", response.Code, verifier.calls)
	}
	count, err := database.CountConversations(context.Background())
	if err != nil || count != 0 {
		t.Fatalf("conversation count = %d, %v; want 0", count, err)
	}
}

func TestVisitorPageEmbedsSiteKeyAndServesStaticAssets(t *testing.T) {
	handler, _ := testHandler(t, &fakeVerifier{}, 5)
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("page status = %d, want 200", response.Code)
	}
	if !bytes.Contains(response.Body.Bytes(), []byte("public-site-key")) {
		t.Fatal("visitor page does not include the public Turnstile site key")
	}
	if !bytes.Contains(response.Body.Bytes(), []byte("惠音测试")) {
		t.Fatal("visitor page does not include the configured brand")
	}
	if bytes.Contains(response.Body.Bytes(), []byte("server-secret-at-least-16")) || bytes.Contains(response.Body.Bytes(), []byte("private-bot-token")) {
		t.Fatal("visitor page exposes a server-side secret")
	}
	if response.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("visitor page is missing Content-Security-Policy")
	}

	request = httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte("turnstileToken")) {
		t.Fatalf("static asset response status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestClientIPTrustsForwardedHeadersOnlyFromConfiguredProxy(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/", nil)
	request.RemoteAddr = "198.51.100.8:443"
	request.Header.Set("X-Forwarded-For", "203.0.113.4")
	if got := clientIP(request, nil); got != "198.51.100.8" {
		t.Fatalf("untrusted proxy client IP = %q, want socket address", got)
	}

	request.RemoteAddr = "10.0.0.2:443"
	request.Header.Set("X-Forwarded-For", "203.0.113.4, 10.0.0.1")
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	if got := clientIP(request, trusted); got != "203.0.113.4" {
		t.Fatalf("trusted proxy client IP = %q, want forwarded client address", got)
	}
}

func postJSON(t *testing.T, handler http.Handler, path, remoteAddr string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	request.RemoteAddr = remoteAddr
	request.Host = "huiyin.example"
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
