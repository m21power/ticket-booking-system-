package repositories

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	bkdomain "ticket-booking-system/internal/domain/booking"
	ckdomain "ticket-booking-system/internal/domain/checkin"
	tkdomain "ticket-booking-system/internal/domain/ticket"
	"ticket-booking-system/internal/infrastructure/persistence/models"
	"ticket-booking-system/internal/infrastructure/persistence/postgres"
)

var _ ckdomain.Repository = (*CheckinRepository)(nil)

type CheckinRepository struct {
	db *gorm.DB
}

func NewCheckinRepository(db *gorm.DB) *CheckinRepository {
	return &CheckinRepository{db: db}
}

type scanRow struct {
	ID             uuid.UUID  `gorm:"column:id"`
	TicketNumber   string     `gorm:"column:ticket_number"`
	Status         string     `gorm:"column:status"`
	UsedAt         *time.Time `gorm:"column:used_at"`
	EventID        uuid.UUID  `gorm:"column:event_id"`
	TicketTypeName string     `gorm:"column:ticket_type_name"`
	CustomerName   string     `gorm:"column:customer_name"`
	BookingStatus  string     `gorm:"column:booking_status"`
}

func (r *CheckinRepository) FindTicketByHash(ctx context.Context, hash string) (*ckdomain.TicketInfo, error) {
	var rows []scanRow
	err := postgres.DBFromContext(ctx, r.db).Table("tickets AS t").
		Joins("JOIN booking_items bi ON bi.id = t.booking_item_id").
		Joins("JOIN bookings b ON b.id = bi.booking_id").
		Joins("JOIN ticket_types tt ON tt.id = bi.ticket_type_id").
		Select(`t.id, t.ticket_number, t.status, t.used_at, b.event_id,
			tt.name AS ticket_type_name, b.customer_name, b.status AS booking_status`).
		Where("t.qr_token_hash = ?", hash).
		Limit(1).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ckdomain.ErrTicketNotFound
	}
	x := rows[0]
	return &ckdomain.TicketInfo{
		ID: x.ID, EventID: x.EventID, Number: x.TicketNumber, TicketTypeName: x.TicketTypeName,
		CustomerName: x.CustomerName, BookingStatus: bkdomain.Status(x.BookingStatus),
		Status: tkdomain.Status(x.Status), UsedAt: x.UsedAt,
	}, nil
}

func (r *CheckinRepository) Redeem(ctx context.Context, ticketID, scannerStaffID uuid.UUID, at time.Time) (bool, error) {
	db := postgres.DBFromContext(ctx, r.db)

	// The conditional UPDATE decides the winner. Only one caller gets a row.
	res := db.Model(&models.Ticket{}).
		Where("id = ? AND status = ?", ticketID, string(models.TicketActive)).
		Updates(map[string]any{"status": string(models.TicketUsed), "used_at": at, "updated_at": at})
	if res.Error != nil {
		return false, res.Error
	}
	if res.RowsAffected == 0 {
		return false, nil
	}

	// The unique index on ticket_redemptions.ticket_id is a second guard.
	m := models.TicketRedemption{ID: uuid.New(), TicketID: ticketID, ScannerStaffID: scannerStaffID, RedeemedAt: at}
	if err := db.Omit(clause.Associations).Create(&m).Error; err != nil {
		return false, err
	}
	return true, nil
}

func (r *CheckinRepository) RecordAttempt(ctx context.Context, a *ckdomain.Attempt) error {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	hash := a.TokenHash
	m := models.TicketCheckinAttempt{
		ID: a.ID, TicketID: a.TicketID, ScannerStaffID: a.ScannerStaffID,
		Status: models.CheckinStatus(a.Status), ScannedTokenHash: &hash, ScannedAt: a.ScannedAt,
	}
	if a.Reason != "" {
		reason := string(a.Reason)
		m.RejectionReason = &reason
	}
	return postgres.DBFromContext(ctx, r.db).Omit(clause.Associations).Create(&m).Error
}
