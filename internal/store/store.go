package store

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/xuufaa/huiyin/internal/config"
	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

type Store struct {
	db          *sql.DB
	rateLimitMu sync.Mutex
}

type rowQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type rowsQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type Submission struct {
	ID             string
	CredentialHash string
	ChannelID      string
	Nickname       string
	Title          string
	Email          string
	ReplyRequested bool
	Body           string
	CreatedAt      time.Time
	Recipients     []int64
}

type Conversation struct {
	ID             string    `json:"id"`
	ChannelID      string    `json:"channel"`
	Nickname       string    `json:"nickname"`
	Title          string    `json:"title"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
	Email          string    `json:"-"`
	ReplyRequested bool      `json:"-"`
	CredentialHash string    `json:"-"`
	Messages       []Message `json:"messages"`
}

type Message struct {
	Sender    string    `json:"sender"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
}

type OutboxItem struct {
	ID             int64
	RecipientID    int64
	Attempts       int
	ConversationID string
	ChannelID      string
	Nickname       string
	Title          string
	ReplyRequested bool
	Body           string
}

var (
	ErrConversationNotFound = errors.New("conversation not found")
	ErrConversationArchived = errors.New("conversation is archived")
)

func Open(ctx context.Context, path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("database path is empty")
	}
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absolutePath), 0700); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}
	file, err := os.OpenFile(absolutePath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open database file: %w", err)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("close database file: %w", err)
	}
	if err := os.Chmod(absolutePath, 0600); err != nil {
		return nil, fmt.Errorf("secure database file permissions: %w", err)
	}
	return openSQLite(ctx, absolutePath, false)
}

func OpenReadOnly(ctx context.Context, path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("database path is empty")
	}
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path: %w", err)
	}
	info, err := os.Stat(absolutePath)
	if err != nil {
		return nil, fmt.Errorf("inspect database file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("database path is not a regular file")
	}
	return openSQLite(ctx, absolutePath, true)
}

func openSQLite(ctx context.Context, absolutePath string, readOnly bool) (*Store, error) {
	databaseURL := url.URL{Scheme: "file", Path: filepath.ToSlash(absolutePath)}
	query := url.Values{}
	query.Add("_pragma", "busy_timeout(5000)")
	if readOnly {
		query.Set("mode", "ro")
		query.Add("_pragma", "query_only(1)")
	} else {
		query.Add("_pragma", "journal_mode(WAL)")
		query.Add("_pragma", "foreign_keys(1)")
	}
	databaseURL.RawQuery = query.Encode()

	db, err := sql.Open("sqlite", databaseURL.String())
	if err != nil {
		return nil, fmt.Errorf("open SQLite database: %w", err)
	}
	db.SetMaxOpenConns(5)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(0)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("connect to SQLite database: %w", err)
	}
	var journalMode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("read SQLite journal mode: %w", err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		_ = db.Close()
		return nil, fmt.Errorf("SQLite journal mode is %q, want WAL", journalMode)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) Migrate(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`)
	if err != nil {
		return fmt.Errorf("create migration table: %w", err)
	}
	var current int
	if err := s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&current); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	migrations := []struct {
		version int
		path    string
	}{
		{version: 1, path: "migrations/001_initial.sql"},
		{version: 2, path: "migrations/002_conversation_interactions.sql"},
	}
	if current > migrations[len(migrations)-1].version {
		return fmt.Errorf("database schema version %d is newer than this application", current)
	}
	for _, item := range migrations {
		if current >= item.version {
			continue
		}
		migration, err := migrationFiles.ReadFile(item.path)
		if err != nil {
			return fmt.Errorf("read migration %d: %w", item.version, err)
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", item.version, err)
		}
		for _, statement := range strings.Split(string(migration), ";") {
			statement = strings.TrimSpace(statement)
			if statement == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("apply migration %d: %w", item.version, err)
			}
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations(version, applied_at) VALUES(?, ?)", item.version, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %d: %w", item.version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", item.version, err)
		}
	}
	return nil
}

func (s *Store) EnsureChannels(ctx context.Context, channels []config.Channel) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin channel configuration: %w", err)
	}
	defer tx.Rollback()
	for _, channel := range channels {
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO channels(id, label) VALUES(?, ?) ON CONFLICT(id) DO UPDATE SET label = excluded.label",
			channel.ID, channel.Label,
		); err != nil {
			return fmt.Errorf("save channel configuration: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit channel configuration: %w", err)
	}
	return nil
}

func (s *Store) CreateSubmission(ctx context.Context, submission Submission) error {
	if len(submission.Recipients) == 0 {
		return fmt.Errorf("at least one notification recipient is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin conversation transaction: %w", err)
	}
	defer tx.Rollback()

	createdAt := submission.CreatedAt.UTC().Format("2006-01-02T15:04:05.000000000Z")
	var email any
	if submission.Email != "" {
		email = submission.Email
	}
	replyRequested := 0
	if submission.ReplyRequested {
		replyRequested = 1
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO conversations
		(id, credential_hash, channel_id, nickname, title, email, reply_requested, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?)`,
		submission.ID, submission.CredentialHash, submission.ChannelID, submission.Nickname,
		submission.Title, email, replyRequested, createdAt, createdAt,
	); err != nil {
		return fmt.Errorf("save conversation: %w", err)
	}
	result, err := tx.ExecContext(ctx,
		"INSERT INTO messages(conversation_id, sender, body, created_at) VALUES(?, 'visitor', ?, ?)",
		submission.ID, submission.Body, createdAt,
	)
	if err != nil {
		return fmt.Errorf("save initial message: %w", err)
	}
	messageID, err := result.LastInsertId()
	if err != nil {
		return fmt.Errorf("read initial message ID: %w", err)
	}
	for _, recipientID := range submission.Recipients {
		if _, err := tx.ExecContext(ctx, `INSERT INTO notification_outbox
			(conversation_id, message_id, recipient_id, next_attempt_at)
			VALUES (?, ?, ?, ?)`,
			submission.ID, messageID, recipientID, time.Now().UTC().UnixMilli(),
		); err != nil {
			return fmt.Errorf("queue administrator notification: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit conversation: %w", err)
	}
	return nil
}

