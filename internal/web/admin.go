package web

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xuufaa/huiyin/internal/exporter"
	"github.com/xuufaa/huiyin/internal/security"
	"github.com/xuufaa/huiyin/internal/store"
)

const (
	adminSessionCookie = "huiyin_admin_session"
	adminSessionTTL    = 12 * time.Hour
	adminLoginLimit    = 20
	adminLoginWindow   = 15 * time.Minute
	adminPageSize      = 30
)

type adminConversation struct {
	ID             string          `json:"id"`
	ChannelID      string          `json:"channel"`
	Nickname       string          `json:"nickname"`
	Title          string          `json:"title"`
	Status         string          `json:"status"`
	CreatedAt      time.Time       `json:"createdAt"`
	UpdatedAt      time.Time       `json:"updatedAt"`
	Email          string          `json:"email,omitempty"`
	ReplyRequested bool            `json:"replyRequested"`
	Messages       []store.Message `json:"messages,omitempty"`
}

func (h *handler) adminRoot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

func (h *handler) adminPage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/admin/" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h.config.AdminPasswordHash == "" {
		http.NotFound(w, r)
		return
	}
	if !h.hasAdminSession(r) {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	h.writeAdminPage(w, "assets/admin.html")
}

func (h *handler) adminLogin(w http.ResponseWriter, r *http.Request) {
	if h.config.AdminPasswordHash == "" {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.writeAdminPage(w, "assets/admin-login.html")
	case http.MethodPost:
		h.adminLoginPost(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不被允许。")
	}
}

func (h *handler) adminLoginPost(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	if !strictSameOrigin(r) {
		writeError(w, http.StatusForbidden, "origin_not_allowed", "请求来源不被允许。")
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/x-www-form-urlencoded" {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "登录请求格式不正确。")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	defer r.Body.Close()
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "登录请求格式不正确。")
		return
	}
	password := r.PostForm.Get("password")
	if !utf8.ValidString(password) || len(password) > 1024 {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "密码不正确。")
		return
	}

	retryAfter, err := h.database.AllowSubmission(
		r.Context(),
		clientIP(r, h.config.TrustedProxyCIDRs),
		[]byte(h.config.AdminPasswordHash),
		time.Now(),
		adminLoginLimit,
		adminLoginWindow,
	)
	if err != nil {
		h.logger.Error("admin login rate limit check failed")
		writeError(w, http.StatusInternalServerError, "request_failed", "暂时无法登录，请稍后再试。")
		return
	}
	if retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds()+1)))
		writeError(w, http.StatusTooManyRequests, "rate_limited", "登录尝试过多，请稍后再试。")
		return
	}

	select {
	case h.hashSlots <- struct{}{}:
		defer func() { <-h.hashSlots }()
	case <-r.Context().Done():
		writeError(w, http.StatusServiceUnavailable, "request_cancelled", "登录请求已取消，请重试。")
		return
	}
	valid, err := security.VerifyAdminPassword(h.config.AdminPasswordHash, password)
	if err != nil {
		h.logger.Error("admin password hash verification failed")
		writeError(w, http.StatusInternalServerError, "request_failed", "暂时无法登录，请稍后再试。")
		return
	}
	if !valid {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "密码不正确。")
		return
	}

	token := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, token); err != nil {
		h.logger.Error("admin session generation failed")
		writeError(w, http.StatusInternalServerError, "request_failed", "暂时无法登录，请稍后再试。")
		return
	}
	tokenString := hex.EncodeToString(token)
	tokenHash := sha256.Sum256([]byte(tokenString))
	expiresAt := time.Now().Add(adminSessionTTL)
	h.sessionMu.Lock()
	h.pruneAdminSessionsLocked(time.Now())
	h.sessions[tokenHash] = expiresAt
	h.sessionMu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     adminSessionCookie,
		Value:    tokenString,
		Path:     "/admin",
		Expires:  expiresAt,
		MaxAge:   int(adminSessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, map[string]string{"redirect": "/admin/"})
}

