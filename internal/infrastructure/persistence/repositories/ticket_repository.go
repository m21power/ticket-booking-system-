package repositories

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	tkdomain "ticket-booking-system/internal/domain/ticket"
	"ticket-booking-system/internal/infrastructure/persistence/models"
	"ticket-booking-system/internal/infrastructure/persistence/postgres"
)

var _ tkdomain.TicketRepository = (*TicketRepository)(nil)

type TicketRepository struct {
	db *gorm.DB
}

func NewTicketRepository(db *gorm.DB) *TicketRepository {
	return &TicketRepository{db: db}
}

func (r *TicketRepository) CreateMany(ctx context.Context, ts []*tkdomain.Ticket) error {
	if len(ts) == 0 {
		return nil
	}
	ms := make([]models.Ticket, len(ts))
	for i, t := range ts {
		if t.ID == uuid.Nil {
			t.ID = uuid.New()
		}
		ms[i] = models.Ticket{
			ID: t.ID, BookingItemID: t.BookingItemID, TicketNumber: t.Number,
			QRTokenHash: t.QRTokenHash, Status: models.TicketStatus(t.Status), IssuedAt: t.IssuedAt,
		}
	}
	return postgres.DBFromContext(ctx, r.db).Omit(clause.Associations).CreateInBatches(&ms, 500).Error
}

type ticketRow struct {
	ID            uuid.UUID  `gorm:"column:id"`
	BookingItemID uuid.UUID  `gorm:"column:booking_item_id"`
	BookingID     uuid.UUID  `gorm:"column:booking_id"`
	EventID       uuid.UUID  `gorm:"column:event_id"`
	TicketTypeID  uuid.UUID  `gorm:"column:ticket_type_id"`
	AttendeeID    *uuid.UUID `gorm:"column:attendee_user_id"`
	TicketNumber  string     `gorm:"column:ticket_number"`
	QRTokenHash   string     `gorm:"column:qr_token_hash"`
	Status        string     `gorm:"column:status"`
	IssuedAt      time.Time  `gorm:"column:issued_at"`
	UsedAt        *time.Time `gorm:"column:used_at"`
	CancelledAt   *time.Time `gorm:"column:cancelled_at"`
}

func (r *TicketRepository) List(ctx context.Context, f tkdomain.Filter) ([]*tkdomain.Ticket, int64, error) {
	base := func() *gorm.DB {
		q := postgres.DBFromContext(ctx, r.db).Table("tickets AS t").
			Joins("JOIN booking_items bi ON bi.id = t.booking_item_id").
			Joins("JOIN bookings b ON b.id = bi.booking_id").
			Joins("JOIN events e ON e.id = b.event_id")
		if f.AttendeeID != nil {
			q = q.Where("b.attendee_user_id = ?", *f.AttendeeID)
		}
		if f.OrganizerID != nil {
			q = q.Where("e.organizer_id = ?", *f.OrganizerID)
		}
		if f.BookingID != nil {
			q = q.Where("b.id = ?", *f.BookingID)
		}
		if f.Status != nil {
			q = q.Where("t.status = ?", string(*f.Status))
		}
		return q
	}

	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var rows []ticketRow
	err := base().
		Select(`t.id, t.booking_item_id, bi.booking_id, b.event_id, bi.ticket_type_id,
		        b.attendee_user_id, t.ticket_number, t.qr_token_hash, t.status,
		        t.issued_at, t.used_at, t.cancelled_at`).
		Order("t.issued_at DESC, t.id").
		Limit(f.Limit).Offset(f.Offset).
		Scan(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	out := make([]*tkdomain.Ticket, 0, len(rows))
	for _, x := range rows {
		out = append(out, &tkdomain.Ticket{
			ID: x.ID, BookingItemID: x.BookingItemID, BookingID: x.BookingID, EventID: x.EventID,
			TicketTypeID: x.TicketTypeID, AttendeeID: x.AttendeeID, Number: x.TicketNumber,
			QRTokenHash: x.QRTokenHash, Status: tkdomain.Status(x.Status), IssuedAt: x.IssuedAt,
			UsedAt: x.UsedAt, CancelledAt: x.CancelledAt,
		})
	}
	return out, total, nil
}
