package web

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"math"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/xuufaa/huiyin/internal/config"
	"github.com/xuufaa/huiyin/internal/security"
	"github.com/xuufaa/huiyin/internal/store"
	"github.com/xuufaa/huiyin/internal/turnstile"
)

//go:embed assets/*
var assets embed.FS

type handler struct {
	config     config.Config
	database   *store.Store
	verifier   turnstile.Verifier
	logger     *slog.Logger
	index      *template.Template
	channelIDs map[string]struct{}
	hashSlots  chan struct{}
	sessionMu  sync.Mutex
	sessions   map[[32]byte]time.Time
}

type submissionRequest struct {
	Nickname       string `json:"nickname"`
	Title          string `json:"title"`
	Body           string `json:"body"`
	Email          string `json:"email"`
	ReplyRequested bool   `json:"replyRequested"`
	Channel        string `json:"channel"`
	TurnstileToken string `json:"turnstileToken"`
}

type conversationCredentialRequest struct {
	ID         string `json:"id"`
	Credential string `json:"credential"`
}

type visitorMessageRequest struct {
	ID         string `json:"id"`
	Credential string `json:"credential"`
	Body       string `json:"body"`
}

type indexData struct {
	BrandName        string
	TurnstileSiteKey string
	Channels         []config.Channel
}

func NewHandler(cfg config.Config, database *store.Store, verifier turnstile.Verifier, telegramWebhook http.Handler, logger *slog.Logger) (http.Handler, error) {
	index, err := template.ParseFS(assets, "assets/index.html")
	if err != nil {
		return nil, fmt.Errorf("parse web index: %w", err)
	}
	if logger == nil {
		logger = slog.Default()
	}
	channelIDs := make(map[string]struct{}, len(cfg.Channels))
	for _, channel := range cfg.Channels {
		channelIDs[channel.ID] = struct{}{}
	}
	h := &handler{
		config:     cfg,
		database:   database,
		verifier:   verifier,
		logger:     logger,
		index:      index,
		channelIDs: channelIDs,
		hashSlots:  make(chan struct{}, 2),
		sessions:   make(map[[32]byte]time.Time),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", h.indexPage)
	mux.HandleFunc("/admin", h.adminRoot)
	mux.HandleFunc("/admin/", h.adminPage)
	mux.HandleFunc("/admin/login", h.adminLogin)
	mux.Handle("/admin/logout", h.requireAdmin(http.HandlerFunc(h.adminLogout)))
	mux.Handle("/admin/api/conversations", h.requireAdmin(http.HandlerFunc(h.adminConversations)))
	mux.Handle("/admin/api/conversations/", h.requireAdmin(http.HandlerFunc(h.adminConversation)))
	mux.Handle("/admin/api/export", h.requireAdmin(http.HandlerFunc(h.adminExport)))
	mux.HandleFunc("/api/v1/conversations", h.submit)
	mux.HandleFunc("/api/v1/conversations/lookup", h.lookupConversation)
	mux.HandleFunc("/api/v1/conversations/messages", h.appendVisitorMessage)
	mux.HandleFunc("/healthz", h.health)
	if telegramWebhook != nil {
		mux.Handle("/webhooks/telegram", telegramWebhook)
	}
	mux.Handle("/assets/", http.StripPrefix("/", http.FileServer(http.FS(assets))))
	return h.securityHeaders(mux), nil
}

func (h *handler) indexPage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	var page bytes.Buffer
	err := h.index.Execute(&page, indexData{
		BrandName:        h.config.BrandName,
		TurnstileSiteKey: h.config.TurnstileSiteKey,
		Channels:         h.config.Channels,
	})
	if err != nil {
		h.logger.Error("render visitor page failed")
		http.Error(w, "page unavailable", http.StatusInternalServerError)
		return
	}
	if _, err := w.Write(page.Bytes()); err != nil {
		h.logger.Error("write visitor page failed")
	}
}

