package booking

import (
	"github.com/google/uuid"

	bkdomain "ticket-booking-system/internal/domain/booking"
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

type CreateInput struct {
	EventID        uuid.UUID
	Items          []ItemInput
	IdempotencyKey string // optional
}

type ListInput struct {
	Page     int
	PageSize int
	Status   string     // optional
	EventID  *uuid.UUID // optional
}

type ListResult struct {
	Items    []*bkdomain.Booking
	Total    int64
	Page     int
	PageSize int
}
