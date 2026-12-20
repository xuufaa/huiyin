package turnstile

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestVerifySendsServerSideFieldsAndChecksAction(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		if r.Form.Get("secret") != "server-secret" || r.Form.Get("response") != "visitor-token" || r.Form.Get("remoteip") != "" {
			t.Errorf("unexpected Siteverify form: %v", r.Form)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"hostname":"example.test","action":"submit"}`))
	}))
	defer server.Close()

	client := NewClient("server-secret", "example.test")
	client.endpoint = server.URL
	client.httpClient = server.Client()
	if err := client.Verify(context.Background(), "visitor-token"); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyRejectsWrongHostnameAndUnavailableEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"hostname":"other.test","action":"submit"}`))
	}))
	defer server.Close()
	client := NewClient("secret", "expected.test")
	client.endpoint = server.URL
	client.httpClient = server.Client()
	if err := client.Verify(context.Background(), "token"); !errors.Is(err, ErrRejected) {
		t.Fatalf("wrong hostname error = %v, want ErrRejected", err)
	}

	unavailable := NewClient("secret", "")
	unavailable.endpoint = "://bad-url"
	if err := unavailable.Verify(context.Background(), "token"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("invalid endpoint error = %v, want ErrUnavailable", err)
	}
}

func TestVerifyRejectsOversizedToken(t *testing.T) {
	client := NewClient("secret", "")
	if err := client.Verify(context.Background(), string(make([]byte, 2049))); !errors.Is(err, ErrRejected) {
		t.Fatalf("oversized token error = %v, want ErrRejected", err)
	}
}
