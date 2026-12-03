package repositories

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	evdomain "ticket-booking-system/internal/domain/event"
	"ticket-booking-system/internal/infrastructure/persistence/models"
	"ticket-booking-system/internal/infrastructure/persistence/postgres"
)

var _ evdomain.Repository = (*EventRepository)(nil)

type EventRepository struct {
	db *gorm.DB
}

func NewEventRepository(db *gorm.DB) *EventRepository {
	return &EventRepository{db: db}
}

func (r *EventRepository) Create(ctx context.Context, e *evdomain.Event) error {
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	m := eventToModel(e)
	if err := postgres.DBFromContext(ctx, r.db).Omit(clause.Associations).Create(m).Error; err != nil {
		return err
	}
	e.CreatedAt, e.UpdatedAt = m.CreatedAt, m.UpdatedAt
	return nil
}

func (r *EventRepository) GetByID(ctx context.Context, id uuid.UUID) (*evdomain.Event, error) {
	return r.first(postgres.DBFromContext(ctx, r.db), id)
}

func (r *EventRepository) GetByIDForUpdate(ctx context.Context, id uuid.UUID) (*evdomain.Event, error) {
	return r.first(postgres.DBFromContext(ctx, r.db).Clauses(clause.Locking{Strength: "UPDATE"}), id)
}

func (r *EventRepository) first(db *gorm.DB, id uuid.UUID) (*evdomain.Event, error) {
	var m models.Event
	if err := db.First(&m, "id = ?", id).Error; err != nil {
		if isNotFound(err) {
			return nil, evdomain.ErrNotFound
		}
		return nil, err
	}
	return eventToDomain(&m), nil
}

func (r *EventRepository) Update(ctx context.Context, e *evdomain.Event) error {
	now := time.Now()
	res := postgres.DBFromContext(ctx, r.db).
		Model(&models.Event{}).
		Where("id = ?", e.ID).
		Updates(map[string]any{
			"title":        e.Title,
			"description":  e.Description,
			"category":     e.Category,
			"venue":        e.Venue,
			"address":      e.Address,
			"starts_at":    e.StartsAt,
			"ends_at":      e.EndsAt,
			"image_url":    e.ImageURL,
			"status":       string(e.Status),
			"published_at": e.PublishedAt,
			"cancelled_at": e.CancelledAt,
			"updated_at":   now,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return evdomain.ErrNotFound
	}
	e.UpdatedAt = now
	return nil
}

func (r *EventRepository) ListPublished(ctx context.Context, f evdomain.ListFilter) ([]*evdomain.Event, int64, error) {
	query := func() *gorm.DB {
		return postgres.DBFromContext(ctx, r.db).Model(&models.Event{}).
			Where("status = ?", string(evdomain.StatusPublished))
	}

	var total int64
	if err := query().Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var ms []models.Event
	if err := query().Order("starts_at ASC, id").Limit(f.Limit).Offset(f.Offset).Find(&ms).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*evdomain.Event, 0, len(ms))
	for i := range ms {
		out = append(out, eventToDomain(&ms[i]))
	}
	return out, total, nil
}

func eventToModel(e *evdomain.Event) *models.Event {
	return &models.Event{
		ID: e.ID, OrganizerID: e.OrganizerID, Title: e.Title, Description: e.Description,
		Category: e.Category, Venue: e.Venue, Address: e.Address, StartsAt: e.StartsAt,
		EndsAt: e.EndsAt, ImageURL: e.ImageURL, Status: models.EventStatus(e.Status),
		PublishedAt: e.PublishedAt, CancelledAt: e.CancelledAt,
	}
}

func eventToDomain(m *models.Event) *evdomain.Event {
	return &evdomain.Event{
		ID: m.ID, OrganizerID: m.OrganizerID, Title: m.Title, Description: m.Description,
		Category: m.Category, Venue: m.Venue, Address: m.Address, StartsAt: m.StartsAt,
		EndsAt: m.EndsAt, ImageURL: m.ImageURL, Status: evdomain.Status(m.Status),
		PublishedAt: m.PublishedAt, CancelledAt: m.CancelledAt,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}
