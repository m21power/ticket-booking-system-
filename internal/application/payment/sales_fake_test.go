package payment

import (
	"context"

	fndomain "ticket-booking-system/internal/domain/finance"
)

type fakeSales struct {
	calls []fndomain.ConfirmedSale
	err   error
}

func (f *fakeSales) RecordSale(_ context.Context, s fndomain.ConfirmedSale) error {
	f.calls = append(f.calls, s)
	return f.err
}