func (h *handler) health(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) submit(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请使用表单提交。")
		return
	}
	if !sameOrigin(r) {
		writeError(w, http.StatusForbidden, "origin_not_allowed", "请求来源不被允许。")
		return
	}

	remoteIP := clientIP(r, h.config.TrustedProxyCIDRs)
	retryAfter, err := h.database.AllowSubmission(r.Context(), remoteIP, []byte(h.config.TurnstileSecret), time.Now(), h.config.SubmissionLimit, h.config.SubmissionLimitWindow)
	if err != nil {
		h.logger.Error("submission rate limit check failed")
		writeError(w, http.StatusInternalServerError, "request_failed", "暂时无法提交，请稍后再试。")
		return
	}
	if retryAfter > 0 {
		seconds := int(math.Ceil(retryAfter.Seconds()))
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeError(w, http.StatusTooManyRequests, "rate_limited", "提交次数过多，请稍后再试。")
		return
	}

	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "请求格式必须是 JSON。")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	defer r.Body.Close()
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request submissionRequest
	if err := decoder.Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "提交内容格式不正确。")
		return
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_request", "提交内容格式不正确。")
		return
	}
	if err := h.validateSubmission(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_submission", err.Error())
		return
	}

	verifyCtx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	err = h.verifier.Verify(verifyCtx, request.TurnstileToken)
	cancel()
	if errors.Is(err, turnstile.ErrRejected) {
		writeError(w, http.StatusBadRequest, "turnstile_rejected", "人机验证未通过，请重新验证。")
		return
	}
	if err != nil {
		h.logger.Error("Turnstile verification unavailable")
		writeError(w, http.StatusServiceUnavailable, "turnstile_unavailable", "人机验证暂时不可用，请稍后再试。")
		return
	}

	now := time.Now().UTC()
	conversationID, err := security.GenerateConversationID(now)
	if err != nil {
		h.logger.Error("generate conversation identifier failed")
		writeError(w, http.StatusInternalServerError, "request_failed", "暂时无法提交，请稍后再试。")
		return
	}
	credential, err := security.GenerateCredential()
	if err != nil {
		h.logger.Error("generate visitor credential failed")
		writeError(w, http.StatusInternalServerError, "request_failed", "暂时无法提交，请稍后再试。")
		return
	}
	if err := r.Context().Err(); err != nil {
		writeError(w, http.StatusServiceUnavailable, "request_cancelled", "请求已取消，请重试。")
		return
	}
	select {
	case h.hashSlots <- struct{}{}:
		defer func() { <-h.hashSlots }()
	case <-r.Context().Done():
		writeError(w, http.StatusServiceUnavailable, "request_cancelled", "请求已取消，请重试。")
		return
	}
	credentialHash, err := security.HashCredential(credential)
	if err != nil {
		h.logger.Error("hash visitor credential failed")
		writeError(w, http.StatusInternalServerError, "request_failed", "暂时无法提交，请稍后再试。")
		return
	}
	err = h.database.CreateSubmission(r.Context(), store.Submission{
		ID:             conversationID,
		CredentialHash: credentialHash,
		ChannelID:      request.Channel,
		Nickname:       request.Nickname,
		Title:          request.Title,
		Email:          request.Email,
		ReplyRequested: request.ReplyRequested,
		Body:           request.Body,
		CreatedAt:      now,
		Recipients:     h.config.TelegramAdminIDs,
	})
	if err != nil {
		h.logger.Error("save visitor submission failed")
		writeError(w, http.StatusInternalServerError, "request_failed", "暂时无法提交，请稍后再试。")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]string{
		"id":         conversationID,
		"credential": credential,
	})
}

func (h *handler) lookupConversation(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请使用表单提交。")
		return
	}
	if !sameOrigin(r) {
		writeError(w, http.StatusForbidden, "origin_not_allowed", "请求来源不被允许。")
		return
	}
	var request conversationCredentialRequest
	if err := decodeJSONBody(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "查询内容格式不正确。")
		return
	}
	conversation, ok := h.authorizeConversation(w, r, request.ID, request.Credential)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, conversation)
}

