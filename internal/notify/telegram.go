package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const telegramResponseLimit = 64 * 1024

type Sender interface {
	Send(ctx context.Context, recipientID int64, text string) (int64, error)
}

type Telegram struct {
	token      string
	apiBaseURL string
	client     *http.Client
}

type sendMessageRequest struct {
	ChatID int64  `json:"chat_id"`
	Text   string `json:"text"`
}

type sendMessageResponse struct {
	OK     bool `json:"ok"`
	Result struct {
		MessageID int64 `json:"message_id"`
	} `json:"result"`
}

type setWebhookRequest struct {
	URL         string   `json:"url"`
	SecretToken string   `json:"secret_token"`
	Allowed     []string `json:"allowed_updates"`
}

type TelegramUpdate struct {
	UpdateID int64            `json:"update_id"`
	Message  *TelegramMessage `json:"message"`
}

type TelegramMessage struct {
	MessageID      int64                `json:"message_id"`
	From           *TelegramUser        `json:"from"`
	Chat           TelegramChat         `json:"chat"`
	Text           string               `json:"text"`
	ReplyToMessage *TelegramReplyTarget `json:"reply_to_message"`
}

type TelegramUser struct {
	ID    int64 `json:"id"`
	IsBot bool  `json:"is_bot"`
}

type TelegramChat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

type TelegramReplyTarget struct {
	MessageID int64 `json:"message_id"`
}

type getUpdatesResponse struct {
	OK     bool             `json:"ok"`
	Result []TelegramUpdate `json:"result"`
}

type telegramOKResponse struct {
	OK bool `json:"ok"`
}

func NewTelegram(token string) *Telegram {
	return &Telegram{
		token:      token,
		apiBaseURL: "https://api.telegram.org",
		client: &http.Client{
			Timeout: 35 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (t *Telegram) Send(ctx context.Context, recipientID int64, text string) (int64, error) {
	payload, err := json.Marshal(sendMessageRequest{ChatID: recipientID, Text: text})
	if err != nil {
		return 0, errors.New("encode Telegram notification")
	}
	endpoint := fmt.Sprintf("%s/bot%s/sendMessage", t.apiBaseURL, t.token)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return 0, errors.New("create Telegram request")
	}
	request.Header.Set("Content-Type", "application/json")
	result, err := t.client.Do(request)
	if err != nil {
		// The HTTP error can contain the Bot API URL, which includes the bot token.
		return 0, errors.New("Telegram API request failed")
	}
	defer result.Body.Close()

	body, err := io.ReadAll(io.LimitReader(result.Body, telegramResponseLimit+1))
	if err != nil || len(body) > telegramResponseLimit || result.StatusCode != http.StatusOK {
		return 0, errors.New("Telegram API returned an unsuccessful response")
	}
	var decoded sendMessageResponse
	if err := json.Unmarshal(body, &decoded); err != nil || !decoded.OK {
		return 0, errors.New("Telegram API rejected the notification")
	}
	if decoded.Result.MessageID <= 0 {
		return 0, errors.New("Telegram API returned an invalid message ID")
	}
	return decoded.Result.MessageID, nil
}

func (t *Telegram) GetUpdates(ctx context.Context, offset int64, timeoutSeconds int) ([]TelegramUpdate, error) {
	if timeoutSeconds < 1 || timeoutSeconds > 50 {
		return nil, errors.New("invalid Telegram polling timeout")
	}
	endpoint, err := url.Parse(fmt.Sprintf("%s/bot%s/getUpdates", t.apiBaseURL, t.token))
	if err != nil {
		return nil, errors.New("create Telegram polling URL")
	}
	query := endpoint.Query()
	query.Set("offset", fmt.Sprintf("%d", offset))
	query.Set("timeout", fmt.Sprintf("%d", timeoutSeconds))
	query.Set("allowed_updates", `["message"]`)
	endpoint.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, errors.New("create Telegram polling request")
	}
	result, err := t.client.Do(request)
	if err != nil {
		return nil, errors.New("Telegram polling request failed")
	}
	defer result.Body.Close()
	body, err := io.ReadAll(io.LimitReader(result.Body, telegramResponseLimit+1))
	if err != nil || len(body) > telegramResponseLimit || result.StatusCode != http.StatusOK {
		return nil, errors.New("Telegram polling API returned an unsuccessful response")
	}
	var decoded getUpdatesResponse
	if err := json.Unmarshal(body, &decoded); err != nil || !decoded.OK {
		return nil, errors.New("Telegram polling API rejected the request")
	}
	return decoded.Result, nil
}

func (t *Telegram) DeleteWebhook(ctx context.Context) error {
	endpoint := fmt.Sprintf("%s/bot%s/deleteWebhook", t.apiBaseURL, t.token)
	payload := []byte(`{"drop_pending_updates":false}`)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return errors.New("create Telegram webhook request")
	}
	request.Header.Set("Content-Type", "application/json")
	result, err := t.client.Do(request)
	if err != nil {
		return errors.New("Telegram webhook request failed")
	}
	defer result.Body.Close()
	body, err := io.ReadAll(io.LimitReader(result.Body, telegramResponseLimit+1))
	if err != nil || len(body) > telegramResponseLimit || result.StatusCode != http.StatusOK {
		return errors.New("Telegram webhook API returned an unsuccessful response")
	}
	var decoded telegramOKResponse
	if err := json.Unmarshal(body, &decoded); err != nil || !decoded.OK {
		return errors.New("Telegram webhook API rejected the request")
	}
	return nil
}

