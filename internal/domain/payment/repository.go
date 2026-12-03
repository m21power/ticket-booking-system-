package payment

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Completion describes how a PENDING payment ends.
type Completion struct {
	To                   Status // SUCCESS or FAILED
	At                   time.Time
	TransactionReference string // set on SUCCESS
	FailureReason        string // set on FAILED
}

type Repository interface {
	// Create fails with ErrDuplicateRequest on a second pending payment for
	// the booking, or a reused (booking, idempotency key).
	Create(ctx context.Context, p *Payment) error
	GetByID(ctx context.Context, id uuid.UUID) (*Payment, error)
	GetPendingByBooking(ctx context.Context, bookingID uuid.UUID) (*Payment, error)
	GetByIdempotencyKey(ctx context.Context, bookingID uuid.UUID, key string) (*Payment, error)

	// CompleteIfPending flips PENDING -> c.To in one conditional UPDATE and
	// reports whether it changed anything. Only the caller that gets true
	// may confirm the booking and issue tickets.
	CompleteIfPending(ctx context.Context, id uuid.UUID, c Completion) (bool, error)
}
