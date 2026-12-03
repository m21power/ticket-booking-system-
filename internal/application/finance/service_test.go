package finance

import (
	"context"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	evdomain "ticket-booking-system/internal/domain/event"
	fndomain "ticket-booking-system/internal/domain/finance"
	orgdomain "ticket-booking-system/internal/domain/organizer"
	"ticket-booking-system/internal/domain/user"
)

type store struct {
	fee      *decimal.Decimal
	sales    []fndomain.SaleRecord
	entries  []fndomain.LedgerEntry
	accounts []fndomain.PayoutAccount
	payouts  map[uuid.UUID]fndomain.Payout
	txs      []fndomain.PayoutTransaction
}

// WithinTransaction restores the old state on error, like a rollback.
func (f *store) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	snap := *f
	snap.sales, snap.entries = slices.Clone(f.sales), slices.Clone(f.entries)
	snap.accounts, snap.txs = slices.Clone(f.accounts), slices.Clone(f.txs)
	snap.payouts = maps.Clone(f.payouts)
	err := fn(ctx)
	if err != nil {
		*f = snap
	}
	return err
}

func (f *store) ActiveFeePercentage(context.Context, time.Time) (decimal.Decimal, error) {
	if f.fee == nil {
		return decimal.Zero, fndomain.ErrFeeNotSet
	}
	return *f.fee, nil
}

func (f *store) CreateSale(_ context.Context, s *fndomain.SaleRecord) error {
	for _, x := range f.sales {
		if x.BookingID == s.BookingID {
			return fndomain.ErrDuplicateSale
		}
	}
	f.sales = append(f.sales, *s)
	return nil
}

func (f *store) AppendEntry(_ context.Context, e *fndomain.LedgerEntry) error {
	f.entries = append(f.entries, *e)
	return nil
}

func (f *store) Balance(_ context.Context, org uuid.UUID, currency string) (fndomain.Balance, error) {
	b := fndomain.Balance{Currency: currency}
	for _, e := range f.entries {
		if e.OrganizerID != org {
			continue
		}
		if e.Type == fndomain.EntrySaleCredit || e.Type == fndomain.EntryAdjustmentCredit {
			b.Ledger = b.Ledger.Add(e.Amount)
		} else {
			b.Ledger = b.Ledger.Sub(e.Amount)
		}
	}
	for _, p := range f.payouts {
		if p.OrganizerID == org && p.Status == fndomain.PayoutPending {
			b.Reserved = b.Reserved.Add(p.Amount)
		}
	}
	return b, nil
}

func (f *store) CreateAccount(_ context.Context, a *fndomain.PayoutAccount) error {
	a.ID = uuid.New()
	f.accounts = append(f.accounts, *a)
	return nil
}

func (f *store) GetAccount(_ context.Context, org, id uuid.UUID) (*fndomain.PayoutAccount, error) {
	for _, a := range f.accounts {
		if a.ID == id && a.OrganizerID == org {
			return &a, nil
		}
	}
	return nil, fndomain.ErrAccountNotFound
}

func (f *store) ListAccounts(_ context.Context, org uuid.UUID, _, _ int) ([]*fndomain.PayoutAccount, int64, error) {
	var out []*fndomain.PayoutAccount
	for _, a := range f.accounts {
		if a.OrganizerID == org {
			out = append(out, &a)
		}
	}
	return out, int64(len(out)), nil
}

func (f *store) ClearDefaultAccount(_ context.Context, org uuid.UUID) error {
	for i := range f.accounts {
		if f.accounts[i].OrganizerID == org {
			f.accounts[i].IsDefault = false
		}
	}
	return nil
}

func (f *store) CreatePayout(_ context.Context, p *fndomain.Payout) error {
	p.ID = uuid.New()
	f.payouts[p.ID] = *p
	return nil
}

func (f *store) GetPayout(_ context.Context, id uuid.UUID) (*fndomain.Payout, error) {
	p, ok := f.payouts[id]
	if !ok {
		return nil, fndomain.ErrPayoutNotFound
	}
	return &p, nil
}

func (f *store) GetPayoutByKey(_ context.Context, org uuid.UUID, key string) (*fndomain.Payout, error) {
	for _, p := range f.payouts {
		if p.OrganizerID == org && p.IdempotencyKey != nil && *p.IdempotencyKey == key {
			return &p, nil
		}
	}
	return nil, fndomain.ErrPayoutNotFound
}

func (f *store) ListPayouts(context.Context, fndomain.PayoutFilter) ([]*fndomain.Payout, int64, error) {
	return nil, 0, nil
}

