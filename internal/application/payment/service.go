package payment

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	bkdomain "ticket-booking-system/internal/domain/booking"
	fndomain "ticket-booking-system/internal/domain/finance"
	pmdomain "ticket-booking-system/internal/domain/payment"
	tkdomain "ticket-booking-system/internal/domain/ticket"
	"ticket-booking-system/internal/domain/user"
)

var ErrValidation = errors.New("validation failed")

const (
	maxKeyLen    = 100
	maxReasonLen = 500
)

type TxManager interface {
	WithinTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}

type Actor struct {
	UserID uuid.UUID
	Role   user.Role
}

type Service struct {
	sales     SaleRecorder
	payments  pmdomain.Repository
	bookings  bkdomain.Repository
	inventory bkdomain.InventoryRepository
	tickets   tkdomain.TicketRepository
	qr        tkdomain.QRCodec
	tx        TxManager
	now       func() time.Time
}

func NewService(
	payments pmdomain.Repository,
	bookings bkdomain.Repository,
	inventory bkdomain.InventoryRepository,
	tickets tkdomain.TicketRepository,
	qr tkdomain.QRCodec,
	tx TxManager,
	sales SaleRecorder,
) *Service {
	return &Service{
		payments: payments, bookings: bookings, inventory: inventory,
		tickets: tickets, qr: qr, tx: tx, now: time.Now, sales: sales,
	}
}

// ---------- initiate ----------

// Initiate starts a simulated payment for a PENDING booking owned by the attendee.
// It is safe to call repeatedly: the same key, or an already pending payment,
// returns the existing payment.
func (s *Service) Initiate(ctx context.Context, attendeeID, bookingID uuid.UUID, rawKey string) (*pmdomain.Payment, error) {
	key, err := normalizeKey(rawKey)
	if err != nil {
		return nil, err
	}
	b, err := s.bookings.GetByID(ctx, bookingID)
	if err != nil {
		return nil, err
	}
	if b.AttendeeID == nil || *b.AttendeeID != attendeeID {
		return nil, bkdomain.ErrNotFound // hide existence
	}

	if p, err := s.byKey(ctx, b.ID, key); err != nil || p != nil {
		return p, err
	}

	now := s.now()
	if b.Status != bkdomain.StatusPending || b.IsExpired(now) {
		return nil, pmdomain.ErrBookingNotPayable
	}
	if p, err := s.payments.GetPendingByBooking(ctx, b.ID); err == nil {
		return p, nil
	} else if !errors.Is(err, pmdomain.ErrNotFound) {
		return nil, err
	}

	p := &pmdomain.Payment{
		BookingID: b.ID, Reference: pmdomain.NewReference(),
		Method: pmdomain.MethodSimulatedOnline, Status: pmdomain.StatusPending,
		Amount: b.Total, Currency: b.Currency, IdempotencyKey: key,
	}
	if err := s.payments.Create(ctx, p); err != nil {
		if errors.Is(err, pmdomain.ErrDuplicateRequest) {
			// A concurrent request won. Its payment is the answer.
			if w, e := s.byKey(ctx, b.ID, key); e == nil && w != nil {
				return w, nil
			}
			if w, e := s.payments.GetPendingByBooking(ctx, b.ID); e == nil {
				return w, nil
			}
		}
		return nil, err
	}
	return p, nil
}

func (s *Service) byKey(ctx context.Context, bookingID uuid.UUID, key *string) (*pmdomain.Payment, error) {
	if key == nil {
		return nil, nil
	}
	p, err := s.payments.GetByIdempotencyKey(ctx, bookingID, *key)
	if errors.Is(err, pmdomain.ErrNotFound) {
		return nil, nil
	}
	return p, err
}

// ---------- simulate ----------

// Simulate plays the payment gateway callback. result is SUCCESS or FAILED.
// Duplicate callbacks with the same result are harmless: they change nothing
// and issue no tickets.
func (s *Service) Simulate(ctx context.Context, actor Actor, paymentID uuid.UUID, result, reason string) (*pmdomain.Payment, error) {
	target, err := parseResult(result)
	if err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if len(reason) > maxReasonLen {
		return nil, fmt.Errorf("%w: reason is too long (max %d)", ErrValidation, maxReasonLen)
	}
	if reason == "" {
		reason = "simulated payment failure"
	}

	p, err := s.payments.GetByID(ctx, paymentID)
	if err != nil {
		return nil, err
	}
	b, err := s.bookings.GetByID(ctx, p.BookingID)
	if err != nil {
		return nil, err
	}
	if !canSimulate(actor, b) {
		return nil, pmdomain.ErrNotFound // hide existence
	}

	err = s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		if target == pmdomain.StatusSuccess {
			return s.succeed(ctx, p.ID, b.ID)
		}
		return s.fail(ctx, p.ID, reason)
	})
	if err != nil {
		return nil, err
	}
	return s.payments.GetByID(ctx, paymentID)
}