func (s *Store) GetConversation(ctx context.Context, id string) (Conversation, error) {
	return readConversation(ctx, s.db, id)
}

func (s *Store) GetConversationThread(ctx context.Context, id string) (Conversation, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Conversation{}, fmt.Errorf("begin conversation read: %w", err)
	}
	defer tx.Rollback()
	conversation, err := readConversation(ctx, tx, id)
	if err != nil {
		return Conversation{}, err
	}
	conversation.Messages, err = listMessages(ctx, tx, id, 0)
	if err != nil {
		return Conversation{}, err
	}
	if err := tx.Commit(); err != nil {
		return Conversation{}, fmt.Errorf("commit conversation read: %w", err)
	}
	return conversation, nil
}

func readConversation(ctx context.Context, queryer rowQueryer, id string) (Conversation, error) {
	var conversation Conversation
	var createdAt, updatedAt string
	var replyRequested int
	var email sql.NullString
	err := queryer.QueryRowContext(ctx, `SELECT id, credential_hash, channel_id, nickname, title, email,
		reply_requested, status, created_at, updated_at FROM conversations WHERE id = ?`, id).Scan(
		&conversation.ID, &conversation.CredentialHash, &conversation.ChannelID,
		&conversation.Nickname, &conversation.Title, &email, &replyRequested,
		&conversation.Status, &createdAt, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Conversation{}, ErrConversationNotFound
	}
	if err != nil {
		return Conversation{}, fmt.Errorf("read conversation: %w", err)
	}
	conversation.ReplyRequested = replyRequested != 0
	conversation.Email = email.String
	conversation.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return Conversation{}, fmt.Errorf("parse conversation creation time: %w", err)
	}
	conversation.UpdatedAt, err = time.Parse(time.RFC3339Nano, updatedAt)
	if err != nil {
		return Conversation{}, fmt.Errorf("parse conversation update time: %w", err)
	}
	return conversation, nil
}

func (s *Store) ListMessages(ctx context.Context, conversationID string) ([]Message, error) {
	return s.listMessages(ctx, conversationID, 0)
}

func (s *Store) ListRecentMessages(ctx context.Context, conversationID string, limit int) ([]Message, error) {
	if limit <= 0 || limit > 100 {
		return nil, fmt.Errorf("message limit must be between 1 and 100")
	}
	return s.listMessages(ctx, conversationID, limit)
}

