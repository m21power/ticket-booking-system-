package payment

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bkdomain "ticket-booking-system/internal/domain/booking"
	pmdomain "ticket-booking-system/internal/domain/payment"
	tkdomain "ticket-booking-system/internal/domain/ticket"
	"ticket-booking-system/internal/domain/user"
)

// ---------- fakes ----------

type fakeTx struct{}

func (fakeTx) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

type fakePayments struct {
	byID map[uuid.UUID]*pmdomain.Payment
}

func (f *fakePayments) Create(_ context.Context, p *pmdomain.Payment) error {
	for _, x := range f.byID {
		if x.BookingID != p.BookingID {
			continue
		}
		if x.Status == pmdomain.StatusPending && p.Status == pmdomain.StatusPending {
			return pmdomain.ErrDuplicateRequest
		}
		if x.IdempotencyKey != nil && p.IdempotencyKey != nil && *x.IdempotencyKey == *p.IdempotencyKey {
			return pmdomain.ErrDuplicateRequest
		}
	}
	if p.ID == uuid.Nil {
		p.ID = uuid.New()
	}
	c := *p
	f.byID[p.ID] = &c
	return nil
}

func (f *fakePayments) GetByID(_ context.Context, id uuid.UUID) (*pmdomain.Payment, error) {
	p, ok := f.byID[id]
	if !ok {
		return nil, pmdomain.ErrNotFound
	}
	c := *p
	return &c, nil
}

func (f *fakePayments) GetPendingByBooking(_ context.Context, bookingID uuid.UUID) (*pmdomain.Payment, error) {
	for _, p := range f.byID {
		if p.BookingID == bookingID && p.Status == pmdomain.StatusPending {
			c := *p
			return &c, nil
		}
	}
	return nil, pmdomain.ErrNotFound
}

func (f *fakePayments) GetByIdempotencyKey(_ context.Context, bookingID uuid.UUID, key string) (*pmdomain.Payment, error) {
	for _, p := range f.byID {
		if p.BookingID == bookingID && p.IdempotencyKey != nil && *p.IdempotencyKey == key {
			c := *p
			return &c, nil
		}
	}
	return nil, pmdomain.ErrNotFound
}

func (f *fakePayments) CompleteIfPending(_ context.Context, id uuid.UUID, c pmdomain.Completion) (bool, error) {
	p, ok := f.byID[id]
	if !ok || p.Status != pmdomain.StatusPending {
		return false, nil
	}
	p.Status = c.To
	return true, nil
}

type fakeBookings struct {
	bkdomain.Repository
	byID map[uuid.UUID]*bkdomain.Booking
}

func (f *fakeBookings) GetByID(_ context.Context, id uuid.UUID) (*bkdomain.Booking, error) {
	b, ok := f.byID[id]
	if !ok {
		return nil, bkdomain.ErrNotFound
	}
	c := *b
	return &c, nil
}

func (f *fakeBookings) UpdateStatusIfPending(_ context.Context, id uuid.UUID, to bkdomain.Status, _ time.Time) (bool, error) {
	b, ok := f.byID[id]
	if !ok || b.Status != bkdomain.StatusPending {
		return false, nil
	}
	b.Status = to
	return true, nil
}

type fakeInventory struct {
	bkdomain.InventoryRepository
	reserved, sold map[uuid.UUID]int
}

func (f *fakeInventory) Commit(_ context.Context, items []bkdomain.ReserveItem) error {
	for _, it := range items {
		f.reserved[it.TicketTypeID] -= it.Quantity
		f.sold[it.TicketTypeID] += it.Quantity
	}
	return nil
}

type fakeTickets struct {
	tkdomain.TicketRepository
	all []*tkdomain.Ticket
}

func (f *fakeTickets) CreateMany(_ context.Context, ts []*tkdomain.Ticket) error {
	f.all = append(f.all, ts...)
	return nil
}

type fakeQR struct{}

func (fakeQR) Token(id uuid.UUID) string { return "tok-" + id.String() }
func (fakeQR) Hash(token string) string  { return "h-" + token }

// ---------- environment ----------

type env struct {
	svc      *Service
	pay      *fakePayments
	bk       *fakeBookings
	inv      *fakeInventory
	tk       *fakeTickets
	now      time.Time
	attendee uuid.UUID
	booking  *bkdomain.Booking
	typeA    uuid.UUID
	typeB    uuid.UUID
}

func newEnv(t *testing.T) *env {
	t.Helper()
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	attendee := uuid.New()
	typeA, typeB := uuid.New(), uuid.New()
	expires := now.Add(15 * time.Minute)

	b := &bkdomain.Booking{
		ID: uuid.New(), AttendeeID: &attendee, EventID: uuid.New(),
		Status: bkdomain.StatusPending, Total: decimal.NewFromInt(700), Currency: "ETB",
		ReservationExpiresAt: &expires,
		Items: []bkdomain.Item{
			{ID: uuid.New(), TicketTypeID: typeA, Quantity: 2},
			{ID: uuid.New(), TicketTypeID: typeB, Quantity: 1},
		},
	}
	e := &env{
		now: now, attendee: attendee, booking: b, typeA: typeA, typeB: typeB,
		pay: &fakePayments{byID: map[uuid.UUID]*pmdomain.Payment{}},
		bk:  &fakeBookings{byID: map[uuid.UUID]*bkdomain.Booking{b.ID: b}},
		inv: &fakeInventory{
			reserved: map[uuid.UUID]int{typeA: 2, typeB: 1},
			sold:     map[uuid.UUID]int{},
		},
		tk: &fakeTickets{},
	}
	e.svc = NewService(e.pay, e.bk, e.inv, e.tk, fakeQR{}, fakeTx{}, &fakeSales{})
	e.svc.now = func() time.Time { return e.now }
	return e
}

