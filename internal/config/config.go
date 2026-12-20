package config

import (
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/xuufaa/huiyin/internal/security"
)

type Channel struct {
	ID    string
	Label string
}

type Config struct {
	ListenAddr            string
	DatabasePath          string
	BrandName             string
	TurnstileSiteKey      string
	TurnstileSecret       string
	TurnstileHostname     string
	TelegramBotToken      string
	TelegramWebhookURL    string
	TelegramWebhookSecret string
	TelegramPolling       bool
	TelegramAdminIDs      []int64
	AdminPasswordHash     string
	Channels              []Channel
	TrustedProxyCIDRs     []netip.Prefix
	SubmissionLimit       int
	SubmissionLimitWindow time.Duration
	ConversationLimit     int
	ConversationWindow    time.Duration
}

func Load() (Config, error) {
	turnstileSecret, err := secretEnv("TURNSTILE_SECRET_KEY")
	if err != nil {
		return Config{}, err
	}
	telegramBotToken, err := secretEnv("TELEGRAM_BOT_TOKEN")
	if err != nil {
		return Config{}, err
	}
	telegramWebhookSecret, err := secretEnv("TELEGRAM_WEBHOOK_SECRET")
	if err != nil {
		return Config{}, err
	}
	adminPasswordHash, err := secretEnv("HUIYIN_ADMIN_PASSWORD_HASH")
	if err != nil {
		return Config{}, err
	}

	cfg := Config{
		ListenAddr:            env("HUIYIN_ADDR", "127.0.0.1:8080"),
		DatabasePath:          env("HUIYIN_DB_PATH", "data/huiyin.db"),
		BrandName:             normalizeBrandName(env("HUIYIN_BRAND", "惠音")),
		TurnstileSiteKey:      strings.TrimSpace(os.Getenv("TURNSTILE_SITE_KEY")),
		TurnstileSecret:       turnstileSecret,
		TurnstileHostname:     strings.TrimSpace(os.Getenv("TURNSTILE_HOSTNAME")),
		TelegramBotToken:      telegramBotToken,
		TelegramWebhookURL:    strings.TrimSpace(os.Getenv("TELEGRAM_WEBHOOK_URL")),
		TelegramWebhookSecret: telegramWebhookSecret,
		AdminPasswordHash:     adminPasswordHash,
		SubmissionLimit:       5,
		SubmissionLimitWindow: 10 * time.Minute,
		ConversationLimit:     20,
		ConversationWindow:    10 * time.Minute,
	}

	cfg.TelegramPolling, err = boolEnv("TELEGRAM_POLLING", false)
	if err != nil {
		return Config{}, err
	}
	cfg.TelegramAdminIDs, err = parseAdminIDs(os.Getenv("TELEGRAM_ADMIN_IDS"))
	if err != nil {
		return Config{}, err
	}
	cfg.Channels, err = parseChannels(env("HUIYIN_CHANNELS", "default=默认"))
	if err != nil {
		return Config{}, err
	}
	cfg.TrustedProxyCIDRs, err = parsePrefixes(os.Getenv("TRUSTED_PROXY_CIDRS"))
	if err != nil {
		return Config{}, err
	}
	cfg.SubmissionLimit, err = positiveIntEnv("SUBMISSION_RATE_LIMIT", cfg.SubmissionLimit)
	if err != nil {
		return Config{}, err
	}
	cfg.SubmissionLimitWindow, err = positiveDurationEnv("SUBMISSION_RATE_WINDOW", cfg.SubmissionLimitWindow)
	if err != nil {
		return Config{}, err
	}
	cfg.ConversationLimit, err = positiveIntEnv("CONVERSATION_RATE_LIMIT", cfg.ConversationLimit)
	if err != nil {
		return Config{}, err
	}
	cfg.ConversationWindow, err = positiveDurationEnv("CONVERSATION_RATE_WINDOW", cfg.ConversationWindow)
	if err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func secretEnv(key string) (string, error) {
	value := strings.TrimSpace(os.Getenv(key))
	path := strings.TrimSpace(os.Getenv(key + "_FILE"))
	if value != "" && path != "" {
		return "", fmt.Errorf("%s and %s_FILE cannot both be set", key, key)
	}
	if path == "" {
		return value, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s_FILE: %w", key, err)
	}
	return strings.TrimSpace(string(data)), nil
}

func (c Config) ValidateServe() error {
	if c.ListenAddr == "" {
		return fmt.Errorf("HUIYIN_ADDR must not be empty")
	}
	if c.DatabasePath == "" {
		return fmt.Errorf("HUIYIN_DB_PATH must not be empty")
	}
	if c.TurnstileSiteKey == "" || c.TurnstileSecret == "" {
		return fmt.Errorf("TURNSTILE_SITE_KEY and TURNSTILE_SECRET_KEY are required")
	}
	if len(c.TurnstileSecret) < 16 {
		return fmt.Errorf("TURNSTILE_SECRET_KEY must contain at least 16 bytes")
	}
	if c.TurnstileHostname == "" {
		return fmt.Errorf("TURNSTILE_HOSTNAME is required")
	}
	if c.TelegramBotToken == "" {
		return fmt.Errorf("TELEGRAM_BOT_TOKEN is required")
	}
	if !c.TelegramPolling && !validWebhookSecret(c.TelegramWebhookSecret) {
		return fmt.Errorf("TELEGRAM_WEBHOOK_SECRET must be 32-256 letters, digits, underscores, or hyphens unless TELEGRAM_POLLING=true")
	}
	if !c.TelegramPolling && !validWebhookURL(c.TelegramWebhookURL) {
		return fmt.Errorf("TELEGRAM_WEBHOOK_URL must be an HTTPS URL ending in /webhooks/telegram unless TELEGRAM_POLLING=true")
	}
	if len(c.TelegramAdminIDs) == 0 {
		return fmt.Errorf("TELEGRAM_ADMIN_IDS must contain at least one user ID")
	}
	if c.AdminPasswordHash != "" {
		if err := security.ValidateAdminPasswordHash(c.AdminPasswordHash); err != nil {
			return fmt.Errorf("HUIYIN_ADMIN_PASSWORD_HASH is invalid: %w", err)
		}
	}
	if len(c.Channels) == 0 {
		return fmt.Errorf("at least one channel is required")
	}
	return nil
}

func validWebhookSecret(value string) bool {
	if len(value) < 32 || len(value) > 256 {
		return false
	}
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '_' || char == '-' {
			continue
		}
		return false
	}
	return true
}