func (f *store) ResolvePayoutIfPending(_ context.Context, id uuid.UUID, r fndomain.Review) (bool, error) {
	p, ok := f.payouts[id]
	if !ok || p.Status != fndomain.PayoutPending {
		return false, nil
	}
	p.Status, p.AdminNotes = r.To, r.Notes
	f.payouts[id] = p
	return true, nil
}

func (f *store) CreatePayoutTransaction(_ context.Context, t *fndomain.PayoutTransaction) error {
	f.txs = append(f.txs, *t)
	return nil
}

type fakeEvents struct{ ev *evdomain.Event }

func (f fakeEvents) GetByID(context.Context, uuid.UUID) (*evdomain.Event, error) { return f.ev, nil }

type fakeOrgs struct{ org *orgdomain.Organizer }

func (f fakeOrgs) GetByOwnerID(_ context.Context, id uuid.UUID) (*orgdomain.Organizer, error) {
	if id != f.org.OwnerUserID {
		return nil, orgdomain.ErrNotFound
	}
	return f.org, nil
}

func (f fakeOrgs) GetByIDForUpdate(context.Context, uuid.UUID) (*orgdomain.Organizer, error) {
	return f.org, nil
}

type fakeCipher struct{}

func (fakeCipher) Encrypt(string) (string, error) { return "encrypted", nil }

type env struct {
	db           *store
	svc          *Service
	org          *orgdomain.Organizer
	event        *evdomain.Event
	owner, admin Actor
}

func newEnv() *env {
	org := &orgdomain.Organizer{ID: uuid.New(), OwnerUserID: uuid.New(), Status: orgdomain.StatusApproved}
	ev := &evdomain.Event{ID: uuid.New(), OrganizerID: org.ID}
	db := &store{payouts: map[uuid.UUID]fndomain.Payout{}}
	return &env{
		db: db, org: org, event: ev,
		svc:   NewService(db, db, db, fakeEvents{ev}, fakeOrgs{org}, fakeCipher{}, db),
		owner: Actor{org.OwnerUserID, user.RoleOrganizer},
		admin: Actor{uuid.New(), user.RoleAdmin},
	}
}

func (e *env) sale(t *testing.T, gross string, c fndomain.Collector) {
	t.Helper()
	require.NoError(t, e.svc.RecordSale(context.Background(), fndomain.ConfirmedSale{
		BookingID: uuid.New(), EventID: e.event.ID,
		Gross: decimal.RequireFromString(gross), Currency: "ETB", Collector: c,
	}))
}

func (e *env) account(t *testing.T) *fndomain.PayoutAccount {
	t.Helper()
	a, err := e.svc.CreateAccount(context.Background(), e.owner,
		AccountInput{AccountName: "Org", BankName: "CBE", AccountNumber: "1000 1234-5678"})
	require.NoError(t, err)
	return a
}

func (e *env) request(accountID uuid.UUID, amount, key string) (*fndomain.Payout, error) {
	return e.svc.RequestPayout(context.Background(), e.owner,
		PayoutInput{AccountID: accountID, Amount: amount, IdempotencyKey: key})
}

func (e *env) balance(t *testing.T) (ledger, available string) {
	t.Helper()
	b, err := e.svc.Balance(context.Background(), e.owner)
	require.NoError(t, err)
	return b.Ledger.StringFixed(2), b.Available().StringFixed(2)
}

func TestRecordSale_OnlineCreditsNet(t *testing.T) {
	e := newEnv()
	e.sale(t, "1000", fndomain.CollectedByPlatform)
	ledger, _ := e.balance(t)
	assert.Equal(t, "950.00", ledger)
	assert.Equal(t, "50.00", e.db.sales[0].Fee.StringFixed(2))
}

func TestRecordSale_CashDebitsFeeOnly(t *testing.T) {
	e := newEnv()
	e.sale(t, "1000", fndomain.CollectedByOrganizer)
	ledger, _ := e.balance(t)
	assert.Equal(t, "-50.00", ledger)
}

func TestRecordSale_UsesConfiguredFeeAndRounds(t *testing.T) {
	e := newEnv()
	fee := decimal.RequireFromString("2.50")
	e.db.fee = &fee
	e.sale(t, "99.99", fndomain.CollectedByPlatform)
	assert.Equal(t, "2.50", e.db.sales[0].Fee.StringFixed(2))
	assert.Equal(t, "97.49", e.db.sales[0].Net.StringFixed(2))
}

func TestRecordSale_FreeSaleHasNoLedgerEntry(t *testing.T) {
	e := newEnv()
	e.sale(t, "0", fndomain.CollectedByPlatform)
	assert.Len(t, e.db.sales, 1)
	assert.Empty(t, e.db.entries)
}

