package turnstile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	siteverifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
	maxResponse   = 64 * 1024
)

var (
	ErrRejected    = errors.New("turnstile token rejected")
	ErrUnavailable = errors.New("turnstile verification unavailable")
)

type Verifier interface {
	Verify(ctx context.Context, token string) error
}

type Client struct {
	secret       string
	expectedHost string
	endpoint     string
	httpClient   *http.Client
}

type response struct {
	Success    bool     `json:"success"`
	Hostname   string   `json:"hostname"`
	Action     string   `json:"action"`
	ErrorCodes []string `json:"error-codes"`
}

func NewClient(secret, expectedHost string) *Client {
	return &Client{
		secret:       secret,
		expectedHost: strings.TrimSpace(expectedHost),
		endpoint:     siteverifyURL,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (c *Client) Verify(ctx context.Context, token string) error {
	token = strings.TrimSpace(token)
	if token == "" || len(token) > 2048 {
		return ErrRejected
	}

	values := url.Values{
		"secret":   {c.secret},
		"response": {token},
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewBufferString(values.Encode()))
	if err != nil {
		return ErrUnavailable
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	result, err := c.httpClient.Do(request)
	if err != nil {
		return ErrUnavailable
	}
	defer result.Body.Close()
	if result.StatusCode != http.StatusOK {
		return ErrUnavailable
	}

	body, err := io.ReadAll(io.LimitReader(result.Body, maxResponse+1))
	if err != nil || len(body) > maxResponse {
		return ErrUnavailable
	}
	var decoded response
	if err := json.Unmarshal(body, &decoded); err != nil {
		return ErrUnavailable
	}
	if !decoded.Success {
		return ErrRejected
	}
	if c.expectedHost != "" && !strings.EqualFold(decoded.Hostname, c.expectedHost) {
		return ErrRejected
	}
	if decoded.Action != "submit" {
		return ErrRejected
	}
	return nil
}