func (s *Store) listMessages(ctx context.Context, conversationID string, limit int) ([]Message, error) {
	return listMessages(ctx, s.db, conversationID, limit)
}

func listMessages(ctx context.Context, queryer rowsQueryer, conversationID string, limit int) ([]Message, error) {
	query := `SELECT sender, body, created_at FROM messages
		WHERE conversation_id = ? ORDER BY created_at DESC, id DESC`
	if limit > 0 {
		query += " LIMIT ?"
	}
	var rows *sql.Rows
	var err error
	if limit > 0 {
		rows, err = queryer.QueryContext(ctx, query, conversationID, limit)
	} else {
		rows, err = queryer.QueryContext(ctx, query, conversationID)
	}
	if err != nil {
		return nil, fmt.Errorf("query conversation messages: %w", err)
	}
	defer rows.Close()
	var messages []Message
	for rows.Next() {
		var message Message
		var createdAt string
		if err := rows.Scan(&message.Sender, &message.Body, &createdAt); err != nil {
			return nil, fmt.Errorf("read conversation message: %w", err)
		}
		message.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt)
		if err != nil {
			return nil, fmt.Errorf("parse message creation time: %w", err)
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate conversation messages: %w", err)
	}
	for left, right := 0, len(messages)-1; left < right; left, right = left+1, right-1 {
		messages[left], messages[right] = messages[right], messages[left]
	}
	return messages, nil
}

func (s *Store) GetConversationForTelegramReply(ctx context.Context, updateID, chatID, replyToMessageID int64, now time.Time) (Conversation, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Conversation{}, false, fmt.Errorf("begin Telegram conversation lookup: %w", err)
	}
	defer tx.Rollback()
	claimed, err := claimTelegramUpdate(ctx, tx, updateID, now)
	if err != nil || !claimed {
		return Conversation{}, false, err
	}
	conversationID, _, found, err := resolveTelegramBinding(ctx, tx, chatID, replyToMessageID)
	if err != nil {
		return Conversation{}, false, err
	}
	if !found {
		if err := tx.Commit(); err != nil {
			return Conversation{}, false, fmt.Errorf("commit ignored Telegram conversation lookup: %w", err)
		}
		return Conversation{}, false, nil
	}
	conversation, err := readConversation(ctx, tx, conversationID)
	if err != nil {
		return Conversation{}, false, err
	}
	conversation.Messages, err = listMessages(ctx, tx, conversationID, 25)
	if err != nil {
		return Conversation{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return Conversation{}, false, fmt.Errorf("commit Telegram conversation lookup: %w", err)
	}
	return conversation, true, nil
}

func (s *Store) AddVisitorMessage(ctx context.Context, conversationID, body string, now time.Time, recipients []int64) error {
	if len(recipients) == 0 {
		return fmt.Errorf("at least one notification recipient is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin visitor message transaction: %w", err)
	}
	defer tx.Rollback()

	var status string
	if err := tx.QueryRowContext(ctx, "SELECT status FROM conversations WHERE id = ?", conversationID).Scan(&status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrConversationNotFound
		}
		return fmt.Errorf("read conversation status: %w", err)
	}
	if status == "archived" {
		return ErrConversationArchived
	}
	createdAt := now.UTC().Format(time.RFC3339Nano)
	result, err := tx.ExecContext(ctx,
		"INSERT INTO messages(conversation_id, sender, body, created_at) VALUES(?, 'visitor', ?, ?)",
		conversationID, body, createdAt,
	)
	if err != nil {
		return fmt.Errorf("save visitor message: %w", err)
	}
	messageID, err := result.LastInsertId()
	if err != nil {
		return fmt.Errorf("read visitor message ID: %w", err)
	}
	nextStatus := status
	if status == "completed" {
		nextStatus = "pending"
	}
	if _, err := tx.ExecContext(ctx, "UPDATE conversations SET status = ?, updated_at = ? WHERE id = ?",
		nextStatus, createdAt, conversationID); err != nil {
		return fmt.Errorf("update conversation after visitor message: %w", err)
	}
	for _, recipientID := range recipients {
		if _, err := tx.ExecContext(ctx, `INSERT INTO notification_outbox
			(conversation_id, message_id, recipient_id, next_attempt_at) VALUES (?, ?, ?, ?)`,
			conversationID, messageID, recipientID, now.UTC().UnixMilli()); err != nil {
			return fmt.Errorf("queue visitor message notification: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit visitor message: %w", err)
	}
	return nil
}