func TestCreateAccount_MasksAndDefaults(t *testing.T) {
	e := newEnv()
	a := e.account(t)
	assert.Equal(t, "5678", a.Last4)
	assert.Equal(t, "encrypted", a.AccountNumberEncrypted)
	assert.True(t, a.IsDefault)
}

func TestRequestPayout_ReservesAndPreventsOverWithdrawal(t *testing.T) {
	e := newEnv()
	e.sale(t, "1000", fndomain.CollectedByPlatform)
	a := e.account(t)
	_, err := e.request(a.ID, "600", "")
	require.NoError(t, err)
	_, available := e.balance(t)
	assert.Equal(t, "350.00", available)
	_, err = e.request(a.ID, "350.01", "")
	assert.ErrorIs(t, err, fndomain.ErrInsufficientFunds)
}

func TestRequestPayout_Idempotent(t *testing.T) {
	e := newEnv()
	e.sale(t, "1000", fndomain.CollectedByPlatform)
	a := e.account(t)
	first, err := e.request(a.ID, "950", "k1")
	require.NoError(t, err)
	again, err := e.request(a.ID, "950.00", "k1")
	require.NoError(t, err)
	assert.Equal(t, first.ID, again.ID)
	assert.Len(t, e.db.payouts, 1)
	_, err = e.request(a.ID, "10", "k1")
	assert.ErrorIs(t, err, fndomain.ErrKeyReused)
}

func TestRequestPayout_Rejections(t *testing.T) {
	e := newEnv()
	e.sale(t, "1000", fndomain.CollectedByPlatform)
	a := e.account(t)
	for _, bad := range []string{"", "0", "-5", "1.001", "1e9", "abc"} {
		_, err := e.request(a.ID, bad, "")
		assert.ErrorIs(t, err, ErrValidation, bad)
	}
	_, err := e.request(uuid.New(), "10", "")
	assert.ErrorIs(t, err, fndomain.ErrAccountNotFound)
	e.org.Status = orgdomain.StatusSuspended
	_, err = e.request(a.ID, "10", "")
	assert.ErrorIs(t, err, ErrOrganizerNotApproved)
}

func TestApprove_DebitsExactlyOnce(t *testing.T) {
	e := newEnv()
	e.sale(t, "1000", fndomain.CollectedByPlatform)
	p, err := e.request(e.account(t).ID, "500", "")
	require.NoError(t, err)

	got, err := e.svc.Approve(context.Background(), e.admin, p.ID, "")
	require.NoError(t, err)
	assert.Equal(t, fndomain.PayoutApproved, got.Status)
	_, err = e.svc.Approve(context.Background(), e.admin, p.ID, "")
	assert.ErrorIs(t, err, fndomain.ErrNotPending)

	ledger, available := e.balance(t)
	assert.Equal(t, "450.00", ledger)
	assert.Equal(t, "450.00", available)
	assert.Len(t, e.db.txs, 1)
}

func TestApprove_FailsAndStaysPendingWhenBalanceDropped(t *testing.T) {
	e := newEnv()
	e.sale(t, "1000", fndomain.CollectedByPlatform)
	p, err := e.request(e.account(t).ID, "950", "")
	require.NoError(t, err)
	e.sale(t, "1000", fndomain.CollectedByOrganizer)

	_, err = e.svc.Approve(context.Background(), e.admin, p.ID, "")
	assert.ErrorIs(t, err, fndomain.ErrInsufficientFunds)
	assert.Equal(t, fndomain.PayoutPending, e.db.payouts[p.ID].Status)
	assert.Empty(t, e.db.txs)
}

func TestReject_ReleasesReservation(t *testing.T) {
	e := newEnv()
	e.sale(t, "1000", fndomain.CollectedByPlatform)
	p, err := e.request(e.account(t).ID, "500", "")
	require.NoError(t, err)

	_, err = e.svc.Reject(context.Background(), e.admin, p.ID, "  ")
	assert.ErrorIs(t, err, ErrValidation)
	_, err = e.svc.Reject(context.Background(), e.admin, p.ID, "wrong account")
	require.NoError(t, err)
	_, available := e.balance(t)
	assert.Equal(t, "950.00", available)
}

func TestAdminActions_RequireAdmin(t *testing.T) {
	e := newEnv()
	_, err := e.svc.Approve(context.Background(), e.owner, uuid.New(), "")
	assert.ErrorIs(t, err, ErrNotAuthorized)
	_, err = e.svc.ListAllPayouts(context.Background(), e.owner, PayoutQuery{})
	assert.ErrorIs(t, err, ErrNotAuthorized)
}
