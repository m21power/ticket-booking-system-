package finance_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	financeapp "ticket-booking-system/internal/application/finance"
	evdomain "ticket-booking-system/internal/domain/event"
	fndomain "ticket-booking-system/internal/domain/finance"
	orgdomain "ticket-booking-system/internal/domain/organizer"
	"ticket-booking-system/internal/domain/user"
)

// ---------- in-memory fakes ----------

type ptRepo struct {
	entries  []*fndomain.LedgerEntry
	keys     map[string]bool
	accounts map[uuid.UUID]*fndomain.PayoutAccount
	payouts  map[uuid.UUID]*fndomain.Payout
	txs      []*fndomain.PayoutTransaction
}

func newPTRepo() *ptRepo {
	return &ptRepo{
		keys:     map[string]bool{},
		accounts: map[uuid.UUID]*fndomain.PayoutAccount{},
		payouts:  map[uuid.UUID]*fndomain.Payout{},
	}
}

func (r *ptRepo) ActiveFeePercentage(context.Context, time.Time) (decimal.Decimal, error) {
	return decimal.Zero, fndomain.ErrFeeNotSet
}
func (r *ptRepo) CreateSale(context.Context, *fndomain.SaleRecord) error { return nil }
func (r *ptRepo) AppendEntry(_ context.Context, e *fndomain.LedgerEntry) error {
	if r.keys[e.IdempotencyKey] {
		return fndomain.ErrDuplicateEntry
	}
	r.keys[e.IdempotencyKey] = true
	e.ID = uuid.New()
	r.entries = append(r.entries, e)
	return nil
}
func (r *ptRepo) Balance(_ context.Context, orgID uuid.UUID, cur string) (fndomain.Balance, error) {
	b := fndomain.Balance{Ledger: decimal.Zero, Reserved: decimal.Zero, Currency: cur}
	for _, e := range r.entries {
		if e.OrganizerID != orgID {
			continue
		}
		switch e.Type {
		case fndomain.EntrySaleCredit, fndomain.EntryAdjustmentCredit:
			b.Ledger = b.Ledger.Add(e.Amount)
		default:
			b.Ledger = b.Ledger.Sub(e.Amount)
		}
	}
	for _, p := range r.payouts {
		if p.OrganizerID == orgID && p.Status == fndomain.PayoutPending {
			b.Reserved = b.Reserved.Add(p.Amount)
		}
	}
	return b, nil
}

func (r *ptRepo) CreateAccount(_ context.Context, a *fndomain.PayoutAccount) error {
	a.ID = uuid.New()
	r.accounts[a.ID] = a
	return nil
}
func (r *ptRepo) GetAccount(_ context.Context, orgID, id uuid.UUID) (*fndomain.PayoutAccount, error) {
	a, ok := r.accounts[id]
	if !ok || a.OrganizerID != orgID {
		return nil, fndomain.ErrAccountNotFound
	}
	return a, nil
}
func (r *ptRepo) ListAccounts(_ context.Context, orgID uuid.UUID, limit, _ int) ([]*fndomain.PayoutAccount, int64, error) {
	var out []*fndomain.PayoutAccount
	for _, a := range r.accounts {
		if a.OrganizerID == orgID {
			out = append(out, a)
		}
	}
	total := int64(len(out))
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, total, nil
}
func (r *ptRepo) ClearDefaultAccount(_ context.Context, orgID uuid.UUID) error {
	for _, a := range r.accounts {
		if a.OrganizerID == orgID {
			a.IsDefault = false
		}
	}
	return nil
}

func (r *ptRepo) CreatePayout(_ context.Context, p *fndomain.Payout) error {
	p.ID = uuid.New()
	cp := *p
	r.payouts[p.ID] = &cp
	return nil
}
func (r *ptRepo) GetPayout(_ context.Context, id uuid.UUID) (*fndomain.Payout, error) {
	p, ok := r.payouts[id]
	if !ok {
		return nil, fndomain.ErrPayoutNotFound
	}
	cp := *p
	return &cp, nil
}
func (r *ptRepo) GetPayoutByKey(_ context.Context, orgID uuid.UUID, key string) (*fndomain.Payout, error) {
	for _, p := range r.payouts {
		if p.OrganizerID == orgID && p.IdempotencyKey != nil && *p.IdempotencyKey == key {
			cp := *p
			return &cp, nil
		}
	}
	return nil, fndomain.ErrPayoutNotFound
}
func (r *ptRepo) ListPayouts(_ context.Context, f fndomain.PayoutFilter) ([]*fndomain.Payout, int64, error) {
	var out []*fndomain.Payout
	for _, p := range r.payouts {
		if f.OrganizerID != nil && p.OrganizerID != *f.OrganizerID {
			continue
		}
		if f.Status != nil && p.Status != *f.Status {
			continue
		}
		cp := *p
		out = append(out, &cp)
	}
	return out, int64(len(out)), nil
}
func (r *ptRepo) ResolvePayoutIfPending(_ context.Context, id uuid.UUID, rv fndomain.Review) (bool, error) {
	p, ok := r.payouts[id]
	if !ok || p.Status != fndomain.PayoutPending {
		return false, nil
	}
	p.Status, p.ReviewedBy, p.ReviewedAt, p.AdminNotes = rv.To, &rv.ReviewerID, &rv.At, rv.Notes
	return true, nil
}
func (r *ptRepo) CreatePayoutTransaction(_ context.Context, t *fndomain.PayoutTransaction) error {
	r.txs = append(r.txs, t)
	return nil
}