func (s *Store) MarkTelegramUpdateProcessed(ctx context.Context, updateID int64, now time.Time) error {
	if updateID < 0 {
		return fmt.Errorf("invalid Telegram update ID")
	}
	_, err := s.db.ExecContext(ctx, "INSERT OR IGNORE INTO telegram_updates(update_id, processed_at) VALUES(?, ?)",
		updateID, now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("record Telegram update: %w", err)
	}
	return nil
}

func (s *Store) TelegramUpdateOffset(ctx context.Context) (int64, error) {
	var offset int64
	if err := s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(update_id) + 1, 0) FROM telegram_updates").Scan(&offset); err != nil {
		return 0, fmt.Errorf("read Telegram update offset: %w", err)
	}
	return offset, nil
}

func (s *Store) BindTelegramReplyMessage(ctx context.Context, chatID, parentMessageID, newMessageID int64, now time.Time) error {
	if newMessageID <= 0 {
		return fmt.Errorf("invalid Telegram message ID")
	}
	var conversationID string
	if err := s.db.QueryRowContext(ctx, `SELECT conversation_id FROM telegram_message_bindings
		WHERE chat_id = ? AND telegram_message_id = ?`, chatID, parentMessageID).Scan(&conversationID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrConversationNotFound
		}
		return fmt.Errorf("resolve parent Telegram message binding: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO telegram_message_bindings
		(chat_id, telegram_message_id, conversation_id, created_at) VALUES(?, ?, ?, ?)
		ON CONFLICT(chat_id, telegram_message_id) DO NOTHING`,
		chatID, newMessageID, conversationID, now.UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("save Telegram reply message binding: %w", err)
	}
	return nil
}

func (s *Store) AddAdminReply(ctx context.Context, updateID, chatID, replyToMessageID int64, body string, now time.Time) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin administrator reply transaction: %w", err)
	}
	defer tx.Rollback()
	claimed, err := claimTelegramUpdate(ctx, tx, updateID, now)
	if err != nil || !claimed {
		return false, err
	}
	conversationID, status, found, err := resolveTelegramBinding(ctx, tx, chatID, replyToMessageID)
	if err != nil {
		return false, err
	}
	if !found || status == "archived" {
		if err := tx.Commit(); err != nil {
			return false, fmt.Errorf("commit ignored administrator reply: %w", err)
		}
		return false, nil
	}
	createdAt := now.UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO messages(conversation_id, sender, body, created_at) VALUES(?, 'admin', ?, ?)",
		conversationID, body, createdAt); err != nil {
		return false, fmt.Errorf("save administrator reply: %w", err)
	}
	nextStatus := "in_progress"
	if _, err := tx.ExecContext(ctx, "UPDATE conversations SET status = ?, updated_at = ? WHERE id = ?",
		nextStatus, createdAt, conversationID); err != nil {
		return false, fmt.Errorf("update conversation after administrator reply: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit administrator reply: %w", err)
	}
	return true, nil
}

func (s *Store) SetConversationStatus(ctx context.Context, updateID, chatID, replyToMessageID int64, status string, now time.Time) (bool, error) {
	if !validConversationStatus(status) {
		return false, fmt.Errorf("invalid conversation status")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin conversation status transaction: %w", err)
	}
	defer tx.Rollback()
	claimed, err := claimTelegramUpdate(ctx, tx, updateID, now)
	if err != nil || !claimed {
		return false, err
	}
	conversationID, _, found, err := resolveTelegramBinding(ctx, tx, chatID, replyToMessageID)
	if err != nil {
		return false, err
	}
	if !found {
		if err := tx.Commit(); err != nil {
			return false, fmt.Errorf("commit ignored conversation status update: %w", err)
		}
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, "UPDATE conversations SET status = ?, updated_at = ? WHERE id = ?",
		status, now.UTC().Format(time.RFC3339Nano), conversationID); err != nil {
		return false, fmt.Errorf("update conversation status: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit conversation status: %w", err)
	}
	return true, nil
}

func claimTelegramUpdate(ctx context.Context, tx *sql.Tx, updateID int64, now time.Time) (bool, error) {
	if updateID < 0 {
		return false, fmt.Errorf("invalid Telegram update ID")
	}
	result, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO telegram_updates(update_id, processed_at) VALUES(?, ?)",
		updateID, now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return false, fmt.Errorf("record Telegram update: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("check Telegram update deduplication: %w", err)
	}
	return count == 1, nil
}

func resolveTelegramBinding(ctx context.Context, tx *sql.Tx, chatID, messageID int64) (string, string, bool, error) {
	var conversationID, status string
	err := tx.QueryRowContext(ctx, `SELECT b.conversation_id, c.status
		FROM telegram_message_bindings b JOIN conversations c ON c.id = b.conversation_id
		WHERE b.chat_id = ? AND b.telegram_message_id = ?`, chatID, messageID).Scan(&conversationID, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("resolve Telegram message binding: %w", err)
	}
	return conversationID, status, true, nil
}

func validConversationStatus(status string) bool {
	switch status {
	case "pending", "in_progress", "completed", "archived":
		return true
	default:
		return false
	}
}

func (s *Store) AllowSubmission(ctx context.Context, ip string, rateLimitKey []byte, now time.Time, limit int, window time.Duration) (time.Duration, error) {
	if ip == "" {
		return 0, fmt.Errorf("invalid submission rate limit input")
	}
	return s.allowRateLimit(ctx, "submit:"+ip, rateLimitKey, now, limit, window)
}

func (s *Store) AllowCredentialAttempt(ctx context.Context, ip, conversationID string, rateLimitKey []byte, now time.Time, limit int, window time.Duration) (time.Duration, error) {
	if ip == "" || conversationID == "" {
		return 0, fmt.Errorf("invalid conversation rate limit input")
	}
	return s.allowRateLimit(ctx, "conversation:"+conversationID+":"+ip, rateLimitKey, now, limit, window)
}

func (s *Store) allowRateLimit(ctx context.Context, scope string, rateLimitKey []byte, now time.Time, limit int, window time.Duration) (time.Duration, error) {
	if len(rateLimitKey) < 16 || limit <= 0 || window <= 0 {
		return 0, fmt.Errorf("invalid rate limit input")
	}
	s.rateLimitMu.Lock()
	defer s.rateLimitMu.Unlock()
	keyDerivation := hmac.New(sha256.New, rateLimitKey)
	_, _ = keyDerivation.Write([]byte("huiyin-rate-limit-key-v1"))
	scopeHashMAC := hmac.New(sha256.New, keyDerivation.Sum(nil))
	_, _ = scopeHashMAC.Write([]byte(scope))
	scopeHash := hex.EncodeToString(scopeHashMAC.Sum(nil))
	cutoff := now.Add(-window).UnixMilli()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin rate limit transaction: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM rate_limit_events WHERE occurred_at <= ?", cutoff); err != nil {
		return 0, fmt.Errorf("prune expired rate limit events: %w", err)
	}
	var count int
	if err := tx.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM rate_limit_events WHERE scope_hash = ? AND occurred_at > ?",
		scopeHash, cutoff,
	).Scan(&count); err != nil {
		return 0, fmt.Errorf("count submission attempts: %w", err)
	}
	if count >= limit {
		var oldest int64
		if err := tx.QueryRowContext(ctx,
			"SELECT MIN(occurred_at) FROM rate_limit_events WHERE scope_hash = ? AND occurred_at > ?",
			scopeHash, cutoff,
		).Scan(&oldest); err != nil {
			return 0, fmt.Errorf("find rate limit retry time: %w", err)
		}
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			return 0, fmt.Errorf("finish rate limit check: %w", err)
		}
		retryAfter := time.Duration(oldest+window.Milliseconds()-now.UnixMilli()) * time.Millisecond
		if retryAfter < time.Second {
			retryAfter = time.Second
		}
		return retryAfter, nil
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO rate_limit_events(scope_hash, occurred_at) VALUES(?, ?)", scopeHash, now.UnixMilli()); err != nil {
		return 0, fmt.Errorf("record submission attempt: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit submission rate limit: %w", err)
	}
	return 0, nil
}

func (s *Store) DueNotifications(ctx context.Context, now time.Time, limit int) ([]OutboxItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT o.id, o.recipient_id, o.attempts,
		c.id, c.channel_id, c.nickname, c.title, c.reply_requested, m.body
		FROM notification_outbox o
		JOIN conversations c ON c.id = o.conversation_id
		JOIN messages m ON m.id = o.message_id
		WHERE o.delivered_at IS NULL AND o.next_attempt_at <= ?
		ORDER BY o.id LIMIT ?`, now.UTC().UnixMilli(), limit)
	if err != nil {
		return nil, fmt.Errorf("query due notifications: %w", err)
	}
	defer rows.Close()

	var items []OutboxItem
	for rows.Next() {
		var item OutboxItem
		var replyRequested int
		if err := rows.Scan(&item.ID, &item.RecipientID, &item.Attempts, &item.ConversationID,
			&item.ChannelID, &item.Nickname, &item.Title, &replyRequested, &item.Body); err != nil {
			return nil, fmt.Errorf("read due notification: %w", err)
		}
		item.ReplyRequested = replyRequested != 0
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate due notifications: %w", err)
	}
	return items, nil
}

