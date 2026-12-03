package booking

import "errors"

var (
	ErrNotFound          = errors.New("booking not found")
	ErrForbidden         = errors.New("you cannot access this booking")
	ErrInsufficientStock = errors.New("not enough tickets available")
	ErrEventNotOnSale    = errors.New("event is not open for booking")
	ErrTicketNotOnSale   = errors.New("ticket type is not on sale")
	ErrTicketNotFound    = errors.New("ticket type not found for this event")
	ErrInvalidQuantity   = errors.New("quantity is invalid")
	ErrDuplicateItem     = errors.New("duplicate ticket type in request")
	ErrInvalidTransition = errors.New("invalid booking status transition")
	// ErrDuplicateRequest is returned by Create when the same
	// (attendee, idempotency key) was inserted by a concurrent request.
	ErrDuplicateRequest = errors.New("duplicate booking request")
)
