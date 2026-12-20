package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xuufaa/huiyin/internal/config"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "huiyin.db")
	database, err := Open(ctx, databasePath)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(databasePath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("database permissions = %o, want 600", info.Mode().Perm())
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})
	if err := database.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := database.EnsureChannels(ctx, []config.Channel{{ID: "default", Label: "默认"}}); err != nil {
		t.Fatal(err)
	}
	return database
}

func TestMigrateUpgradesExistingVersionOneDatabase(t *testing.T) {
	database, err := Open(context.Background(), filepath.Join(t.TempDir(), "huiyin.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})
	if _, err := database.db.ExecContext(context.Background(), "CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	initialMigration, err := migrationFiles.ReadFile("migrations/001_initial.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range strings.Split(string(initialMigration), ";") {
		if statement = strings.TrimSpace(statement); statement != "" {
			if _, err := database.db.ExecContext(context.Background(), statement); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := database.db.ExecContext(context.Background(),
		"INSERT INTO schema_migrations(version, applied_at) VALUES(1, ?)", time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	var version int
	if err := database.db.QueryRowContext(context.Background(), "SELECT MAX(version) FROM schema_migrations").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 2 {
		t.Fatalf("schema version=%d, want 2", version)
	}
	if err := database.Migrate(context.Background()); err != nil {
		t.Fatalf("repeat migration: %v", err)
	}
}

func TestOpenReadOnlyDoesNotChangeDatabaseOrAllowWrites(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "huiyin.db")
	database, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := database.EnsureChannels(ctx, []config.Channel{{ID: "default", Label: "默认"}}); err != nil {
		t.Fatal(err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0640); err != nil {
		t.Fatal(err)
	}

	readOnly, err := OpenReadOnly(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer readOnly.Close()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0640 {
		t.Fatalf("read-only open changed database permissions to %o", info.Mode().Perm())
	}
	if _, err := readOnly.db.ExecContext(ctx, "CREATE TABLE forbidden_write (id INTEGER)"); err == nil {
		t.Fatal("read-only database accepted a write")
	}
}

func TestOpenReadOnlyDoesNotCreateMissingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.db")
	if _, err := OpenReadOnly(context.Background(), path); err == nil {
		t.Fatal("expected missing database to fail")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("read-only open created database, stat error=%v", err)
	}
}

func TestCreateSubmissionPersistsHashAndOutboxAtomically(t *testing.T) {
	ctx := context.Background()
	database := openTestStore(t)
	now := time.Now().UTC()
	const credential = "Abcdef234567"
	const hash = "argon2id-test-hash"
	err := database.CreateSubmission(ctx, Submission{
		ID:             "M20261220-123456",
		CredentialHash: hash,
		ChannelID:      "default",
		Nickname:       "访客",
		Title:          "咨询",
		Body:           "初始留言",
		CreatedAt:      now,
		Recipients:     []int64{1234, 5678},
	})
	if err != nil {
		t.Fatal(err)
	}

	var storedHash string
	if err := database.db.QueryRowContext(ctx, "SELECT credential_hash FROM conversations WHERE id = ?", "M20261220-123456").Scan(&storedHash); err != nil {
		t.Fatal(err)
	}
	if storedHash != hash || strings.Contains(storedHash, credential) {
		t.Fatalf("stored credential hash = %q", storedHash)
	}
	var messages, notifications int
	if err := database.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM messages").Scan(&messages); err != nil {
		t.Fatal(err)
	}
	if err := database.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM notification_outbox").Scan(&notifications); err != nil {
		t.Fatal(err)
	}
	if messages != 1 || notifications != 2 {
		t.Fatalf("messages=%d notifications=%d, want 1 and 2", messages, notifications)
	}
	items, err := database.DueNotifications(ctx, time.Now().Add(time.Second), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Body != "初始留言" {
		t.Fatalf("unexpected due notifications: %#v", items)
	}
}

func TestExportRecordsIncludesMessagesAndEmptyConversations(t *testing.T) {
	ctx := context.Background()
	database := openTestStore(t)
	if err := database.EnsureChannels(ctx, []config.Channel{
		{ID: "default", Label: "默认"},
		{ID: "support", Label: "售后"},
	}); err != nil {
		t.Fatal(err)
	}
	createdAt := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)
	if err := database.CreateSubmission(ctx, Submission{
		ID:             "M20261220-123456",
		CredentialHash: "must-not-be-exported",
		ChannelID:      "support",
		Nickname:       "访客",
		Title:          "订单问题",
		Email:          "guest@example.test",
		ReplyRequested: true,
		Body:           "初始留言",
		CreatedAt:      createdAt,
		Recipients:     []int64{1234},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := database.db.ExecContext(ctx,
		"INSERT INTO messages(conversation_id, sender, body, created_at) VALUES(?, 'admin', ?, ?)",
		"M20261220-123456", "已收到", createdAt.Add(time.Minute).Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	secondCreatedAt := createdAt.Add(2 * time.Minute).Format(time.RFC3339Nano)
	if _, err := database.db.ExecContext(ctx, `INSERT INTO conversations
		(id, credential_hash, channel_id, nickname, title, email, reply_requested, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"M20261220-654321", "second-secret-hash", "default", "访客二", "无消息会话", nil, 0, "pending",
		secondCreatedAt, secondCreatedAt); err != nil {
		t.Fatal(err)
	}

	var records []ExportRecord
	if err := database.ExportRecords(ctx, func(record ExportRecord) error {
		records = append(records, record)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 {
		t.Fatalf("export record count=%d, want 3", len(records))
	}
	if records[0].ConversationID != "M20261220-123456" ||
		records[0].ChannelLabel != "售后" || records[0].Email != "guest@example.test" ||
		!records[0].ReplyRequested || records[0].MessageBody != "初始留言" {
		t.Fatalf("unexpected first export record: %#v", records[0])
	}
	if records[1].MessageSender != "admin" || records[1].MessageBody != "已收到" {
		t.Fatalf("unexpected admin message export record: %#v", records[1])
	}
	if records[2].ConversationID != "M20261220-654321" || records[2].HasMessage {
		t.Fatalf("empty conversation missing or has unexpected message: %#v", records[2])
	}
}

func TestVisitorMessageReopensCompletedConversationAndQueuesNotifications(t *testing.T) {
	ctx := context.Background()
	database := openTestStore(t)
	now := time.Now().UTC()
	if err := database.CreateSubmission(ctx, Submission{
		ID:             "M20261220-123456",
		CredentialHash: "hash",
		ChannelID:      "default",
		Nickname:       "访客",
		Title:          "问题",
		Body:           "初始留言",
		CreatedAt:      now,
		Recipients:     []int64{1234},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := database.db.ExecContext(ctx, "UPDATE conversations SET status = 'completed' WHERE id = ?", "M20261220-123456"); err != nil {
		t.Fatal(err)
	}
	if err := database.AddVisitorMessage(ctx, "M20261220-123456", "补充说明", now.Add(time.Minute), []int64{1234, 5678}); err != nil {
		t.Fatal(err)
	}
	conversation, err := database.GetConversation(ctx, "M20261220-123456")
	if err != nil {
		t.Fatal(err)
	}
	if conversation.Status != "pending" {
		t.Fatalf("status = %q, want pending after visitor reply", conversation.Status)
	}
	messages, err := database.ListMessages(ctx, conversation.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 || messages[1].Sender != "visitor" || messages[1].Body != "补充说明" {
		t.Fatalf("unexpected conversation messages: %#v", messages)
	}
	items, err := database.DueNotifications(ctx, now.Add(2*time.Minute), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 || items[1].Body != "补充说明" || items[2].Body != "补充说明" {
		t.Fatalf("visitor reply notifications = %#v", items)
	}
}

func TestTelegramBindingsRepliesStatusAndUpdateDeduplication(t *testing.T) {
	ctx := context.Background()
	database := openTestStore(t)
	now := time.Now().UTC()
	if err := database.CreateSubmission(ctx, Submission{
		ID:             "M20261220-123456",
		CredentialHash: "hash",
		ChannelID:      "default",
		Nickname:       "访客",
		Title:          "问题",
		Body:           "初始留言",
		CreatedAt:      now,
		Recipients:     []int64{1234},
	}); err != nil {
		t.Fatal(err)
	}
	items, err := database.DueNotifications(ctx, now.Add(time.Second), 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("notifications = %#v, %v", items, err)
	}
	if err := database.MarkNotificationDelivered(ctx, items[0].ID, 901, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	applied, err := database.AddAdminReply(ctx, 10, 1234, 901, "管理员回复", now.Add(2*time.Second))
	if err != nil || !applied {
		t.Fatalf("admin reply applied=%t err=%v", applied, err)
	}
	applied, err = database.AddAdminReply(ctx, 10, 1234, 901, "重复回复", now.Add(3*time.Second))
	if err != nil || applied {
		t.Fatalf("duplicate reply applied=%t err=%v; want no-op", applied, err)
	}
	conversation, err := database.GetConversation(ctx, "M20261220-123456")
	if err != nil {
		t.Fatal(err)
	}
	if conversation.Status != "in_progress" {
		t.Fatalf("status = %q, want in_progress", conversation.Status)
	}
	messages, err := database.ListMessages(ctx, conversation.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 || messages[1].Sender != "admin" || messages[1].Body != "管理员回复" {
		t.Fatalf("unexpected messages after duplicate update: %#v", messages)
	}
	applied, err = database.SetConversationStatus(ctx, 11, 1234, 901, "completed", now.Add(4*time.Second))
	if err != nil || !applied {
		t.Fatalf("status update applied=%t err=%v", applied, err)
	}
	conversation, err = database.GetConversation(ctx, "M20261220-123456")
	if err != nil || conversation.Status != "completed" {
		t.Fatalf("status after admin update = %q, err=%v", conversation.Status, err)
	}
	if _, err := database.SetConversationStatus(ctx, 12, 1234, 901, "invalid", now); err == nil {
		t.Fatal("expected invalid status to fail")
	}
	offset, err := database.TelegramUpdateOffset(ctx)
	if err != nil || offset != 12 {
		t.Fatalf("Telegram update offset = %d, err=%v; want 12", offset, err)
	}
}

func TestArchivedConversationIsReadOnlyAndCredentialRateLimitScopesByID(t *testing.T) {
	ctx := context.Background()
	database := openTestStore(t)
	now := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)
	if err := database.CreateSubmission(ctx, Submission{
		ID:             "M20261220-123456",
		CredentialHash: "hash",
		ChannelID:      "default",
		Nickname:       "访客",
		Title:          "问题",
		Body:           "初始留言",
		CreatedAt:      now,
		Recipients:     []int64{1234},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := database.db.ExecContext(ctx, "UPDATE conversations SET status = 'archived' WHERE id = ?", "M20261220-123456"); err != nil {
		t.Fatal(err)
	}
	err := database.AddVisitorMessage(ctx, "M20261220-123456", "不能追加", now.Add(time.Minute), []int64{1234})
	if !errors.Is(err, ErrConversationArchived) {
		t.Fatalf("AddVisitorMessage error = %v, want ErrConversationArchived", err)
	}
	key := []byte("test-rate-limit-key-with-enough-entropy")
	if retry, err := database.AllowCredentialAttempt(ctx, "203.0.113.1", "M20261220-123456", key, now, 1, time.Minute); err != nil || retry != 0 {
		t.Fatalf("first credential attempt = %s, %v", retry, err)
	}
	if retry, err := database.AllowCredentialAttempt(ctx, "203.0.113.1", "M20261220-123456", key, now.Add(time.Second), 1, time.Minute); err != nil || retry <= 0 {
		t.Fatalf("repeated credential attempt = %s, %v", retry, err)
	}
	if retry, err := database.AllowCredentialAttempt(ctx, "203.0.113.1", "M20261220-654321", key, now.Add(time.Second), 1, time.Minute); err != nil || retry != 0 {
		t.Fatalf("different conversation attempt = %s, %v", retry, err)
	}
}

func TestAdminConversationSearchReplyAndStatus(t *testing.T) {
	database := openTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, submission := range []Submission{
		{ID: "M20261220-ABCDEFGH", CredentialHash: "hash-a", ChannelID: "default", Nickname: "Alice", Title: "Need help", Body: "price is 100%", CreatedAt: now, Recipients: []int64{1234}},
		{ID: "M20261220-JKLMNPQR", CredentialHash: "hash-b", ChannelID: "default", Nickname: "Bob", Title: "Other", Body: "unrelated", CreatedAt: now.Add(time.Second), Recipients: []int64{1234}},
	} {
		if err := database.CreateSubmission(ctx, submission); err != nil {
			t.Fatal(err)
		}
	}

	conversations, total, err := database.ListAdminConversations(ctx, "100%", "", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(conversations) != 1 || conversations[0].ID != "M20261220-ABCDEFGH" {
		t.Fatalf("search result total=%d conversations=%#v", total, conversations)
	}
	conversations, total, err = database.ListAdminConversations(ctx, "", "pending", 1, 0)
	if err != nil || total != 2 || len(conversations) != 1 {
		t.Fatalf("paginated list total=%d length=%d err=%v", total, len(conversations), err)
	}

	if err := database.AddAdminWebReply(ctx, "M20261220-ABCDEFGH", " 已回复 ", now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	conversation, err := database.GetConversationThread(ctx, "M20261220-ABCDEFGH")
	if err != nil {
		t.Fatal(err)
	}
	if conversation.Status != "in_progress" || len(conversation.Messages) != 2 ||
		conversation.Messages[1].Sender != "admin" || conversation.Messages[1].Body != "已回复" {
		t.Fatalf("unexpected web admin reply: %#v", conversation)
	}
	if err := database.SetAdminConversationStatus(ctx, conversation.ID, "completed", now.Add(3*time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := database.SetAdminConversationStatus(ctx, "M20261220-ZZZZZZZZ", "completed", now); !errors.Is(err, ErrConversationNotFound) {
		t.Fatalf("status update error=%v, want not found", err)
	}
	if err := database.SetAdminConversationStatus(ctx, conversation.ID, "invalid", now); err == nil {
		t.Fatal("invalid status was accepted")
	}
	if err := database.SetAdminConversationStatus(ctx, conversation.ID, "archived", now.Add(4*time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := database.AddAdminWebReply(ctx, conversation.ID, "too late", now.Add(5*time.Second)); !errors.Is(err, ErrConversationArchived) {
		t.Fatalf("reply to archived conversation error=%v, want archived", err)
	}
}

func TestSubmissionRateLimitIsSlidingAndPerIP(t *testing.T) {
	ctx := context.Background()
	database := openTestStore(t)
	start := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)
	window := 10 * time.Minute
	rateLimitKey := []byte("test-rate-limit-key-with-enough-entropy")
	if retry, err := database.AllowSubmission(ctx, "203.0.113.1", rateLimitKey, start, 2, window); err != nil || retry != 0 {
		t.Fatalf("first attempt = %s, %v", retry, err)
	}
	if retry, err := database.AllowSubmission(ctx, "203.0.113.1", rateLimitKey, start.Add(time.Second), 2, window); err != nil || retry != 0 {
		t.Fatalf("second attempt = %s, %v", retry, err)
	}
	retry, err := database.AllowSubmission(ctx, "203.0.113.1", rateLimitKey, start.Add(2*time.Second), 2, window)
	if err != nil || retry <= 0 {
		t.Fatalf("third attempt = %s, %v; want a retry delay", retry, err)
	}
	if retry, err := database.AllowSubmission(ctx, "203.0.113.2", rateLimitKey, start.Add(2*time.Second), 2, window); err != nil || retry != 0 {
		t.Fatalf("other IP attempt = %s, %v", retry, err)
	}
	if retry, err := database.AllowSubmission(ctx, "203.0.113.1", rateLimitKey, start.Add(window+2*time.Second), 2, window); err != nil || retry != 0 {
		t.Fatalf("attempt after window = %s, %v", retry, err)
	}
}

func TestSubmissionRateLimitSerializesConcurrentRequests(t *testing.T) {
	ctx := context.Background()
	database := openTestStore(t)
	start := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)
	const attempts = 20
	const limit = 3
	rateLimitKey := []byte("test-rate-limit-key-with-enough-entropy")
	var allowed int
	var failures int
	var mu sync.Mutex
	var wait sync.WaitGroup
	for range attempts {
		wait.Add(1)
		go func() {
			defer wait.Done()
			retry, err := database.AllowSubmission(ctx, "203.0.113.9", rateLimitKey, start, limit, time.Minute)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failures++
			} else if retry == 0 {
				allowed++
			}
		}()
	}
	wait.Wait()
	if failures != 0 || allowed != limit {
		t.Fatalf("concurrent rate limiting allowed=%d errors=%d, want %d and 0", allowed, failures, limit)
	}
}

func TestBackupCreatesPrivateConsistentDatabase(t *testing.T) {
	ctx := context.Background()
	database := openTestStore(t)
	if err := database.CreateSubmission(ctx, Submission{
		ID:             "M20261220-456789",
		CredentialHash: "hash",
		ChannelID:      "default",
		Nickname:       "访客",
		Title:          "标题",
		Body:           "正文",
		CreatedAt:      time.Now().UTC(),
		Recipients:     []int64{1234},
	}); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(t.TempDir(), "backup.db")
	if err := database.Backup(ctx, destination); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(destination)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("backup permissions = %o, want 600", info.Mode().Perm())
	}
	backup, err := sql.Open("sqlite", "file:"+destination+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	var count int
	if err := backup.QueryRowContext(ctx, "SELECT COUNT(*) FROM conversations").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("backup conversation count = %d, want 1", count)
	}
	if err := database.Backup(ctx, destination); err == nil {
		t.Fatal("expected backup to refuse overwriting an existing file")
	}
}