func (e *env) initiate(key string) (*pmdomain.Payment, error) {
	return e.svc.Initiate(context.Background(), e.attendee, e.booking.ID, key)
}

func (e *env) simulate(id uuid.UUID, result string) (*pmdomain.Payment, error) {
	return e.svc.Simulate(context.Background(), Actor{e.attendee, user.RoleAttendee}, id, result, "")
}

// ---------- initiate ----------

func TestInitiate_Success(t *testing.T) {
	e := newEnv(t)
	p, err := e.initiate("")
	require.NoError(t, err)

	assert.Equal(t, pmdomain.StatusPending, p.Status)
	assert.Equal(t, pmdomain.MethodSimulatedOnline, p.Method)
	assert.True(t, p.Amount.Equal(decimal.NewFromInt(700)))
	assert.Equal(t, "ETB", p.Currency)
	assert.Contains(t, p.Reference, "PAY-")
}

func TestInitiate_ReturnsExistingPendingPayment(t *testing.T) {
	e := newEnv(t)
	first, err := e.initiate("")
	require.NoError(t, err)
	second, err := e.initiate("")
	require.NoError(t, err)

	assert.Equal(t, first.ID, second.ID)
	assert.Len(t, e.pay.byID, 1)
}

func TestInitiate_IdempotencyKeyReplay(t *testing.T) {
	e := newEnv(t)
	first, err := e.initiate("k1")
	require.NoError(t, err)
	_, err = e.simulate(first.ID, "FAILED") // no longer pending
	require.NoError(t, err)

	again, err := e.initiate("k1")
	require.NoError(t, err)
	assert.Equal(t, first.ID, again.ID, "the key returns the original payment, even after it failed")
}

func TestInitiate_NotOwnerSeesNotFound(t *testing.T) {
	e := newEnv(t)
	_, err := e.svc.Initiate(context.Background(), uuid.New(), e.booking.ID, "")
	assert.ErrorIs(t, err, bkdomain.ErrNotFound)
}

func TestInitiate_BookingNotPayable(t *testing.T) {
	e := newEnv(t)

	e.bk.byID[e.booking.ID].Status = bkdomain.StatusCancelled
	_, err := e.initiate("")
	assert.ErrorIs(t, err, pmdomain.ErrBookingNotPayable, "cancelled")

	e.bk.byID[e.booking.ID].Status = bkdomain.StatusPending
	e.now = e.now.Add(time.Hour)
	_, err = e.initiate("")
	assert.ErrorIs(t, err, pmdomain.ErrBookingNotPayable, "reservation expired")
	assert.Empty(t, e.pay.byID)
}

func TestInitiate_KeyTooLong(t *testing.T) {
	e := newEnv(t)
	long := make([]byte, maxKeyLen+1)
	for i := range long {
		long[i] = 'a'
	}
	_, err := e.initiate(string(long))
	assert.ErrorIs(t, err, ErrValidation)
}

// ---------- simulate: success ----------

func TestSimulate_Success_ConfirmsBookingCommitsStockIssuesTickets(t *testing.T) {
	e := newEnv(t)
	p, err := e.initiate("")
	require.NoError(t, err)

	got, err := e.simulate(p.ID, "success") // case-insensitive
	require.NoError(t, err)
	assert.Equal(t, pmdomain.StatusSuccess, got.Status)
	assert.Equal(t, bkdomain.StatusConfirmed, e.bk.byID[e.booking.ID].Status)

	assert.Equal(t, 0, e.inv.reserved[e.typeA])
	assert.Equal(t, 2, e.inv.sold[e.typeA])
	assert.Equal(t, 1, e.inv.sold[e.typeB])

	require.Len(t, e.tk.all, 3, "one ticket per purchased seat")
	numbers, hashes := map[string]bool{}, map[string]bool{}
	for _, tk := range e.tk.all {
		assert.Equal(t, tkdomain.StatusActive, tk.Status)
		assert.True(t, e.now.Equal(tk.IssuedAt))
		numbers[tk.Number] = true
		hashes[tk.QRTokenHash] = true
		assert.Equal(t, "h-tok-"+tk.ID.String(), tk.QRTokenHash)
	}
	assert.Len(t, numbers, 3, "ticket numbers are unique")
	assert.Len(t, hashes, 3, "QR hashes are unique")
}

