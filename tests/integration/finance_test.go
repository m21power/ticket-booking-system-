package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	financeapp "ticket-booking-system/internal/application/finance"
	fndomain "ticket-booking-system/internal/domain/finance"
	"ticket-booking-system/internal/infrastructure/persistence/postgres"
	"ticket-booking-system/internal/infrastructure/persistence/repositories"
	"ticket-booking-system/internal/infrastructure/security"
)

const finAccountNumber = "1000123456789"

type finEnv struct {
	f         *bookingFixture
	accountID string
}

// finSeed gives the organizer a payout account and a credited ledger:
// an online sale of 1000 ETB minus the platform fee.
func finSeed(t *testing.T) *finEnv {
	t.Helper()
	f := seedBookingFixture(t, 5)
	ctx := context.Background()

	w := doJSON(f.r, "POST", "/api/v1/finance/accounts", map[string]any{
		"account_name": "Booking Org", "bank_name": "CBE", "account_number": finAccountNumber,
	}, f.orgToken)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	acct := dataOf(t, w)
	require.Equal(t, "6789", acct["last4"])
	require.NotContains(t, w.Body.String(), finAccountNumber, "full account number must never be returned")

	att := bkRegister(t, f.r, "+251911600001", "ATTENDEE")
	w = bkPost(f.r, att, "", f.body(1))
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	bookingID := uuid.MustParse(dataOf(t, w)["id"].(string))

	cipher, err := security.NewAccountCipher("0123456789abcdef0123456789abcdef")
	require.NoError(t, err)
	fr := repositories.NewFinanceRepository(f.db)
	svc := financeapp.NewService(fr, fr, fr,
		repositories.NewEventRepository(f.db), repositories.NewOrganizerRepository(f.db),
		cipher, postgres.NewTxManager(f.db))
	require.NoError(t, svc.RecordSale(ctx, fndomain.ConfirmedSale{
		BookingID: bookingID, EventID: uuid.MustParse(f.eventID),
		Gross: decimal.NewFromInt(1000), Currency: fndomain.Currency,
		Collector: fndomain.CollectedByPlatform,
	}))
	return &finEnv{f: f, accountID: acct["id"].(string)}
}

func (e *finEnv) balance(t *testing.T) (ledger, available decimal.Decimal) {
	t.Helper()
	w := doJSON(e.f.r, "GET", "/api/v1/finance/balance", nil, e.f.orgToken)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	d := dataOf(t, w)
	return decimal.RequireFromString(d["ledger"].(string)), decimal.RequireFromString(d["available"].(string))
}

func (e *finEnv) payout(amount decimal.Decimal) *httptest.ResponseRecorder {
	return doJSON(e.f.r, "POST", "/api/v1/finance/payouts", map[string]any{
		"payout_account_id": e.accountID, "amount": amount.StringFixed(2),
	}, e.f.orgToken)
}