func (t *Telegram) SetWebhook(ctx context.Context, webhookURL, secret string) error {
	payload, err := json.Marshal(setWebhookRequest{
		URL:         webhookURL,
		SecretToken: secret,
		Allowed:     []string{"message"},
	})
	if err != nil {
		return errors.New("encode Telegram webhook configuration")
	}
	endpoint := fmt.Sprintf("%s/bot%s/setWebhook", t.apiBaseURL, t.token)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return errors.New("create Telegram webhook configuration request")
	}
	request.Header.Set("Content-Type", "application/json")
	result, err := t.client.Do(request)
	if err != nil {
		return errors.New("Telegram webhook configuration request failed")
	}
	defer result.Body.Close()
	body, err := io.ReadAll(io.LimitReader(result.Body, telegramResponseLimit+1))
	if err != nil || len(body) > telegramResponseLimit || result.StatusCode != http.StatusOK {
		return errors.New("Telegram webhook configuration returned an unsuccessful response")
	}
	var decoded telegramOKResponse
	if err := json.Unmarshal(body, &decoded); err != nil || !decoded.OK {
		return errors.New("Telegram webhook configuration was rejected")
	}
	return nil
}

func FormatNotification(item OutboxItem) string {
	reply := "否"
	if item.ReplyRequested {
		reply = "是"
	}
	header := "回音：访客留言"
	return strings.Join([]string{
		header,
		"编号：" + safeTelegramText(item.ConversationID),
		"频道：" + safeTelegramText(item.ChannelID),
		"昵称：" + safeTelegramText(item.Nickname),
		"标题：" + safeTelegramText(item.Title),
		"需要回复：" + reply,
		"",
		"内容：",
		truncateRunes(safeTelegramText(item.Body), 3000),
		"",
		"回复此消息可回复访客；回复并发送 /status pending|in_progress|completed|archived 可更改状态。",
	}, "\n")
}

type OutboxItem struct {
	ConversationID string
	ChannelID      string
	Nickname       string
	Title          string
	ReplyRequested bool
	Body           string
}

func safeTelegramText(value string) string {
	var out strings.Builder
	for _, char := range value {
		if char == '\n' || char == '\t' || char >= ' ' {
			out.WriteRune(char)
		} else {
			out.WriteByte(' ')
		}
	}
	return out.String()
}

func truncateRunes(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max-1]) + "…"
}