func (h *handler) appendVisitorMessage(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请使用表单提交。")
		return
	}
	if !sameOrigin(r) {
		writeError(w, http.StatusForbidden, "origin_not_allowed", "请求来源不被允许。")
		return
	}
	var request visitorMessageRequest
	if err := decodeJSONBody(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "留言内容格式不正确。")
		return
	}
	request.Body = strings.TrimSpace(request.Body)
	if !validText(request.Body, 1, 10000) {
		writeError(w, http.StatusBadRequest, "invalid_message", "留言内容不能为空，且不能超过 10000 个字符。")
		return
	}
	if _, ok := h.authorizeConversation(w, r, request.ID, request.Credential); !ok {
		return
	}
	err := h.database.AddVisitorMessage(r.Context(), strings.TrimSpace(request.ID), request.Body, time.Now().UTC(), h.config.TelegramAdminIDs)
	if errors.Is(err, store.ErrConversationArchived) {
		writeError(w, http.StatusConflict, "conversation_archived", "该留言已归档，无法继续发送消息。")
		return
	}
	if err != nil {
		h.logger.Error("save visitor follow-up failed")
		writeError(w, http.StatusInternalServerError, "request_failed", "暂时无法发送，请稍后再试。")
		return
	}
	conversation, err := h.database.GetConversationThread(r.Context(), strings.TrimSpace(request.ID))
	if err != nil {
		h.logger.Error("read conversation after visitor message failed")
		writeError(w, http.StatusInternalServerError, "request_failed", "暂时无法读取留言，请稍后再试。")
		return
	}
	writeJSON(w, http.StatusCreated, conversation)
}

func (h *handler) authorizeConversation(w http.ResponseWriter, r *http.Request, id, credential string) (store.Conversation, bool) {
	id = strings.TrimSpace(id)
	credential = strings.TrimSpace(credential)
	validID := security.ValidConversationID(id)
	rateLimitID := id
	if !validID {
		rateLimitID = "<invalid-id>"
	}
	retryAfter, err := h.database.AllowCredentialAttempt(
		r.Context(), clientIP(r, h.config.TrustedProxyCIDRs), rateLimitID,
		[]byte(h.config.TurnstileSecret), time.Now(), h.config.ConversationLimit, h.config.ConversationWindow,
	)
	if err != nil {
		h.logger.Error("conversation rate limit check failed")
		writeError(w, http.StatusInternalServerError, "request_failed", "暂时无法查询，请稍后再试。")
		return store.Conversation{}, false
	}
	if retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retryAfter.Seconds()))))
		writeError(w, http.StatusTooManyRequests, "rate_limited", "查询或留言次数过多，请稍后再试。")
		return store.Conversation{}, false
	}

	var conversation store.Conversation
	hash := ""
	found := false
	if validID {
		conversation, err = h.database.GetConversation(r.Context(), id)
		if err != nil && !errors.Is(err, store.ErrConversationNotFound) {
			h.logger.Error("read conversation failed")
			writeError(w, http.StatusInternalServerError, "request_failed", "暂时无法查询，请稍后再试。")
			return store.Conversation{}, false
		}
		if err == nil {
			hash = conversation.CredentialHash
			found = true
		}
	}
	validCredential, err := h.verifyCredential(r.Context(), hash, credential)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			writeError(w, http.StatusServiceUnavailable, "request_cancelled", "查询已取消，请重试。")
			return store.Conversation{}, false
		}
		h.logger.Error("verify visitor credential failed")
		writeError(w, http.StatusInternalServerError, "request_failed", "暂时无法查询，请稍后再试。")
		return store.Conversation{}, false
	}
	if !validID || !found || !validCredential {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "留言编号或查询凭证不正确。")
		return store.Conversation{}, false
	}
	conversation, err = h.database.GetConversationThread(r.Context(), id)
	if err != nil {
		h.logger.Error("read conversation messages failed")
		writeError(w, http.StatusInternalServerError, "request_failed", "暂时无法查询，请稍后再试。")
		return store.Conversation{}, false
	}
	return conversation, true
}