type ptTx struct{}

func (ptTx) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

type ptEvents struct{ orgID uuid.UUID }

func (e ptEvents) GetByID(context.Context, uuid.UUID) (*evdomain.Event, error) {
	return &evdomain.Event{OrganizerID: e.orgID}, nil
}

type ptOrgs struct {
	org   *orgdomain.Organizer
	owner uuid.UUID
}

func (o *ptOrgs) GetByOwnerID(_ context.Context, id uuid.UUID) (*orgdomain.Organizer, error) {
	if id != o.owner {
		return nil, orgdomain.ErrNotFound
	}
	return o.org, nil
}
func (o *ptOrgs) GetByIDForUpdate(context.Context, uuid.UUID) (*orgdomain.Organizer, error) {
	return o.org, nil
}

type ptCipher struct{}

func (ptCipher) Encrypt(p string) (string, error) { return "enc:" + p, nil }

// ---------- setup ----------

type ptEnv struct {
	svc         *financeapp.Service
	repo        *ptRepo
	org, admin  financeapp.Actor
	orgID, acct uuid.UUID
}

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

// Organizer starts with an online sale of 1000 -> 5% fee -> 950 in the ledger.
func ptSetup(t *testing.T) ptEnv {
	t.Helper()
	orgID, ownerID := uuid.New(), uuid.New()
	repo := newPTRepo()
	svc := financeapp.NewService(repo, repo, repo, ptEvents{orgID},
		&ptOrgs{org: &orgdomain.Organizer{ID: orgID, Status: orgdomain.StatusApproved}, owner: ownerID},
		ptCipher{}, ptTx{})
	env := ptEnv{
		svc: svc, repo: repo, orgID: orgID,
		org:   financeapp.Actor{UserID: ownerID, Role: user.RoleOrganizer},
		admin: financeapp.Actor{UserID: uuid.New(), Role: user.RoleAdmin},
	}
	ctx := context.Background()
	acct, err := svc.CreateAccount(ctx, env.org, financeapp.AccountInput{
		AccountName: "Test Org", BankName: "CBE", AccountNumber: "1000123456789",
	})
	require.NoError(t, err)
	require.True(t, acct.IsDefault, "first account becomes default")
	require.Equal(t, "6789", acct.Last4)
	env.acct = acct.ID

	require.NoError(t, svc.RecordSale(ctx, fndomain.ConfirmedSale{
		BookingID: uuid.New(), EventID: uuid.New(), Gross: dec("1000"),
		Currency: fndomain.Currency, Collector: fndomain.CollectedByPlatform,
	}))
	return env
}

// ---------- tests ----------

func TestPayoutLedger_SaleFeeSplit(t *testing.T) {
	env := ptSetup(t)
	ctx := context.Background()

	b, err := env.svc.Balance(ctx, env.org)
	require.NoError(t, err)
	require.True(t, b.Ledger.Equal(dec("950")), "online sale credits the net amount")

	// cash sale at the door: organizer holds the money and owes the platform the fee
	require.NoError(t, env.svc.RecordSale(ctx, fndomain.ConfirmedSale{
		BookingID: uuid.New(), EventID: uuid.New(), Gross: dec("200"),
		Currency: fndomain.Currency, Collector: fndomain.CollectedByOrganizer,
	}))
	b, _ = env.svc.Balance(ctx, env.org)
	require.True(t, b.Ledger.Equal(dec("940")), "cash sale debits the 10.00 fee")
}

func TestPayoutRequest_ReservesFunds(t *testing.T) {
	env := ptSetup(t)
	ctx := context.Background()

	p, err := env.svc.RequestPayout(ctx, env.org, financeapp.PayoutInput{AccountID: env.acct, Amount: "500"})
	require.NoError(t, err)
	require.Equal(t, fndomain.PayoutPending, p.Status)

	b, _ := env.svc.Balance(ctx, env.org)
	require.True(t, b.Ledger.Equal(dec("950")), "ledger unchanged until approval")
	require.True(t, b.Available().Equal(dec("450")), "pending request reserves funds")

	_, err = env.svc.RequestPayout(ctx, env.org, financeapp.PayoutInput{AccountID: env.acct, Amount: "500"})
	require.ErrorIs(t, err, fndomain.ErrInsufficientFunds)
}

