package booking

import (
	"crypto/rand"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type Booking struct {
	ID                   uuid.UUID
	Reference            string
	AttendeeID           *uuid.UUID // nil for POS sales
	EventID              uuid.UUID
	Channel              Channel
	SoldByStaffID        *uuid.UUID
	CustomerName         string
	CustomerPhone        *string
	CustomerEmail        *string
	Status               Status
	Subtotal             decimal.Decimal
	Total                decimal.Decimal
	Currency             string
	ReservationExpiresAt *time.Time
	IdempotencyKey       *string
	ConfirmedAt          *time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time

	Items []Item
}

type Item struct {
	ID           uuid.UUID
	BookingID    uuid.UUID
	TicketTypeID uuid.UUID
	Quantity     int
	UnitPrice    decimal.Decimal
	Subtotal     decimal.Decimal
}

// ReserveItems converts the booking lines into stock operations.
func (b *Booking) ReserveItems() []ReserveItem {
	out := make([]ReserveItem, 0, len(b.Items))
	for _, it := range b.Items {
		out = append(out, ReserveItem{TicketTypeID: it.TicketTypeID, Quantity: it.Quantity})
	}
	return out
}

func (b *Booking) IsExpired(now time.Time) bool {
	return b.Status == StatusPending && b.ReservationExpiresAt != nil && !now.Before(*b.ReservationExpiresAt)
}

// Unambiguous alphabet: no 0/O or 1/I.
const refAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // 32 chars, so byte%32 is uniform

// NewReference returns a human-friendly reference such as BK-7H2K9QXM4D.
// The unique index on booking_reference is the final collision guard.
func NewReference() string {
	buf := make([]byte, 10)
	_, _ = rand.Read(buf)
	for i := range buf {
		buf[i] = refAlphabet[int(buf[i])%len(refAlphabet)]
	}
	return "BK-" + string(buf)
}
