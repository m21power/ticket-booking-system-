package payment

import (
	"context"

	fndomain "ticket-booking-system/internal/domain/finance"
)

// SaleRecorder books the financial effect of a confirmed sale.
// It runs inside the caller's transaction.
type SaleRecorder interface {
	RecordSale(ctx context.Context, sale fndomain.ConfirmedSale) error
}
