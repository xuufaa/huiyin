package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type ExportRecord struct {
	ConversationID   string
	ChannelID        string
	ChannelLabel     string
	Nickname         string
	Title            string
	Status           string
	CreatedAt        time.Time
	UpdatedAt        time.Time
	Email            string
	ReplyRequested   bool
	HasMessage       bool
	MessageSender    string
	MessageBody      string
	MessageCreatedAt time.Time
}

func (s *Store) ExportRecords(ctx context.Context, visit func(ExportRecord) error) error {
	if visit == nil {
		return fmt.Errorf("export record visitor is nil")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT c.id, c.channel_id, ch.label, c.nickname, c.title, c.status,
		c.created_at, c.updated_at, c.email, c.reply_requested,
		m.id, m.sender, m.body, m.created_at
		FROM conversations c
		LEFT JOIN channels ch ON ch.id = c.channel_id
		LEFT JOIN messages m ON m.conversation_id = c.id
		ORDER BY c.created_at, c.id, m.created_at, m.id`)
	if err != nil {
		return fmt.Errorf("query export records: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var record ExportRecord
		var channelLabel, email, sender, body, messageCreatedAt sql.NullString
		var replyRequested int
		var messageID sql.NullInt64
		var createdAt, updatedAt string
		if err := rows.Scan(
			&record.ConversationID, &record.ChannelID, &channelLabel, &record.Nickname,
			&record.Title, &record.Status, &createdAt, &updatedAt, &email, &replyRequested,
			&messageID, &sender, &body, &messageCreatedAt,
		); err != nil {
			return fmt.Errorf("read export record: %w", err)
		}
		record.ChannelLabel = channelLabel.String
		record.Email = email.String
		record.ReplyRequested = replyRequested != 0
		record.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt)
		if err != nil {
			return fmt.Errorf("parse export conversation creation time: %w", err)
		}
		record.UpdatedAt, err = time.Parse(time.RFC3339Nano, updatedAt)
		if err != nil {
			return fmt.Errorf("parse export conversation update time: %w", err)
		}
		if messageID.Valid {
			if !sender.Valid || !body.Valid || !messageCreatedAt.Valid {
				return fmt.Errorf("export message %d has incomplete fields", messageID.Int64)
			}
			record.HasMessage = true
			record.MessageSender = sender.String
			record.MessageBody = body.String
			record.MessageCreatedAt, err = time.Parse(time.RFC3339Nano, messageCreatedAt.String)
			if err != nil {
				return fmt.Errorf("parse export message creation time: %w", err)
			}
		}
		if err := visit(record); err != nil {
			return fmt.Errorf("consume export record: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate export records: %w", err)
	}
	return nil
}
