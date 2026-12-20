package web

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xuufaa/huiyin/internal/config"
	"github.com/xuufaa/huiyin/internal/security"
	"github.com/xuufaa/huiyin/internal/store"
)

func testAdminHandler(t *testing.T) (http.Handler, *store.Store, string) {
	t.Helper()
	ctx := context.Background()
	database, err := store.Open(ctx, filepath.Join(t.TempDir(), "admin-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := database.EnsureChannels(ctx, []config.Channel{{ID: "default", Label: "默认"}}); err != nil {
		t.Fatal(err)
	}
	hash, err := security.HashAdminPassword("a-long-admin-password")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		BrandName:             "回音测试",
		TurnstileSiteKey:      "public-site-key",
		TurnstileSecret:       "server-secret-at-least-16",
		TurnstileHostname:     "huiyin.example",
		TelegramBotToken:      "private-bot-token",
		TelegramWebhookURL:    "https://huiyin.example/webhooks/telegram",
		TelegramWebhookSecret: "a-very-long-random-webhook-secret-value",
		TelegramAdminIDs:      []int64{1234},
		AdminPasswordHash:     hash,
		Channels:              []config.Channel{{ID: "default", Label: "默认"}},
		SubmissionLimit:       5,
		SubmissionLimitWindow: time.Minute,
		ConversationLimit:     20,
		ConversationWindow:    10 * time.Minute,
	}
	handler, err := NewHandler(cfg, database, &fakeVerifier{}, nil, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})
	return handler, database, "a-long-admin-password"
}

func loginAdmin(t *testing.T, handler http.Handler, password string) (*http.Cookie, *httptest.ResponseRecorder) {
	t.Helper()
	payload := url.Values{"password": []string{password}}.Encode()
	request := httptest.NewRequest(http.MethodPost, "/admin/login", strings.NewReader(payload))
	request.RemoteAddr = "203.0.113.50:4321"
	request.Host = "huiyin.example"
	request.Header.Set("Origin", "https://huiyin.example")
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	for _, cookie := range response.Result().Cookies() {
		if cookie.Name == adminSessionCookie {
			return cookie, response
		}
	}
	return nil, response
}

func TestWebAdminRequiresLoginAndIssuesSecureSession(t *testing.T) {
	handler, _, password := testAdminHandler(t)

	request := httptest.NewRequest(http.MethodGet, "/admin/", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/admin/login" {
		t.Fatalf("unauthenticated dashboard status=%d location=%q", response.Code, response.Header().Get("Location"))
	}

	request = httptest.NewRequest(http.MethodGet, "/admin/api/conversations", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated API status=%d, want 401", response.Code)
	}

	cookie, response := loginAdmin(t, handler, "wrong-password")
	if response.Code != http.StatusUnauthorized || cookie != nil {
		t.Fatalf("wrong password status=%d cookie=%v", response.Code, cookie)
	}
	cookie, response = loginAdmin(t, handler, password)
	if response.Code != http.StatusOK || cookie == nil {
		t.Fatalf("valid password status=%d cookie=%v body=%s", response.Code, cookie, response.Body.String())
	}
	if !cookie.Secure || !cookie.HttpOnly || cookie.Path != "/admin" || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("admin cookie lacks security attributes: %#v", cookie)
	}

	request = httptest.NewRequest(http.MethodGet, "/admin/", nil)
	request.AddCookie(cookie)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "留言管理") {
		t.Fatalf("authenticated dashboard status=%d body=%s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "/admin/logout", nil)
	request.Host = "huiyin.example"
	request.Header.Set("Origin", "https://huiyin.example")
	request.AddCookie(cookie)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("logout status=%d body=%s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/admin/", nil)
	request.AddCookie(cookie)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusSeeOther {
		t.Fatalf("dashboard after logout status=%d, want redirect", response.Code)
	}
}

func TestWebAdminSearchReplyStatusAndExport(t *testing.T) {
	handler, database, password := testAdminHandler(t)
	now := time.Now().UTC()
	if err := database.CreateSubmission(context.Background(), store.Submission{
		ID:             "M20261220-ABCDEFGH",
		CredentialHash: "private-credential-hash",
		ChannelID:      "default",
		Nickname:       "Alice",
		Title:          "Order question",
		Email:          "alice@example.test",
		ReplyRequested: true,
		Body:           "=1+1 visitor body",
		CreatedAt:      now,
		Recipients:     []int64{1234},
	}); err != nil {
		t.Fatal(err)
	}
	cookie, response := loginAdmin(t, handler, password)
	if response.Code != http.StatusOK || cookie == nil {
		t.Fatalf("login status=%d body=%s", response.Code, response.Body.String())
	}

	request := httptest.NewRequest(http.MethodGet, "/admin/api/conversations?q=Order", nil)
	request.AddCookie(cookie)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "M20261220-ABCDEFGH") {
		t.Fatalf("admin search status=%d body=%s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "private-credential-hash") {
		t.Fatal("admin API exposed the credential hash")
	}

	request = httptest.NewRequest(http.MethodGet, "/admin/api/conversations/M20261220-ABCDEFGH", nil)
	request.AddCookie(cookie)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "alice@example.test") {
		t.Fatalf("conversation detail status=%d body=%s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost,
		"/admin/api/conversations/M20261220-ABCDEFGH/messages",
		strings.NewReader(`{"body":"管理员回复"}`))
	request.Host = "huiyin.example"
	request.Header.Set("Origin", "https://attacker.example")
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(cookie)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("cross-origin admin reply status=%d body=%s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost,
		"/admin/api/conversations/M20261220-ABCDEFGH/messages",
		strings.NewReader(`{"body":"管理员回复"}`))
	request.Host = "huiyin.example"
	request.Header.Set("Origin", "https://huiyin.example")
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(cookie)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), "管理员回复") {
		t.Fatalf("admin reply status=%d body=%s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost,
		"/admin/api/conversations/M20261220-ABCDEFGH/status",
		strings.NewReader(`{"status":"archived"}`))
	request.Host = "huiyin.example"
	request.Header.Set("Origin", "https://huiyin.example")
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(cookie)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"archived"`) {
		t.Fatalf("admin status change status=%d body=%s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost,
		"/admin/api/conversations/M20261220-ABCDEFGH/messages",
		strings.NewReader(`{"body":"归档后不应回复"}`))
	request.Host = "huiyin.example"
	request.Header.Set("Origin", "https://huiyin.example")
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(cookie)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("reply to archived conversation status=%d body=%s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/admin/api/export?format=csv", nil)
	request.AddCookie(cookie)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" ||
		!strings.Contains(response.Body.String(), "'=1+1 visitor body") {
		t.Fatalf("CSV export status=%d headers=%v body=%s", response.Code, response.Header(), response.Body.String())
	}
}
