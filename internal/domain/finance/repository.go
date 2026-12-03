package finance

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type LedgerRepository interface {
	// ActiveFeePercentage returns ErrFeeNotSet when no setting applies.
	ActiveFeePercentage(ctx context.Context, at time.Time) (decimal.Decimal, error)
	CreateSale(ctx context.Context, s *SaleRecord) error
	AppendEntry(ctx context.Context, e *LedgerEntry) error
	Balance(ctx context.Context, organizerID uuid.UUID, currency string) (Balance, error)
}

type AccountRepository interface {
	CreateAccount(ctx context.Context, a *PayoutAccount) error
	// GetAccount is scoped to the organizer, so other accounts look missing.
	GetAccount(ctx context.Context, organizerID, id uuid.UUID) (*PayoutAccount, error)
	ListAccounts(ctx context.Context, organizerID uuid.UUID, limit, offset int) ([]*PayoutAccount, int64, error)
	ClearDefaultAccount(ctx context.Context, organizerID uuid.UUID) error
}

type PayoutFilter struct {
	OrganizerID *uuid.UUID
	Status      *PayoutStatus
	Limit       int
	Offset      int
}

type PayoutRepository interface {
	CreatePayout(ctx context.Context, p *Payout) error
	GetPayout(ctx context.Context, id uuid.UUID) (*Payout, error)
	GetPayoutByKey(ctx context.Context, organizerID uuid.UUID, key string) (*Payout, error)
	ListPayouts(ctx context.Context, f PayoutFilter) ([]*Payout, int64, error)
	// ResolvePayoutIfPending reports false if someone else resolved it first.
	ResolvePayoutIfPending(ctx context.Context, id uuid.UUID, r Review) (bool, error)
	CreatePayoutTransaction(ctx context.Context, t *PayoutTransaction) error
}
