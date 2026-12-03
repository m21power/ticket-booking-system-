package repositories

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	bkdomain "ticket-booking-system/internal/domain/booking"
	"ticket-booking-system/internal/infrastructure/persistence/models"
	"ticket-booking-system/internal/infrastructure/persistence/postgres"
)

var _ bkdomain.Repository = (*BookingRepository)(nil)

type BookingRepository struct {
	db *gorm.DB
}

func NewBookingRepository(db *gorm.DB) *BookingRepository {
	return &BookingRepository{db: db}
}

func (r *BookingRepository) Create(ctx context.Context, b *bkdomain.Booking) error {
	if b.ID == uuid.Nil {
		b.ID = uuid.New()
	}
	db := postgres.DBFromContext(ctx, r.db)

	m := bookingToModel(b)
	if err := db.Omit(clause.Associations).Create(m).Error; err != nil {
		return mapBookingCreateError(err)
	}

	if len(b.Items) > 0 {
		items := make([]models.BookingItem, len(b.Items))
		for i := range b.Items {
			if b.Items[i].ID == uuid.Nil {
				b.Items[i].ID = uuid.New()
			}
			b.Items[i].BookingID = b.ID
			items[i] = bookingItemToModel(&b.Items[i])
		}
		if err := db.Omit(clause.Associations).Create(&items).Error; err != nil {
			return err
		}
	}
	b.CreatedAt, b.UpdatedAt = m.CreatedAt, m.UpdatedAt
	return nil
}

func (r *BookingRepository) GetByID(ctx context.Context, id uuid.UUID) (*bkdomain.Booking, error) {
	var m models.Booking
	err := postgres.DBFromContext(ctx, r.db).Preload("Items").First(&m, "id = ?", id).Error
	if err != nil {
		if isNotFound(err) {
			return nil, bkdomain.ErrNotFound
		}
		return nil, err
	}
	return bookingToDomain(&m), nil
}

func (r *BookingRepository) GetByIdempotencyKey(ctx context.Context, attendeeID uuid.UUID, key string) (*bkdomain.Booking, error) {
	var m models.Booking
	err := postgres.DBFromContext(ctx, r.db).Preload("Items").
		First(&m, "attendee_user_id = ? AND idempotency_key = ?", attendeeID, key).Error
	if err != nil {
		if isNotFound(err) {
			return nil, bkdomain.ErrNotFound
		}
		return nil, err
	}
	return bookingToDomain(&m), nil
}

func (r *BookingRepository) List(ctx context.Context, f bkdomain.ListFilter) ([]*bkdomain.Booking, int64, error) {
	query := func() *gorm.DB {
		q := postgres.DBFromContext(ctx, r.db).Model(&models.Booking{})
		if f.OrganizerID != nil {
			q = q.Joins("JOIN events ON events.id = bookings.event_id").
				Where("events.organizer_id = ?", *f.OrganizerID)
		}
		if f.AttendeeID != nil {
			q = q.Where("bookings.attendee_user_id = ?", *f.AttendeeID)
		}
		if f.EventID != nil {
			q = q.Where("bookings.event_id = ?", *f.EventID)
		}
		if f.Status != nil {
			q = q.Where("bookings.status = ?", string(*f.Status))
		}
		if f.SoldByStaffID != nil {
			q = q.Where("bookings.sold_by_staff_id = ?", *f.SoldByStaffID)
		}
		if f.Channel != nil {
			q = q.Where("bookings.sales_channel = ?", string(*f.Channel))
		}
		return q
	}

	var total int64
	if err := query().Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var ms []models.Booking
	err := query().Preload("Items").
		Order("bookings.created_at DESC, bookings.id").
		Limit(f.Limit).Offset(f.Offset).Find(&ms).Error
	if err != nil {
		return nil, 0, err
	}
	out := make([]*bkdomain.Booking, 0, len(ms))
	for i := range ms {
		out = append(out, bookingToDomain(&ms[i]))
	}
	return out, total, nil
}

