// Package audit appends immutable state-change rows.
package audit

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Entry is one audit_log row.
type Entry struct {
	ID          string
	ActorUserID string
	Action      string
	EntityType  string
	EntityID    string
	Before      any
	After       any
	CreatedAt   time.Time
}

// Writer persists audit rows.
type Writer struct {
	db *gorm.DB
}

// NewWriter builds an audit writer on the shared DB handle.
func NewWriter(db *gorm.DB) *Writer {
	return &Writer{db: db}
}

type row struct {
	ID          string          `gorm:"type:uuid;primaryKey"`
	ActorUserID *string         `gorm:"column:actor_user_id;type:uuid"`
	Action      string          `gorm:"not null"`
	EntityType  string          `gorm:"column:entity_type;not null"`
	EntityID    string          `gorm:"column:entity_id;not null"`
	BeforeJSON  json.RawMessage `gorm:"column:before_json;type:jsonb"`
	AfterJSON   json.RawMessage `gorm:"column:after_json;type:jsonb"`
	CreatedAt   time.Time       `gorm:"not null"`
}

func (row) TableName() string { return "audit_log" }

// Write inserts one audit row. db may be a transaction.
func (w *Writer) Write(ctx context.Context, db *gorm.DB, entry Entry) error {
	if db == nil {
		db = w.db
	}
	if entry.ID == "" {
		entry.ID = uuid.NewString()
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	var actor *string
	if entry.ActorUserID != "" {
		actor = &entry.ActorUserID
	}
	before, err := marshal(entry.Before)
	if err != nil {
		return err
	}
	after, err := marshal(entry.After)
	if err != nil {
		return err
	}
	return db.WithContext(ctx).Create(&row{
		ID: entry.ID, ActorUserID: actor, Action: entry.Action,
		EntityType: entry.EntityType, EntityID: entry.EntityID,
		BeforeJSON: before, AfterJSON: after, CreatedAt: entry.CreatedAt,
	}).Error
}

func marshal(v any) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return b, nil
}

// PublicEntry is the JSON shape returned to admin clients.
type PublicEntry struct {
	ID          string          `json:"id"`
	ActorUserID string          `json:"actor_user_id,omitempty"`
	Action      string          `json:"action"`
	EntityType  string          `json:"entity_type"`
	EntityID    string          `json:"entity_id"`
	BeforeJSON  json.RawMessage `json:"before_json,omitempty"`
	AfterJSON   json.RawMessage `json:"after_json,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
}

// ListByEntity returns recent audit rows for one entity, newest first.
func (w *Writer) ListByEntity(ctx context.Context, entityType, entityID string, limit int) ([]PublicEntry, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var rows []row
	err := w.db.WithContext(ctx).
		Where("entity_type = ? AND entity_id = ?", entityType, entityID).
		Order("created_at DESC").
		Limit(limit).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]PublicEntry, 0, len(rows))
	for _, r := range rows {
		actor := ""
		if r.ActorUserID != nil {
			actor = *r.ActorUserID
		}
		out = append(out, PublicEntry{
			ID: r.ID, ActorUserID: actor, Action: r.Action,
			EntityType: r.EntityType, EntityID: r.EntityID,
			BeforeJSON: r.BeforeJSON, AfterJSON: r.AfterJSON, CreatedAt: r.CreatedAt,
		})
	}
	return out, nil
}