func TestSimulate_DuplicateSuccess_IssuesTicketsOnce(t *testing.T) {
	e := newEnv(t)
	p, err := e.initiate("")
	require.NoError(t, err)

	_, err = e.simulate(p.ID, "SUCCESS")
	require.NoError(t, err)
	again, err := e.simulate(p.ID, "SUCCESS")
	require.NoError(t, err, "duplicate callback is acknowledged")

	assert.Equal(t, pmdomain.StatusSuccess, again.Status)
	assert.Len(t, e.tk.all, 3, "no extra tickets")
	assert.Equal(t, 2, e.inv.sold[e.typeA], "stock committed once")
}

func TestSimulate_SuccessAfterBookingExpired_IsRejected(t *testing.T) {
	e := newEnv(t)
	p, err := e.initiate("")
	require.NoError(t, err)

	e.now = e.now.Add(time.Hour) // reservation window passed
	_, err = e.simulate(p.ID, "SUCCESS")
	assert.ErrorIs(t, err, pmdomain.ErrBookingNotPayable)
	assert.Empty(t, e.tk.all)
	assert.Equal(t, 2, e.inv.reserved[e.typeA], "stock is left for the expiry worker")
	assert.Equal(t, 0, e.inv.sold[e.typeA])
	assert.Equal(t, bkdomain.StatusPending, e.bk.byID[e.booking.ID].Status)
}

func TestSimulate_SuccessAfterBookingCancelled_IsRejected(t *testing.T) {
	e := newEnv(t)
	p, err := e.initiate("")
	require.NoError(t, err)

	e.bk.byID[e.booking.ID].Status = bkdomain.StatusCancelled
	_, err = e.simulate(p.ID, "SUCCESS")
	assert.ErrorIs(t, err, pmdomain.ErrBookingNotPayable)
	assert.Empty(t, e.tk.all)
}

// ---------- simulate: failure ----------

func TestSimulate_Failed_KeepsBookingPendingAndAllowsRetry(t *testing.T) {
	e := newEnv(t)
	p, err := e.initiate("")
	require.NoError(t, err)

	got, err := e.simulate(p.ID, "FAILED")
	require.NoError(t, err)
	assert.Equal(t, pmdomain.StatusFailed, got.Status)
	assert.Equal(t, bkdomain.StatusPending, e.bk.byID[e.booking.ID].Status)
	assert.Equal(t, 2, e.inv.reserved[e.typeA], "reservation is kept for a retry")
	assert.Empty(t, e.tk.all)

	retry, err := e.initiate("") // a new payment may start
	require.NoError(t, err)
	assert.NotEqual(t, p.ID, retry.ID)

	_, err = e.simulate(retry.ID, "SUCCESS")
	require.NoError(t, err)
	assert.Len(t, e.tk.all, 3)
}

func TestSimulate_ConflictingResultsAreRejected(t *testing.T) {
	e := newEnv(t)
	p, err := e.initiate("")
	require.NoError(t, err)
	_, err = e.simulate(p.ID, "FAILED")
	require.NoError(t, err)

	_, err = e.simulate(p.ID, "SUCCESS")
	assert.ErrorIs(t, err, pmdomain.ErrAlreadyFinal)
	assert.Empty(t, e.tk.all)

	p2, err := e.initiate("")
	require.NoError(t, err)
	_, err = e.simulate(p2.ID, "SUCCESS")
	require.NoError(t, err)
	_, err = e.simulate(p2.ID, "FAILED")
	assert.ErrorIs(t, err, pmdomain.ErrAlreadyFinal)
	assert.Equal(t, pmdomain.StatusSuccess, e.pay.byID[p2.ID].Status)
}

// ---------- simulate: access and validation ----------

func TestSimulate_Access(t *testing.T) {
	e := newEnv(t)
	p, err := e.initiate("")
	require.NoError(t, err)
	ctx := context.Background()

	_, err = e.svc.Simulate(ctx, Actor{uuid.New(), user.RoleAttendee}, p.ID, "SUCCESS", "")
	assert.ErrorIs(t, err, pmdomain.ErrNotFound, "other attendee")
	_, err = e.svc.Simulate(ctx, Actor{uuid.New(), user.RoleOrganizer}, p.ID, "SUCCESS", "")
	assert.ErrorIs(t, err, pmdomain.ErrNotFound, "organizer")

	_, err = e.svc.Simulate(ctx, Actor{uuid.New(), user.RoleAdmin}, p.ID, "SUCCESS", "")
	assert.NoError(t, err, "admin may simulate")
}

func TestSimulate_Validation(t *testing.T) {
	e := newEnv(t)
	p, err := e.initiate("")
	require.NoError(t, err)

	_, err = e.simulate(p.ID, "MAYBE")
	assert.ErrorIs(t, err, ErrValidation)
	_, err = e.simulate(p.ID, "")
	assert.ErrorIs(t, err, ErrValidation)

	_, err = e.svc.Simulate(context.Background(), Actor{e.attendee, user.RoleAttendee}, p.ID, "FAILED",
		string(make([]byte, maxReasonLen+1)))
	assert.ErrorIs(t, err, ErrValidation)

	_, err = e.simulate(uuid.New(), "SUCCESS")
	assert.ErrorIs(t, err, pmdomain.ErrNotFound)
}
