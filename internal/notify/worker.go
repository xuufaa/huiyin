package notify

import (
	"context"
	"log/slog"
	"math"
	"time"

	"github.com/xuufaa/huiyin/internal/store"
)

type outboxStore interface {
	DueNotifications(ctx context.Context, now time.Time, limit int) ([]store.OutboxItem, error)
	MarkNotificationDelivered(ctx context.Context, id, telegramMessageID int64, now time.Time) error
	MarkNotificationFailed(ctx context.Context, id int64, next time.Time, errorCode string) error
}

func RunOutbox(ctx context.Context, database outboxStore, sender Sender, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		dispatchBatch(ctx, database, sender, logger)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func dispatchBatch(ctx context.Context, database outboxStore, sender Sender, logger *slog.Logger) {
	items, err := database.DueNotifications(ctx, time.Now(), 20)
	if err != nil {
		if ctx.Err() == nil {
			logger.Error("notification outbox query failed")
		}
		return
	}
	for _, item := range items {
		if ctx.Err() != nil {
			return
		}
		sendCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		telegramMessageID, err := sender.Send(sendCtx, item.RecipientID, FormatNotification(OutboxItem{
			ConversationID: item.ConversationID,
			ChannelID:      item.ChannelID,
			Nickname:       item.Nickname,
			Title:          item.Title,
			ReplyRequested: item.ReplyRequested,
			Body:           item.Body,
		}))
		cancel()
		if err != nil {
			logger.Error("Telegram notification delivery failed", "outbox_id", item.ID, "attempt", item.Attempts+1)
			delay := retryDelay(item.Attempts)
			if markErr := database.MarkNotificationFailed(ctx, item.ID, time.Now().Add(delay), "telegram_send_failed"); markErr != nil {
				logger.Error("notification retry scheduling failed")
			}
			continue
		}
		if err := database.MarkNotificationDelivered(ctx, item.ID, telegramMessageID, time.Now()); err != nil {
			logger.Error("notification delivery state update failed")
		}
	}
}

func retryDelay(attempts int) time.Duration {
	exponent := math.Min(float64(attempts), 7)
	delay := 30 * time.Second * time.Duration(1<<uint(exponent))
	if delay > time.Hour {
		return time.Hour
	}
	return delay
}