func (h *handler) adminLogout(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请使用表单提交。")
		return
	}
	if !strictSameOrigin(r) {
		writeError(w, http.StatusForbidden, "origin_not_allowed", "请求来源不被允许。")
		return
	}
	if cookie, err := r.Cookie(adminSessionCookie); err == nil {
		hash := sha256.Sum256([]byte(cookie.Value))
		h.sessionMu.Lock()
		delete(h.sessions, hash)
		h.sessionMu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{
		Name:     adminSessionCookie,
		Value:    "",
		Path:     "/admin",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.config.AdminPasswordHash == "" {
			http.NotFound(w, r)
			return
		}
		if !h.hasAdminSession(r) {
			if strings.HasPrefix(r.URL.Path, "/admin/api/") {
				setAPIHeaders(w)
				writeError(w, http.StatusUnauthorized, "unauthorized", "请重新登录。")
				return
			}
			http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *handler) hasAdminSession(r *http.Request) bool {
	cookie, err := r.Cookie(adminSessionCookie)
	if err != nil || len(cookie.Value) != 64 {
		return false
	}
	hash := sha256.Sum256([]byte(cookie.Value))
	now := time.Now()
	h.sessionMu.Lock()
	defer h.sessionMu.Unlock()
	h.pruneAdminSessionsLocked(now)
	expiresAt, ok := h.sessions[hash]
	return ok && now.Before(expiresAt)
}

func (h *handler) pruneAdminSessionsLocked(now time.Time) {
	for hash, expiresAt := range h.sessions {
		if !now.Before(expiresAt) {
			delete(h.sessions, hash)
		}
	}
}

func (h *handler) writeAdminPage(w http.ResponseWriter, path string) {
	content, err := assets.ReadFile(path)
	if err != nil {
		h.logger.Error("read admin page failed")
		http.Error(w, "page unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	_, _ = w.Write(content)
}

func (h *handler) adminConversations(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不被允许。")
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(query) > 100 {
		writeError(w, http.StatusBadRequest, "invalid_query", "搜索内容不能超过 100 个字符。")
		return
	}
	status := r.URL.Query().Get("status")
	if status != "" && !validAdminStatus(status) {
		writeError(w, http.StatusBadRequest, "invalid_status", "筛选状态不正确。")
		return
	}
	page := 1
	if value := r.URL.Query().Get("page"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > 100000 {
			writeError(w, http.StatusBadRequest, "invalid_page", "页码不正确。")
			return
		}
		page = parsed
	}
	items, total, err := h.database.ListAdminConversations(r.Context(), query, status, adminPageSize, (page-1)*adminPageSize)
	if err != nil {
		h.logger.Error("admin conversation list failed")
		writeError(w, http.StatusInternalServerError, "request_failed", "暂时无法读取留言。")
		return
	}
	response := make([]adminConversation, 0, len(items))
	for _, item := range items {
		response = append(response, toAdminConversation(item))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":    response,
		"total":    total,
		"page":     page,
		"pageSize": adminPageSize,
	})
}

func (h *handler) adminConversation(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	const prefix = "/admin/api/conversations/"
	remainder := strings.TrimPrefix(r.URL.Path, prefix)
	parts := strings.Split(remainder, "/")
	if len(parts) == 0 || !security.ValidConversationID(parts[0]) {
		writeError(w, http.StatusNotFound, "not_found", "没有找到这条留言。")
		return
	}
	id := parts[0]
	if len(parts) == 1 {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不被允许。")
			return
		}
		conversation, err := h.database.GetConversationThread(r.Context(), id)
		if errors.Is(err, store.ErrConversationNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "没有找到这条留言。")
			return
		}
		if err != nil {
			h.logger.Error("admin conversation read failed")
			writeError(w, http.StatusInternalServerError, "request_failed", "暂时无法读取留言。")
			return
		}
		writeJSON(w, http.StatusOK, toAdminConversation(conversation))
		return
	}
	if len(parts) != 2 || (parts[1] != "messages" && parts[1] != "status") {
		writeError(w, http.StatusNotFound, "not_found", "没有找到这条留言。")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请使用表单提交。")
		return
	}
	if !strictSameOrigin(r) {
		writeError(w, http.StatusForbidden, "origin_not_allowed", "请求来源不被允许。")
		return
	}
	if parts[1] == "messages" {
		h.adminReply(w, r, id)
		return
	}
	h.adminSetStatus(w, r, id)
}

func (h *handler) adminReply(w http.ResponseWriter, r *http.Request, id string) {
	var request struct {
		Body string `json:"body"`
	}
	if err := decodeAdminJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "回复内容格式不正确。")
		return
	}
	request.Body = strings.TrimSpace(request.Body)
	if !validText(request.Body, 1, 10000) {
		writeError(w, http.StatusBadRequest, "invalid_message", "回复不能为空，且不能超过 10000 个字符。")
		return
	}
	if err := h.database.AddAdminWebReply(r.Context(), id, request.Body, time.Now()); err != nil {
		switch {
		case errors.Is(err, store.ErrConversationNotFound):
			writeError(w, http.StatusNotFound, "not_found", "没有找到这条留言。")
		case errors.Is(err, store.ErrConversationArchived):
			writeError(w, http.StatusConflict, "conversation_archived", "已归档的留言不能回复。")
		default:
			h.logger.Error("admin conversation reply failed")
			writeError(w, http.StatusInternalServerError, "request_failed", "暂时无法发送回复。")
		}
		return
	}
	conversation, err := h.database.GetConversationThread(r.Context(), id)
	if err != nil {
		h.logger.Error("admin conversation reread failed")
		writeError(w, http.StatusInternalServerError, "request_failed", "回复已保存，但暂时无法刷新会话。")
		return
	}
	writeJSON(w, http.StatusCreated, toAdminConversation(conversation))
}