func (r *BookingRepository) UpdateStatusIfPending(ctx context.Context, id uuid.UUID, to bkdomain.Status, at time.Time) (bool, error) {
	updates := map[string]any{"status": string(to), "updated_at": at}
	if to == bkdomain.StatusConfirmed {
		updates["confirmed_at"] = at
	}
	res := postgres.DBFromContext(ctx, r.db).
		Model(&models.Booking{}).
		Where("id = ? AND status = ?", id, string(bkdomain.StatusPending)).
		Updates(updates)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func (r *BookingRepository) ListExpiredPending(ctx context.Context, now time.Time, limit int) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	err := postgres.DBFromContext(ctx, r.db).
		Model(&models.Booking{}).
		Where("status = ? AND reservation_expires_at IS NOT NULL AND reservation_expires_at <= ?",
			string(bkdomain.StatusPending), now).
		Order("reservation_expires_at ASC").
		Limit(limit).
		Pluck("id", &ids).Error
	return ids, err
}

// mapBookingCreateError turns the idempotency unique violation into a domain error.
func mapBookingCreateError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" &&
		(pgErr.ConstraintName == "uq_bookings_attendee_idempotency" ||
			pgErr.ConstraintName == "uq_bookings_staff_idempotency") {
		return bkdomain.ErrDuplicateRequest
	}
	return err
}

func bookingToModel(b *bkdomain.Booking) *models.Booking {
	return &models.Booking{
		ID: b.ID, BookingReference: b.Reference, AttendeeUserID: b.AttendeeID, EventID: b.EventID,
		SalesChannel: models.SalesChannel(b.Channel), SoldByStaffID: b.SoldByStaffID,
		CustomerName: b.CustomerName, CustomerPhone: b.CustomerPhone, CustomerEmail: b.CustomerEmail,
		Status: models.BookingStatus(b.Status), Subtotal: b.Subtotal, TotalAmount: b.Total,
		Currency: b.Currency, ReservationExpiresAt: b.ReservationExpiresAt,
		IdempotencyKey: b.IdempotencyKey, ConfirmedAt: b.ConfirmedAt,
	}
}

func bookingItemToModel(it *bkdomain.Item) models.BookingItem {
	return models.BookingItem{
		ID: it.ID, BookingID: it.BookingID, TicketTypeID: it.TicketTypeID,
		Quantity: it.Quantity, UnitPrice: it.UnitPrice, Subtotal: it.Subtotal,
	}
}

func bookingToDomain(m *models.Booking) *bkdomain.Booking {
	b := &bkdomain.Booking{
		ID: m.ID, Reference: m.BookingReference, AttendeeID: m.AttendeeUserID, EventID: m.EventID,
		Channel: bkdomain.Channel(m.SalesChannel), SoldByStaffID: m.SoldByStaffID,
		CustomerName: m.CustomerName, CustomerPhone: m.CustomerPhone, CustomerEmail: m.CustomerEmail,
		Status: bkdomain.Status(m.Status), Subtotal: m.Subtotal, Total: m.TotalAmount,
		Currency: m.Currency, ReservationExpiresAt: m.ReservationExpiresAt,
		IdempotencyKey: m.IdempotencyKey, ConfirmedAt: m.ConfirmedAt,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
	for _, it := range m.Items {
		b.Items = append(b.Items, bkdomain.Item{
			ID: it.ID, BookingID: it.BookingID, TicketTypeID: it.TicketTypeID,
			Quantity: it.Quantity, UnitPrice: it.UnitPrice, Subtotal: it.Subtotal,
		})
	}
	return b
}

// GetByStaffIdempotencyKey finds a POS sale by (staff member, key).
// It lets a retried sale return the original instead of selling twice.
func (r *BookingRepository) GetByStaffIdempotencyKey(ctx context.Context, staffID uuid.UUID, key string) (*bkdomain.Booking, error) {
	var m models.Booking
	err := postgres.DBFromContext(ctx, r.db).Preload("Items").
		First(&m, "sold_by_staff_id = ? AND idempotency_key = ?", staffID, key).Error
	if err != nil {
		if isNotFound(err) {
			return nil, bkdomain.ErrNotFound
		}
		return nil, err
	}
	return bookingToDomain(&m), nil
}
