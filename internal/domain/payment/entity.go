package payment

import (
	"crypto/rand"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type Payment struct {
	ID                   uuid.UUID
	BookingID            uuid.UUID
	Reference            string
	Method               Method
	Status               Status
	Amount               decimal.Decimal
	Currency             string
	IdempotencyKey       *string
	TransactionReference *string
	FailureReason        *string
	PaidAt               *time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

const refAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // 32 chars, so byte%32 is uniform

// NewReference returns a human-friendly reference such as PAY-7H2K9QXM4D2A.
// The unique index on payment_reference is the final collision guard.
func NewReference() string {
	buf := make([]byte, 12)
	_, _ = rand.Read(buf)
	for i := range buf {
		buf[i] = refAlphabet[int(buf[i])%len(refAlphabet)]
	}
	return "PAY-" + string(buf)
}