func validWebhookURL(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && parsed.Scheme == "https" && parsed.Host != "" && parsed.User == nil &&
		parsed.Path == "/webhooks/telegram" && parsed.RawQuery == "" && parsed.Fragment == ""
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func normalizeBrandName(value string) string {
	if value == "回音" {
		return "惠音"
	}
	return value
}

func boolEnv(key string, fallback bool) (bool, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("%s must be true or false", key)
	}
	return parsed, nil
}

func parseAdminIDs(value string) ([]int64, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	seen := make(map[int64]struct{})
	var ids []int64
	for _, field := range strings.Split(value, ",") {
		id, err := strconv.ParseInt(strings.TrimSpace(field), 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("TELEGRAM_ADMIN_IDS must be comma-separated positive integers")
		}
		if _, ok := seen[id]; !ok {
			ids = append(ids, id)
			seen[id] = struct{}{}
		}
	}
	return ids, nil
}

func parseChannels(value string) ([]Channel, error) {
	seen := make(map[string]struct{})
	channels := make([]Channel, 0)
	for _, item := range strings.Split(value, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		id, label, ok := strings.Cut(item, "=")
		id = strings.TrimSpace(id)
		label = strings.TrimSpace(label)
		if !ok || !validChannelID(id) || label == "" {
			return nil, fmt.Errorf("HUIYIN_CHANNELS entries must use valid-id=label format")
		}
		if _, ok := seen[id]; ok {
			return nil, fmt.Errorf("HUIYIN_CHANNELS contains a duplicate channel ID")
		}
		channels = append(channels, Channel{ID: id, Label: label})
		seen[id] = struct{}{}
	}
	if _, ok := seen["default"]; !ok {
		channels = append([]Channel{{ID: "default", Label: "默认"}}, channels...)
	}
	return channels, nil
}

func validChannelID(value string) bool {
	if value == "" || len(value) > 40 {
		return false
	}
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char == '-' || char == '_' {
			continue
		}
		return false
	}
	return true
}

func parsePrefixes(value string) ([]netip.Prefix, error) {
	var prefixes []netip.Prefix
	for _, field := range strings.Split(value, ",") {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(field)
		if err != nil {
			return nil, fmt.Errorf("TRUSTED_PROXY_CIDRS contains an invalid CIDR")
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	return prefixes, nil
}

func positiveIntEnv(key string, fallback int) (int, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%s must be a positive integer", key)
	}
	return n, nil
}

func positiveDurationEnv(key string, fallback time.Duration) (time.Duration, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(value)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive Go duration", key)
	}
	return d, nil
}
