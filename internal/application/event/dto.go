package event

import (
	"time"

	"github.com/shopspring/decimal"

	evdomain "ticket-booking-system/internal/domain/event"
	"ticket-booking-system/internal/domain/user"

	"github.com/google/uuid"
)

// Actor is who is making the request.
type Actor struct {
	UserID uuid.UUID
	Role   user.Role
}

type EventInput struct {
	Title       string
	Description string
	Category    string
	Venue       string
	Address     string
	ImageURL    string
	StartsAt    time.Time
	EndsAt      time.Time
}

// PatchInput: nil means "leave unchanged". An empty string clears an optional field.
type PatchInput struct {
	Title       *string
	Description *string
	Category    *string
	Venue       *string
	Address     *string
	ImageURL    *string
	StartsAt    *time.Time
	EndsAt      *time.Time
}

type TicketTypeInput struct {
	Name           string
	Description    string
	Price          *decimal.Decimal // required
	TotalQuantity  int
	MaxPerPurchase int // 0 means the default (10)
	SaleStartsAt   *time.Time
	SaleEndsAt     *time.Time
}

type ListInput struct {
	Page     int
	PageSize int
}

type ListResult struct {
	Items    []*evdomain.Event
	Total    int64
	Page     int
	PageSize int
}
