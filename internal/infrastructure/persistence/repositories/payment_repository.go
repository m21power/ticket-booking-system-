package repositories

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	pmdomain "ticket-booking-system/internal/domain/payment"
	"ticket-booking-system/internal/infrastructure/persistence/models"
	"ticket-booking-system/internal/infrastructure/persistence/postgres"
)

var _ pmdomain.Repository = (*PaymentRepository)(nil)

type PaymentRepository struct {
	db *gorm.DB
}

func NewPaymentRepository(db *gorm.DB) *PaymentRepository {
	return &PaymentRepository{db: db}
}

func (r *PaymentRepository) Create(ctx context.Context, p *pmdomain.Payment) error {
	if p.ID == uuid.Nil {
		p.ID = uuid.New()
	}
	m := paymentToModel(p)
	if err := postgres.DBFromContext(ctx, r.db).Omit(clause.Associations).Create(m).Error; err != nil {
		return mapPaymentCreateError(err)
	}
	p.CreatedAt, p.UpdatedAt = m.CreatedAt, m.UpdatedAt
	return nil
}

func (r *PaymentRepository) GetByID(ctx context.Context, id uuid.UUID) (*pmdomain.Payment, error) {
	return r.first(ctx, "id = ?", id)
}

func (r *PaymentRepository) GetPendingByBooking(ctx context.Context, bookingID uuid.UUID) (*pmdomain.Payment, error) {
	return r.first(ctx, "booking_id = ? AND status = ?", bookingID, string(pmdomain.StatusPending))
}

func (r *PaymentRepository) GetByIdempotencyKey(ctx context.Context, bookingID uuid.UUID, key string) (*pmdomain.Payment, error) {
	return r.first(ctx, "booking_id = ? AND idempotency_key = ?", bookingID, key)
}

func (r *PaymentRepository) first(ctx context.Context, query string, args ...any) (*pmdomain.Payment, error) {
	var m models.Payment
	if err := postgres.DBFromContext(ctx, r.db).Where(query, args...).First(&m).Error; err != nil {
		if isNotFound(err) {
			return nil, pmdomain.ErrNotFound
		}
		return nil, err
	}
	return paymentToDomain(&m), nil
}

func (r *PaymentRepository) CompleteIfPending(ctx context.Context, id uuid.UUID, c pmdomain.Completion) (bool, error) {
	updates := map[string]any{"status": string(c.To), "updated_at": c.At}
	switch c.To {
	case pmdomain.StatusSuccess:
		updates["paid_at"] = c.At
		updates["transaction_reference"] = c.TransactionReference
	case pmdomain.StatusFailed:
		updates["failure_reason"] = c.FailureReason
	}
	res := postgres.DBFromContext(ctx, r.db).
		Model(&models.Payment{}).
		Where("id = ? AND status = ?", id, string(pmdomain.StatusPending)).
		Updates(updates)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func mapPaymentCreateError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" &&
		(pgErr.ConstraintName == "uq_payments_one_pending_per_booking" ||
			pgErr.ConstraintName == "uq_payments_booking_idempotency") {
		return pmdomain.ErrDuplicateRequest
	}
	return err
}

func paymentToModel(p *pmdomain.Payment) *models.Payment {
	return &models.Payment{
		ID: p.ID, BookingID: p.BookingID, PaymentReference: p.Reference,
		Method: models.PaymentMethod(p.Method), Status: models.PaymentStatus(p.Status),
		Amount: p.Amount, Currency: p.Currency, IdempotencyKey: p.IdempotencyKey,
		TransactionReference: p.TransactionReference, FailureReason: p.FailureReason, PaidAt: p.PaidAt,
	}
}

func paymentToDomain(m *models.Payment) *pmdomain.Payment {
	return &pmdomain.Payment{
		ID: m.ID, BookingID: m.BookingID, Reference: m.PaymentReference,
		Method: pmdomain.Method(m.Method), Status: pmdomain.Status(m.Status),
		Amount: m.Amount, Currency: m.Currency, IdempotencyKey: m.IdempotencyKey,
		TransactionReference: m.TransactionReference, FailureReason: m.FailureReason, PaidAt: m.PaidAt,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

var _ = time.Now // keeps the import if you later add timestamps here