func TestPayoutRequest_Validation(t *testing.T) {
	env := ptSetup(t)
	ctx := context.Background()

	for _, amt := range []string{"", "0", "-5", "abc", "10.999"} {
		_, err := env.svc.RequestPayout(ctx, env.org, financeapp.PayoutInput{AccountID: env.acct, Amount: amt})
		require.ErrorIs(t, err, financeapp.ErrValidation, "amount %q", amt)
	}
	_, err := env.svc.RequestPayout(ctx, env.admin, financeapp.PayoutInput{AccountID: env.acct, Amount: "10"})
	require.ErrorIs(t, err, financeapp.ErrNotAuthorized)

	_, err = env.svc.RequestPayout(ctx, env.org, financeapp.PayoutInput{AccountID: uuid.New(), Amount: "10"})
	require.ErrorIs(t, err, fndomain.ErrAccountNotFound)
}

func TestPayoutRequest_Idempotency(t *testing.T) {
	env := ptSetup(t)
	ctx := context.Background()
	in := financeapp.PayoutInput{AccountID: env.acct, Amount: "100.00", IdempotencyKey: "k1"}

	p1, err := env.svc.RequestPayout(ctx, env.org, in)
	require.NoError(t, err)
	p2, err := env.svc.RequestPayout(ctx, env.org, in)
	require.NoError(t, err)
	require.Equal(t, p1.ID, p2.ID, "same key returns the same payout")

	b, _ := env.svc.Balance(ctx, env.org)
	require.True(t, b.Available().Equal(dec("850")), "reserved only once")

	in.Amount = "200"
	_, err = env.svc.RequestPayout(ctx, env.org, in)
	require.ErrorIs(t, err, fndomain.ErrKeyReused)
}

func TestPayoutApprove_DebitsExactlyOnce(t *testing.T) {
	env := ptSetup(t)
	ctx := context.Background()
	p, err := env.svc.RequestPayout(ctx, env.org, financeapp.PayoutInput{AccountID: env.acct, Amount: "500"})
	require.NoError(t, err)

	_, err = env.svc.Approve(ctx, env.org, p.ID, "")
	require.ErrorIs(t, err, financeapp.ErrNotAuthorized, "organizers cannot approve")

	got, err := env.svc.Approve(ctx, env.admin, p.ID, "ok")
	require.NoError(t, err)
	require.Equal(t, fndomain.PayoutApproved, got.Status)

	b, _ := env.svc.Balance(ctx, env.org)
	require.True(t, b.Ledger.Equal(dec("450")), "ledger debited by 500")
	require.True(t, b.Reserved.IsZero(), "reservation released")

	_, err = env.svc.Approve(ctx, env.admin, p.ID, "")
	require.ErrorIs(t, err, fndomain.ErrNotPending)
	b, _ = env.svc.Balance(ctx, env.org)
	require.True(t, b.Ledger.Equal(dec("450")), "second approve must not debit again")
	require.Len(t, env.repo.txs, 1, "one payout transaction only")
}

func TestPayoutReject_ReleasesFunds(t *testing.T) {
	env := ptSetup(t)
	ctx := context.Background()
	p, err := env.svc.RequestPayout(ctx, env.org, financeapp.PayoutInput{AccountID: env.acct, Amount: "500"})
	require.NoError(t, err)

	_, err = env.svc.Reject(ctx, env.admin, p.ID, "   ")
	require.ErrorIs(t, err, financeapp.ErrValidation, "reason is required")

	got, err := env.svc.Reject(ctx, env.admin, p.ID, "bank details unclear")
	require.NoError(t, err)
	require.Equal(t, fndomain.PayoutRejected, got.Status)

	b, _ := env.svc.Balance(ctx, env.org)
	require.True(t, b.Available().Equal(dec("950")), "rejected request frees the reservation")
	require.True(t, b.Ledger.Equal(dec("950")), "ledger untouched by rejection")

	_, err = env.svc.Approve(ctx, env.admin, p.ID, "")
	require.ErrorIs(t, err, fndomain.ErrNotPending, "cannot approve after rejection")
}

func TestPayoutAccount_Validation(t *testing.T) {
	env := ptSetup(t)
	_, err := env.svc.CreateAccount(context.Background(), env.org, financeapp.AccountInput{
		AccountName: "X", BankName: "CBE", AccountNumber: "12",
	})
	require.ErrorIs(t, err, financeapp.ErrValidation)
}