func (s *Store) MarkNotificationDelivered(ctx context.Context, id, telegramMessageID int64, now time.Time) error {
	if telegramMessageID <= 0 {
		return fmt.Errorf("invalid Telegram message ID")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin notification delivery update: %w", err)
	}
	defer tx.Rollback()
	var chatID int64
	var conversationID string
	if err := tx.QueryRowContext(ctx, "SELECT recipient_id, conversation_id FROM notification_outbox WHERE id = ? AND delivered_at IS NULL",
		id).Scan(&chatID, &conversationID); err != nil {
		return fmt.Errorf("read pending notification: %w", err)
	}
	result, err := tx.ExecContext(ctx,
		"UPDATE notification_outbox SET delivered_at = ?, telegram_message_id = ?, last_error_code = NULL WHERE id = ? AND delivered_at IS NULL",
		now.UTC().Format(time.RFC3339Nano), telegramMessageID, id,
	)
	if err != nil {
		return fmt.Errorf("mark notification delivered: %w", err)
	}
	if count, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("check notification update: %w", err)
	} else if count != 1 {
		return fmt.Errorf("notification is no longer pending")
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO telegram_message_bindings
		(chat_id, telegram_message_id, conversation_id, created_at) VALUES(?, ?, ?, ?)
		ON CONFLICT(chat_id, telegram_message_id) DO NOTHING`,
		chatID, telegramMessageID, conversationID, now.UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("save Telegram message binding: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit notification delivery update: %w", err)
	}
	return nil
}

func (s *Store) MarkNotificationFailed(ctx context.Context, id int64, next time.Time, errorCode string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE notification_outbox
		SET attempts = attempts + 1, next_attempt_at = ?, last_error_code = ?
		WHERE id = ? AND delivered_at IS NULL`,
		next.UTC().UnixMilli(), errorCode, id,
	)
	if err != nil {
		return fmt.Errorf("schedule notification retry: %w", err)
	}
	return nil
}

