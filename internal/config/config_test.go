package config

import (
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/xuufaa/huiyin/internal/security"
)

func TestParseChannelsAddsDefaultAndRejectsDuplicate(t *testing.T) {
	channels, err := parseChannels("support=售后,consult=咨询")
	if err != nil {
		t.Fatal(err)
	}
	want := []Channel{
		{ID: "default", Label: "默认"},
		{ID: "support", Label: "售后"},
		{ID: "consult", Label: "咨询"},
	}
	if !reflect.DeepEqual(channels, want) {
		t.Fatalf("parseChannels() = %#v, want %#v", channels, want)
	}
	if _, err := parseChannels("default=默认,default=另一个"); err == nil {
		t.Fatal("expected duplicate channel ID to fail")
	}
}

func TestParsePrefixes(t *testing.T) {
	prefixes, err := parsePrefixes("127.0.0.1/32, 10.0.0.0/8")
	if err != nil {
		t.Fatal(err)
	}
	want := []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("10.0.0.0/8")}
	if !reflect.DeepEqual(prefixes, want) {
		t.Fatalf("parsePrefixes() = %#v, want %#v", prefixes, want)
	}
	if _, err := parsePrefixes("not-a-cidr"); err == nil {
		t.Fatal("expected malformed CIDR to fail")
	}
}

func TestNormalizeBrandName(t *testing.T) {
	for _, test := range []struct {
		input string
		want  string
	}{
		{input: "惠音", want: "惠音"},
		{input: "回音", want: "惠音"},
		{input: "Custom", want: "Custom"},
	} {
		if got := normalizeBrandName(test.input); got != test.want {
			t.Errorf("normalizeBrandName(%q) = %q, want %q", test.input, got, test.want)
		}
	}
}

func TestServeRequiresTurnstileHostname(t *testing.T) {
	cfg := Config{
		ListenAddr:            "127.0.0.1:8080",
		DatabasePath:          "data/huiyin.db",
		TurnstileSiteKey:      "site-key",
		TurnstileSecret:       "server-secret-at-least-16",
		TelegramBotToken:      "bot-token",
		TelegramWebhookURL:    "https://huiyin.example/webhooks/telegram",
		TelegramWebhookSecret: "a-very-long-random-webhook-secret-value",
		TelegramAdminIDs:      []int64{1234},
		Channels:              []Channel{{ID: "default", Label: "默认"}},
	}
	if err := cfg.ValidateServe(); err == nil {
		t.Fatal("expected hostname to be required")
	}
	cfg.TurnstileHostname = "example.test"
	if err := cfg.ValidateServe(); err != nil {
		t.Fatalf("ValidateServe() with required settings: %v", err)
	}
}

func TestWebhookConfigValidationAndPollingFallback(t *testing.T) {
	if !validWebhookURL("https://huiyin.example/webhooks/telegram") {
		t.Fatal("expected valid HTTPS webhook URL")
	}
	for _, invalid := range []string{
		"http://huiyin.example/webhooks/telegram",
		"https://huiyin.example/other",
		"https://huiyin.example/webhooks/telegram?token=secret",
	} {
		if validWebhookURL(invalid) {
			t.Fatalf("unexpected valid webhook URL %q", invalid)
		}
	}

	cfg := Config{
		ListenAddr:        "127.0.0.1:8080",
		DatabasePath:      "data/huiyin.db",
		TurnstileSiteKey:  "site-key",
		TurnstileSecret:   "server-secret-at-least-16",
		TurnstileHostname: "huiyin.example",
		TelegramBotToken:  "bot-token",
		TelegramPolling:   true,
		TelegramAdminIDs:  []int64{1234},
		Channels:          []Channel{{ID: "default", Label: "默认"}},
	}
	if err := cfg.ValidateServe(); err != nil {
		t.Fatalf("polling mode should not require webhook settings: %v", err)
	}
}

func TestLoadReadsSecretsFromCredentialFiles(t *testing.T) {
	directory := t.TempDir()
	adminHash, err := security.HashAdminPassword("a-long-admin-password")
	if err != nil {
		t.Fatal(err)
	}
	secrets := map[string]string{
		"TURNSTILE_SECRET_KEY":       "turnstile-secret",
		"TELEGRAM_BOT_TOKEN":         "telegram-token",
		"TELEGRAM_WEBHOOK_SECRET":    "webhook-secret",
		"HUIYIN_ADMIN_PASSWORD_HASH": adminHash,
	}
	for key, value := range secrets {
		path := filepath.Join(directory, key)
		if err := os.WriteFile(path, []byte(value+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv(key, "")
		t.Setenv(key+"_FILE", path)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TurnstileSecret != secrets["TURNSTILE_SECRET_KEY"] ||
		cfg.TelegramBotToken != secrets["TELEGRAM_BOT_TOKEN"] ||
		cfg.TelegramWebhookSecret != secrets["TELEGRAM_WEBHOOK_SECRET"] ||
		cfg.AdminPasswordHash != adminHash {
		t.Fatal("secret credential files were not loaded")
	}
}

func TestSecretEnvRejectsInlineAndFileValues(t *testing.T) {
	t.Setenv("HUIYIN_TEST_SECRET", "inline-secret")
	t.Setenv("HUIYIN_TEST_SECRET_FILE", "/tmp/credential")

	if _, err := secretEnv("HUIYIN_TEST_SECRET"); err == nil {
		t.Fatal("expected conflicting inline and file secrets to fail")
	}
}
