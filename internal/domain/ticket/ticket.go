package ticket

import (
	"context"
	"crypto/rand"
	"time"

	"github.com/google/uuid"
)

type Status string

const (
	StatusActive    Status = "ACTIVE"
	StatusUsed      Status = "USED"
	StatusCancelled Status = "CANCELLED"
)

// Ticket is one admission. BookingID, EventID, TicketTypeID and AttendeeID
// come from joins and are filled when reading.
type Ticket struct {
	ID            uuid.UUID
	BookingItemID uuid.UUID
	BookingID     uuid.UUID
	EventID       uuid.UUID
	TicketTypeID  uuid.UUID
	AttendeeID    *uuid.UUID
	Number        string
	QRTokenHash   string
	Status        Status
	IssuedAt      time.Time
	UsedAt        *time.Time
	CancelledAt   *time.Time
}

const numberAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// NewNumber returns a human-friendly ticket number such as TKT-7H2K9QXM4D2A.
// The unique index on ticket_number is the final collision guard.
func NewNumber() string {
	buf := make([]byte, 12)
	_, _ = rand.Read(buf)
	for i := range buf {
		buf[i] = numberAlphabet[int(buf[i])%len(numberAlphabet)]
	}
	return "TKT-" + string(buf)
}

// QRCodec creates the secret QR token for a ticket and the hash we store.
type QRCodec interface {
	Token(ticketID uuid.UUID) string
	Hash(token string) string
}

type Filter struct {
	AttendeeID  *uuid.UUID // attendee: own tickets
	OrganizerID *uuid.UUID // organizer: tickets of own events
	BookingID   *uuid.UUID
	Status      *Status
	Limit       int
	Offset      int
}

type TicketRepository interface {
	// CreateMany inserts tickets. Call it inside the payment transaction.
	CreateMany(ctx context.Context, ts []*Ticket) error
	List(ctx context.Context, f Filter) ([]*Ticket, int64, error)
}