func TestFinanceHTTP_PayoutLifecycle(t *testing.T) {
	e := finSeed(t)
	f := e.f

	ledger, available := e.balance(t)
	require.True(t, ledger.IsPositive(), "online sale credits the organizer")
	require.True(t, ledger.Equal(available))
	require.True(t, ledger.LessThan(decimal.NewFromInt(1000)), "platform fee was deducted")

	// request everything: funds become reserved, ledger unchanged
	w := e.payout(ledger)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	p := dataOf(t, w)
	require.Equal(t, "PENDING", p["status"])
	payoutID := p["id"].(string)

	l2, a2 := e.balance(t)
	require.True(t, l2.Equal(ledger))
	require.True(t, a2.IsZero(), "pending payout reserves the funds")

	w = e.payout(decimal.RequireFromString("0.01"))
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	require.Equal(t, "insufficient_funds", errorCode(t, w))

	// validation and ownership of the account
	w = doJSON(f.r, "POST", "/api/v1/finance/payouts",
		map[string]any{"payout_account_id": e.accountID, "amount": "abc"}, f.orgToken)
	require.Equal(t, http.StatusUnprocessableEntity, w.Code)
	w = doJSON(f.r, "POST", "/api/v1/finance/payouts",
		map[string]any{"payout_account_id": uuid.NewString(), "amount": "1.00"}, f.orgToken)
	require.Equal(t, http.StatusNotFound, w.Code)

	// organizers cannot approve their own payout
	w = doJSON(f.r, "POST", "/api/v1/admin/payouts/"+payoutID+"/approve", nil, f.orgToken)
	require.Equal(t, http.StatusForbidden, w.Code)

	// admin sees it as pending, then approves
	w = doJSON(f.r, "GET", "/api/v1/admin/payouts?status=PENDING", nil, f.adminToken)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.EqualValues(t, 1, dataOf(t, w)["total"])

	w = doJSON(f.r, "POST", "/api/v1/admin/payouts/"+payoutID+"/approve", nil, f.adminToken)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, "APPROVED", dataOf(t, w)["status"])

	// the ledger is debited exactly once, even if approve is repeated
	w = doJSON(f.r, "POST", "/api/v1/admin/payouts/"+payoutID+"/approve", nil, f.adminToken)
	require.Equal(t, http.StatusConflict, w.Code)
	require.Equal(t, "invalid_state", errorCode(t, w))
	l3, a3 := e.balance(t)
	require.True(t, l3.IsZero(), "ledger debited once")
	require.True(t, a3.IsZero())

	// reject needs a reason (checked before any state change)
	w = doJSON(f.r, "POST", "/api/v1/admin/payouts/"+payoutID+"/reject", map[string]any{"reason": ""}, f.adminToken)
	require.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestFinanceHTTP_Authorization(t *testing.T) {
	e := finSeed(t)
	f := e.f

	require.Equal(t, http.StatusUnauthorized, doJSON(f.r, "GET", "/api/v1/finance/balance", nil, "").Code)

	att := bkRegister(t, f.r, "+251911600002", "ATTENDEE")
	require.Equal(t, http.StatusForbidden, doJSON(f.r, "GET", "/api/v1/finance/balance", nil, att).Code)
	require.Equal(t, http.StatusForbidden, doJSON(f.r, "GET", "/api/v1/admin/payouts", nil, att).Code)
	require.Equal(t, http.StatusForbidden, doJSON(f.r, "GET", "/api/v1/admin/payouts", nil, f.orgToken).Code)

	// a different organizer sees none of this organizer's money
	org2 := bkRegister(t, f.r, "+251911600003", "ORGANIZER")
	w := doJSON(f.r, "POST", "/api/v1/organizers/me", map[string]string{"name": "Other Org"}, org2)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	id2 := dataOf(t, w)["id"].(string)
	require.Equal(t, http.StatusOK, doJSON(f.r, "POST", "/api/v1/admin/organizers/"+id2+"/approve", nil, f.adminToken).Code)

	w = doJSON(f.r, "GET", "/api/v1/finance/balance", nil, org2)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "0.00", dataOf(t, w)["ledger"])

	w = doJSON(f.r, "POST", "/api/v1/finance/payouts", map[string]any{
		"payout_account_id": e.accountID, "amount": "1.00", // account belongs to organizer 1
	}, org2)
	require.Equal(t, http.StatusNotFound, w.Code, "another organizer's account must look missing")
}

func TestFinanceHTTP_ConcurrentPayoutsReserveOnce(t *testing.T) {
	e := finSeed(t)
	ledger, _ := e.balance(t)

	const n = 6
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		created int
		refused int
	)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := e.payout(ledger) // every request wants the whole balance
			mu.Lock()
			defer mu.Unlock()
			switch w.Code {
			case http.StatusCreated:
				created++
			case http.StatusConflict:
				refused++
			}
		}()
	}
	wg.Wait()

	require.Equal(t, 1, created, "only one request may reserve the same money")
	require.Equal(t, n-1, refused)
	_, available := e.balance(t)
	require.True(t, available.IsZero())
}
