package checkin

import (
	"time"

	"github.com/google/uuid"

	bkdomain "ticket-booking-system/internal/domain/booking"
	tkdomain "ticket-booking-system/internal/domain/ticket"
)

type Status string

const (
	StatusSuccess  Status = "SUCCESS"
	StatusRejected Status = "REJECTED"
)

// Reason says why a scan was rejected. These are API codes, so keep them stable.
type Reason string

const (
	ReasonInvalidToken   Reason = "INVALID_TOKEN"
	ReasonNotAssigned    Reason = "NOT_ASSIGNED"
	ReasonAlreadyUsed    Reason = "ALREADY_USED"
	ReasonTicketCanceled Reason = "TICKET_CANCELLED"
	ReasonEventCancelled Reason = "EVENT_CANCELLED"
	ReasonEventEnded     Reason = "EVENT_ENDED"
	ReasonNotConfirmed   Reason = "BOOKING_NOT_CONFIRMED"
)

func (r Reason) Message() string {
	switch r {
	case ReasonInvalidToken:
		return "this QR code is not a valid ticket"
	case ReasonNotAssigned:
		return "you are not assigned to this ticket's event"
	case ReasonAlreadyUsed:
		return "this ticket has already been used"
	case ReasonTicketCanceled:
		return "this ticket was cancelled"
	case ReasonEventCancelled:
		return "the event was cancelled"
	case ReasonEventEnded:
		return "the event has ended"
	case ReasonNotConfirmed:
		return "the booking for this ticket is not confirmed"
	}
	return "ticket rejected"
}

// Attempt is one scan, successful or not. Only the hash of the scanned
// token is kept, never the token itself.
type Attempt struct {
	ID             uuid.UUID
	TicketID       *uuid.UUID // nil when the token matched no ticket
	ScannerStaffID uuid.UUID
	Status         Status
	TokenHash      string
	Reason         Reason // empty on success
	ScannedAt      time.Time
}

// TicketInfo is what a scan needs to know about a ticket.
type TicketInfo struct {
	ID             uuid.UUID
	EventID        uuid.UUID
	Number         string
	TicketTypeName string
	CustomerName   string
	BookingStatus  bkdomain.Status
	Status         tkdomain.Status
	UsedAt         *time.Time
}
