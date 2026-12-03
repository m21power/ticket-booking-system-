package payment

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	fndomain "ticket-booking-system/internal/domain/finance"
)

func TestSucceed_RecordsOnlineSale(t *testing.T) {
	e := newEnv(t)
	p, err := e.initiate("")
	require.NoError(t, err)
	require.NoError(t, e.svc.succeed(context.Background(), p.ID, e.booking.ID))

	calls := e.svc.sales.(*fakeSales).calls
	require.Len(t, calls, 1)
	assert.Equal(t, "700", calls[0].Gross.String())
	assert.Equal(t, fndomain.CollectedByPlatform, calls[0].Collector)
}

func TestSucceed_FailsWhenSaleCannotBeRecorded(t *testing.T) {
	e := newEnv(t)
	p, err := e.initiate("")
	require.NoError(t, err)
	boom := errors.New("boom")
	e.svc.sales.(*fakeSales).err = boom
	assert.ErrorIs(t, e.svc.succeed(context.Background(), p.ID, e.booking.ID), boom)
}
