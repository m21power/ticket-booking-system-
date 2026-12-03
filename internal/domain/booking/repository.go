package booking

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type ListFilter struct {
	SoldByStaffID *uuid.UUID // POS: sales made by this staff member
	Channel       *Channel   // optional sales channel
	AttendeeID    *uuid.UUID // attendee: own bookings
	OrganizerID   *uuid.UUID // organizer: bookings of own events
	EventID       *uuid.UUID
	Status        *Status
	Limit         int
	Offset        int
}

type Repository interface {
	// Create stores the booking and its items. Call it inside a transaction.
	Create(ctx context.Context, b *Booking) error
	GetByID(ctx context.Context, id uuid.UUID) (*Booking, error)
	GetByIdempotencyKey(ctx context.Context, attendeeID uuid.UUID, key string) (*Booking, error)
	List(ctx context.Context, f ListFilter) ([]*Booking, int64, error)

	// UpdateStatusIfPending flips PENDING -> to in one conditional UPDATE and
	// reports whether it changed anything. This is what makes cancel, expire
	// and confirm safe to run twice: only the caller that gets true may
	// release or commit stock.
	UpdateStatusIfPending(ctx context.Context, id uuid.UUID, to Status, at time.Time) (bool, error)

	// ListExpiredPending returns ids of PENDING bookings past their reservation time.
	ListExpiredPending(ctx context.Context, now time.Time, limit int) ([]uuid.UUID, error)
}

// TicketTypeInfo is what booking needs to know about a ticket type.
type TicketTypeInfo struct {
	ID             uuid.UUID
	EventID        uuid.UUID
	Name           string
	Price          decimal.Decimal
	MaxPerPurchase int
	IsActive       bool
	SaleStartsAt   *time.Time
	SaleEndsAt     *time.Time
}

func (t TicketTypeInfo) OnSale(now time.Time) bool {
	if !t.IsActive {
		return false
	}
	if t.SaleStartsAt != nil && now.Before(*t.SaleStartsAt) {
		return false
	}
	if t.SaleEndsAt != nil && !now.Before(*t.SaleEndsAt) {
		return false
	}
	return true
}

type ReserveItem struct {
	TicketTypeID uuid.UUID
	Quantity     int
}

// InventoryRepository holds the stock operations. Every method must run
// inside a transaction so a partial change rolls back.
type InventoryRepository interface {
	GetTypes(ctx context.Context, ids []uuid.UUID) ([]TicketTypeInfo, error)
	// Reserve fails with ErrInsufficientStock if any line lacks stock.
	Reserve(ctx context.Context, items []ReserveItem) error
	// Release gives reserved stock back (cancel / expire / failed payment).
	Release(ctx context.Context, items []ReserveItem) error
	// Commit moves reserved -> sold (payment success, Phase 8).
	Commit(ctx context.Context, items []ReserveItem) error
}