func (h *handler) verifyCredential(ctx context.Context, hash, credential string) (bool, error) {
	select {
	case h.hashSlots <- struct{}{}:
		defer func() { <-h.hashSlots }()
	case <-ctx.Done():
		return false, ctx.Err()
	}
	return security.VerifyCredentialOrDummy(hash, credential)
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, target any) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return fmt.Errorf("request content type must be application/json")
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	defer r.Body.Close()
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return fmt.Errorf("request must contain one JSON value")
	}
	return nil
}

func (h *handler) validateSubmission(request *submissionRequest) error {
	request.Nickname = strings.TrimSpace(request.Nickname)
	request.Title = strings.TrimSpace(request.Title)
	request.Body = strings.TrimSpace(request.Body)
	request.Email = strings.TrimSpace(request.Email)
	request.Channel = strings.TrimSpace(request.Channel)
	request.TurnstileToken = strings.TrimSpace(request.TurnstileToken)

	if !validText(request.Nickname, 1, 80) {
		return errors.New("昵称不能为空，且不能超过 80 个字符。")
	}
	if !validText(request.Title, 1, 120) {
		return errors.New("标题不能为空，且不能超过 120 个字符。")
	}
	if !validText(request.Body, 1, 10000) {
		return errors.New("留言内容不能为空，且不能超过 10000 个字符。")
	}
	if request.Email != "" {
		if !validText(request.Email, 1, 254) {
			return errors.New("邮箱地址长度不正确。")
		}
		parsed, err := mail.ParseAddress(request.Email)
		if err != nil || parsed.Address != request.Email {
			return errors.New("邮箱地址格式不正确。")
		}
	}
	if _, ok := h.channelIDs[request.Channel]; !ok {
		return errors.New("请选择有效频道。")
	}
	if request.TurnstileToken == "" || len(request.TurnstileToken) > 2048 {
		return errors.New("请完成人机验证。")
	}
	return nil
}

func validText(value string, min, max int) bool {
	if !utf8.ValidString(value) || len(value) > max*4 {
		return false
	}
	length := utf8.RuneCountInString(value)
	return length >= min && length <= max
}

func setAPIHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"error": code, "message": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		return
	}
}

func (h *handler) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' https://challenges.cloudflare.com; style-src 'self'; img-src 'self' data:; connect-src 'self' https://challenges.cloudflare.com; frame-src https://challenges.cloudflare.com; base-uri 'self'; form-action 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return false
	}
	return strings.EqualFold(parsed.Host, r.Host)
}

func clientIP(r *http.Request, trusted []netip.Prefix) string {
	remoteHost, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		remoteHost = r.RemoteAddr
	}
	remote, err := netip.ParseAddr(remoteHost)
	if err != nil {
		return "unknown"
	}
	remote = remote.Unmap()
	if !isTrusted(remote, trusted) {
		return remote.String()
	}
	forwarded := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
	if len(forwarded) == 1 && strings.TrimSpace(forwarded[0]) == "" {
		return remote.String()
	}
	current := remote
	for index := len(forwarded) - 1; index >= 0; index-- {
		if !isTrusted(current, trusted) {
			break
		}
		candidate, err := netip.ParseAddr(strings.TrimSpace(forwarded[index]))
		if err != nil {
			return remote.String()
		}
		current = candidate.Unmap()
	}
	return current.String()
}

func isTrusted(address netip.Addr, trusted []netip.Prefix) bool {
	for _, prefix := range trusted {
		if prefix.Contains(address) {
			return true
		}
	}
	return false
}