// succeed runs inside the transaction. Locks are always taken in the same
// order (payment, booking, ticket types) and cancel/expire take
// (booking, ticket types), so they cannot deadlock.
func (s *Service) succeed(ctx context.Context, paymentID, bookingID uuid.UUID) error {
	now := s.now()
	won, err := s.payments.CompleteIfPending(ctx, paymentID, pmdomain.Completion{
		To: pmdomain.StatusSuccess, At: now, TransactionReference: "SIM-" + uuid.NewString(),
	})
	if err != nil {
		return err
	}
	if !won {
		return s.duplicate(ctx, paymentID, pmdomain.StatusSuccess)
	}

	b, err := s.bookings.GetByID(ctx, bookingID)
	if err != nil {
		return err
	}
	if b.IsExpired(now) {
		return pmdomain.ErrBookingNotPayable // rolls back the payment update
	}
	confirmed, err := s.bookings.UpdateStatusIfPending(ctx, b.ID, bkdomain.StatusConfirmed, now)
	if err != nil {
		return err
	}
	if !confirmed {
		return pmdomain.ErrBookingNotPayable // cancelled or expired first
	}
	if err := s.inventory.Commit(ctx, b.ReserveItems()); err != nil {
		return err
	}
	if err := s.sales.RecordSale(ctx, fndomain.ConfirmedSale{
		BookingID: b.ID, EventID: b.EventID, Gross: b.Total, Currency: b.Currency,
		Collector: fndomain.CollectedByPlatform,
	}); err != nil {
		return err
	}
	return s.issueTickets(ctx, b, now)
}

func (s *Service) fail(ctx context.Context, paymentID uuid.UUID, reason string) error {
	won, err := s.payments.CompleteIfPending(ctx, paymentID, pmdomain.Completion{
		To: pmdomain.StatusFailed, At: s.now(), FailureReason: reason,
	})
	if err != nil {
		return err
	}
	if !won {
		return s.duplicate(ctx, paymentID, pmdomain.StatusFailed)
	}
	return nil // booking stays PENDING so the attendee can pay again
}

// duplicate handles a callback that arrived after the payment was completed.
func (s *Service) duplicate(ctx context.Context, id uuid.UUID, want pmdomain.Status) error {
	cur, err := s.payments.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if cur.Status == want {
		return nil
	}
	return pmdomain.ErrAlreadyFinal
}

func (s *Service) issueTickets(ctx context.Context, b *bkdomain.Booking, now time.Time) error {
	var ts []*tkdomain.Ticket
	for _, it := range b.Items {
		for i := 0; i < it.Quantity; i++ {
			id := uuid.New()
			ts = append(ts, &tkdomain.Ticket{
				ID: id, BookingItemID: it.ID, Number: tkdomain.NewNumber(),
				QRTokenHash: s.qr.Hash(s.qr.Token(id)), Status: tkdomain.StatusActive, IssuedAt: now,
			})
		}
	}
	return s.tickets.CreateMany(ctx, ts)
}

// ---------- helpers ----------

func canSimulate(a Actor, b *bkdomain.Booking) bool {
	switch a.Role {
	case user.RoleAdmin:
		return true
	case user.RoleAttendee:
		return b.AttendeeID != nil && *b.AttendeeID == a.UserID
	}
	return false
}

func parseResult(raw string) (pmdomain.Status, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "SUCCESS":
		return pmdomain.StatusSuccess, nil
	case "FAILED":
		return pmdomain.StatusFailed, nil
	}
	return "", fmt.Errorf("%w: result must be SUCCESS or FAILED", ErrValidation)
}

func normalizeKey(raw string) (*string, error) {
	k := strings.TrimSpace(raw)
	if k == "" {
		return nil, nil
	}
	if len(k) > maxKeyLen {
		return nil, fmt.Errorf("%w: Idempotency-Key is too long (max %d)", ErrValidation, maxKeyLen)
	}
	return &k, nil
}
