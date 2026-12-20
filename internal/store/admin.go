package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

func (s *Store) ListAdminConversations(ctx context.Context, query, status string, limit, offset int) ([]Conversation, int, error) {
	if len(query) > 400 || limit < 1 || limit > 100 || offset < 0 {
		return nil, 0, fmt.Errorf("invalid admin conversation list parameters")
	}
	if status != "" && !validConversationStatus(status) {
		return nil, 0, fmt.Errorf("invalid conversation status")
	}

	pattern := "%" + escapeLike(query) + "%"
	where := `WHERE (? = '' OR c.status = ?)
		AND (? = '' OR c.id LIKE ? ESCAPE '\' OR c.nickname LIKE ? ESCAPE '\'
			OR c.title LIKE ? ESCAPE '\'
			OR EXISTS (SELECT 1 FROM messages m WHERE m.conversation_id = c.id AND m.body LIKE ? ESCAPE '\'))`
	args := []any{status, status, query, pattern, pattern, pattern, pattern}

	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM conversations c "+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count admin conversations: %w", err)
	}

	rows, err := s.db.QueryContext(ctx, `SELECT c.id, c.channel_id, c.nickname, c.title, c.status,
		c.created_at, c.updated_at, c.email, c.reply_requested
		FROM conversations c `+where+`
		ORDER BY c.updated_at DESC, c.id DESC LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("query admin conversations: %w", err)
	}
	defer rows.Close()

	conversations := make([]Conversation, 0)
	for rows.Next() {
		var conversation Conversation
		var createdAt, updatedAt string
		var email sql.NullString
		var replyRequested int
		if err := rows.Scan(
			&conversation.ID, &conversation.ChannelID, &conversation.Nickname, &conversation.Title,
			&conversation.Status, &createdAt, &updatedAt, &email, &replyRequested,
		); err != nil {
			return nil, 0, fmt.Errorf("read admin conversation: %w", err)
		}
		conversation.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt)
		if err != nil {
			return nil, 0, fmt.Errorf("parse admin conversation creation time: %w", err)
		}
		conversation.UpdatedAt, err = time.Parse(time.RFC3339Nano, updatedAt)
		if err != nil {
			return nil, 0, fmt.Errorf("parse admin conversation update time: %w", err)
		}
		conversation.Email = email.String
		conversation.ReplyRequested = replyRequested != 0
		conversations = append(conversations, conversation)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate admin conversations: %w", err)
	}
	return conversations, total, nil
}

func (s *Store) AddAdminWebReply(ctx context.Context, conversationID, body string, now time.Time) error {
	body = strings.TrimSpace(body)
	if conversationID == "" || body == "" {
		return fmt.Errorf("conversation ID and reply body are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin web admin reply: %w", err)
	}
	defer tx.Rollback()

	var status string
	if err := tx.QueryRowContext(ctx, "SELECT status FROM conversations WHERE id = ?", conversationID).Scan(&status); err != nil {
		if err == sql.ErrNoRows {
			return ErrConversationNotFound
		}
		return fmt.Errorf("read web admin reply conversation: %w", err)
	}
	if status == "archived" {
		return ErrConversationArchived
	}
	createdAt := now.UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO messages(conversation_id, sender, body, created_at) VALUES(?, 'admin', ?, ?)",
		conversationID, body, createdAt,
	); err != nil {
		return fmt.Errorf("save web admin reply: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		"UPDATE conversations SET status = 'in_progress', updated_at = ? WHERE id = ?",
		createdAt, conversationID,
	); err != nil {
		return fmt.Errorf("update web admin reply status: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit web admin reply: %w", err)
	}
	return nil
}

func (s *Store) SetAdminConversationStatus(ctx context.Context, conversationID, status string, now time.Time) error {
	if !validConversationStatus(status) {
		return fmt.Errorf("invalid conversation status")
	}
	result, err := s.db.ExecContext(ctx,
		"UPDATE conversations SET status = ?, updated_at = ? WHERE id = ?",
		status, now.UTC().Format(time.RFC3339Nano), conversationID,
	)
	if err != nil {
		return fmt.Errorf("set admin conversation status: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read admin conversation status result: %w", err)
	}
	if affected == 0 {
		return ErrConversationNotFound
	}
	return nil
}

func escapeLike(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `%`, `\%`)
	return strings.ReplaceAll(value, `_`, `\_`)
}
