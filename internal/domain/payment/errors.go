package payment

import "errors"

var (
	ErrNotFound          = errors.New("payment not found")
	ErrBookingNotPayable = errors.New("booking can no longer be paid")
	ErrAlreadyFinal      = errors.New("payment is already completed with a different result")
	// ErrDuplicateRequest means a concurrent request created the same
	// pending payment or used the same idempotency key first.
	ErrDuplicateRequest = errors.New("duplicate payment request")
)
