package finance

import (
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// ConfirmedSale is what the payment and POS flows report to finance.
type ConfirmedSale struct {
	BookingID uuid.UUID
	EventID   uuid.UUID
	Gross     decimal.Decimal
	Currency  string
	Collector Collector
}
