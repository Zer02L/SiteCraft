package data

import (
	"context"
	"strings"
	"unicode/utf8"

	"sitecraft/internal/db"
	"sitecraft/internal/models"

	"github.com/google/uuid"
)

// MaxNotificationLogEntries caps notification_logs rows to a compact rolling buffer.
const MaxNotificationLogEntries = 100

func truncateRunes(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= maxLen {
		return s
	}
	runes := []rune(s)
	return string(runes[:maxLen])
}

func mapNotificationLog(row db.NotificationLog) models.NotificationLog {
	return models.NotificationLog{
		ID:           row.ID,
		LeadID:       row.LeadID,
		Channel:      row.Channel,
		Status:       row.Status,
		ErrorMessage: row.ErrorMessage,
		CreatedAt:    row.CreatedAt,
	}
}

// RecordNotificationLog inserts a notification delivery log and prunes entries beyond MaxNotificationLogEntries.
func (r *Repository) RecordNotificationLog(ctx context.Context, leadID, channel, status, errMsg string) (models.NotificationLog, error) {
	id, err := uuid.NewV7()
	if err != nil {
		id = uuid.New()
	}
	row, err := r.queries.CreateNotificationLog(ctx, db.CreateNotificationLogParams{
		ID:           id.String(),
		LeadID:       strings.TrimSpace(leadID),
		Channel:      strings.TrimSpace(channel),
		Status:       strings.TrimSpace(status),
		ErrorMessage: truncateRunes(errMsg, 500),
	})
	if err != nil {
		return models.NotificationLog{}, err
	}
	_ = r.queries.PruneNotificationLogs(ctx, MaxNotificationLogEntries)
	return mapNotificationLog(row), nil
}

// ListNotificationLogs returns the most recent delivery logs (default 20, capped at MaxNotificationLogEntries).
func (r *Repository) ListNotificationLogs(ctx context.Context, limit int) ([]models.NotificationLog, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > MaxNotificationLogEntries {
		limit = MaxNotificationLogEntries
	}
	rows, err := r.queries.ListNotificationLogs(ctx, int64(limit))
	if err != nil {
		return nil, err
	}
	out := make([]models.NotificationLog, len(rows))
	for i, row := range rows {
		out[i] = mapNotificationLog(row)
	}
	return out, nil
}

// GetNotificationLogByID returns a single notification delivery log by ID.
func (r *Repository) GetNotificationLogByID(ctx context.Context, id string) (models.NotificationLog, error) {
	row, err := r.queries.GetNotificationLogByID(ctx, id)
	if err != nil {
		return models.NotificationLog{}, err
	}
	return mapNotificationLog(row), nil
}