func (s *Store) CountConversations(ctx context.Context) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM conversations").Scan(&count); err != nil {
		return 0, fmt.Errorf("count conversations: %w", err)
	}
	return count, nil
}

func (s *Store) Backup(ctx context.Context, destination string) error {
	if strings.TrimSpace(destination) == "" {
		return fmt.Errorf("backup destination is empty")
	}
	var schemaVersion int
	if err := s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&schemaVersion); err != nil {
		return fmt.Errorf("source database is not initialized: %w", err)
	}
	if schemaVersion < 1 {
		return fmt.Errorf("source database has no applied migrations")
	}
	absolutePath, err := filepath.Abs(destination)
	if err != nil {
		return fmt.Errorf("resolve backup destination: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absolutePath), 0700); err != nil {
		return fmt.Errorf("create backup directory: %w", err)
	}
	file, err := os.OpenFile(absolutePath, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return fmt.Errorf("create backup destination: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(absolutePath)
		return fmt.Errorf("close backup destination: %w", err)
	}
	quotedPath := strings.ReplaceAll(absolutePath, "'", "''")
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO '"+quotedPath+"'"); err != nil {
		_ = os.Remove(absolutePath)
		return fmt.Errorf("create SQLite backup: %w", err)
	}
	if err := os.Chmod(absolutePath, 0600); err != nil {
		_ = os.Remove(absolutePath)
		return fmt.Errorf("secure backup permissions: %w", err)
	}
	return nil
}