func (h *handler) adminSetStatus(w http.ResponseWriter, r *http.Request, id string) {
	var request struct {
		Status string `json:"status"`
	}
	if err := decodeAdminJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "状态请求格式不正确。")
		return
	}
	if !validAdminStatus(request.Status) {
		writeError(w, http.StatusBadRequest, "invalid_status", "状态值不正确。")
		return
	}
	if err := h.database.SetAdminConversationStatus(r.Context(), id, request.Status, time.Now()); err != nil {
		if errors.Is(err, store.ErrConversationNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "没有找到这条留言。")
			return
		}
		h.logger.Error("admin conversation status update failed")
		writeError(w, http.StatusInternalServerError, "request_failed", "暂时无法更新状态。")
		return
	}
	conversation, err := h.database.GetConversationThread(r.Context(), id)
	if err != nil {
		h.logger.Error("admin conversation reread failed")
		writeError(w, http.StatusInternalServerError, "request_failed", "状态已保存，但暂时无法刷新会话。")
		return
	}
	writeJSON(w, http.StatusOK, toAdminConversation(conversation))
}

func (h *handler) adminExport(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不被允许。")
		return
	}
	format := strings.ToLower(r.URL.Query().Get("format"))
	if format != exporter.FormatCSV && format != exporter.FormatJSON {
		writeError(w, http.StatusBadRequest, "invalid_format", "导出格式必须是 CSV 或 JSON。")
		return
	}
	directory, err := os.MkdirTemp("", "huiyin-admin-export-")
	if err != nil {
		h.logger.Error("create admin export directory failed")
		writeError(w, http.StatusInternalServerError, "export_failed", "暂时无法导出留言。")
		return
	}
	defer func() {
		if err := os.RemoveAll(directory); err != nil {
			h.logger.Error("remove admin export temporary directory failed")
		}
	}()
	filename := "huiyin-conversations-" + time.Now().UTC().Format("20060102") + "." + format
	path := filepath.Join(directory, filename)
	if err := exporter.WriteFile(r.Context(), h.database, format, path); err != nil {
		h.logger.Error("admin export failed")
		writeError(w, http.StatusInternalServerError, "export_failed", "暂时无法导出留言。")
		return
	}
	file, err := os.Open(path)
	if err != nil {
		h.logger.Error("open admin export failed")
		writeError(w, http.StatusInternalServerError, "export_failed", "暂时无法导出留言。")
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		h.logger.Error("stat admin export failed")
		writeError(w, http.StatusInternalServerError, "export_failed", "暂时无法导出留言。")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	if format == exporter.FormatCSV {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	}
	http.ServeContent(w, r, filename, info.ModTime(), file)
}

func decodeAdminJSON(w http.ResponseWriter, r *http.Request, destination any) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return fmt.Errorf("content type must be application/json")
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	defer r.Body.Close()
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return fmt.Errorf("unexpected trailing JSON")
	}
	return nil
}

func toAdminConversation(conversation store.Conversation) adminConversation {
	return adminConversation{
		ID:             conversation.ID,
		ChannelID:      conversation.ChannelID,
		Nickname:       conversation.Nickname,
		Title:          conversation.Title,
		Status:         conversation.Status,
		CreatedAt:      conversation.CreatedAt,
		UpdatedAt:      conversation.UpdatedAt,
		Email:          conversation.Email,
		ReplyRequested: conversation.ReplyRequested,
		Messages:       conversation.Messages,
	}
}

func strictSameOrigin(r *http.Request) bool {
	return r.Header.Get("Origin") != "" && sameOrigin(r)
}

func validAdminStatus(status string) bool {
	switch status {
	case "pending", "in_progress", "completed", "archived":
		return true
	default:
		return false
	}
}
