package pos

import (
	"github.com/google/uuid"

	bkdomain "ticket-booking-system/internal/domain/booking"
	pmdomain "ticket-booking-system/internal/domain/payment"
	tkdomain "ticket-booking-system/internal/domain/ticket"
	"ticket-booking-system/internal/domain/user"
)

type Actor struct {
	UserID uuid.UUID
	Role   user.Role
}

type ItemInput struct {
	TicketTypeID uuid.UUID
	Quantity     int
}

type SellInput struct {
	EventID        uuid.UUID
	Items          []ItemInput
	CustomerName   string // optional, defaults to "Walk-in customer"
	CustomerPhone  string // optional
	CustomerEmail  string // optional
	IdempotencyKey string // optional
}

// TicketView is an issued ticket plus its QR token, so the till can print it.
type TicketView struct {
	Ticket  *tkdomain.Ticket
	QRToken string
}

type Sale struct {
	Booking *bkdomain.Booking
	Payment *pmdomain.Payment
	Tickets []TicketView
}

type ListInput struct {
	Page     int
	PageSize int
	EventID  *uuid.UUID // optional
}

type ListResult struct {
	Items    []*bkdomain.Booking
	Total    int64
	Page     int
	PageSize int
}
