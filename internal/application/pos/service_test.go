package pos

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bkdomain "ticket-booking-system/internal/domain/booking"
	evdomain "ticket-booking-system/internal/domain/event"
	orgdomain "ticket-booking-system/internal/domain/organizer"
	pmdomain "ticket-booking-system/internal/domain/payment"
	sfdomain "ticket-booking-system/internal/domain/staff"
	tkdomain "ticket-booking-system/internal/domain/ticket"
	"ticket-booking-system/internal/domain/user"
)

// ---------- fakes ----------

type fakeTx struct{}

func (fakeTx) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

type fakeBookings struct {
	byID        map[uuid.UUID]*bkdomain.Booking
	hideLookup  bool // next key lookup misses, like a concurrent request not yet committed
	dupOnCreate bool // next Create loses the unique-index race
	lastFilter  bkdomain.ListFilter
}

func (f *fakeBookings) Create(_ context.Context, b *bkdomain.Booking) error {
	if f.dupOnCreate {
		f.dupOnCreate = false
		return bkdomain.ErrDuplicateRequest
	}
	b.ID = uuid.New()
	for i := range b.Items {
		b.Items[i].ID = uuid.New()
		b.Items[i].BookingID = b.ID
	}
	c := *b
	f.byID[b.ID] = &c
	return nil
}

func (f *fakeBookings) GetByStaffIdempotencyKey(_ context.Context, staffID uuid.UUID, key string) (*bkdomain.Booking, error) {
	if f.hideLookup {
		f.hideLookup = false
		return nil, bkdomain.ErrNotFound
	}
	for _, b := range f.byID {
		if b.SoldByStaffID != nil && *b.SoldByStaffID == staffID && b.IdempotencyKey != nil && *b.IdempotencyKey == key {
			c := *b
			return &c, nil
		}
	}
	return nil, bkdomain.ErrNotFound
}

func (f *fakeBookings) List(_ context.Context, fl bkdomain.ListFilter) ([]*bkdomain.Booking, int64, error) {
	f.lastFilter = fl
	return nil, 0, nil
}

func (f *fakeBookings) hasItem(bookingID, itemID uuid.UUID) bool {
	b, ok := f.byID[bookingID]
	if !ok {
		return false
	}
	for _, it := range b.Items {
		if it.ID == itemID {
			return true
		}
	}
	return false
}

type stock struct {
	info                  bkdomain.TicketTypeInfo
	total, sold, reserved int
}

type fakeInventory struct{ types map[uuid.UUID]*stock }

func (f *fakeInventory) GetTypes(_ context.Context, ids []uuid.UUID) ([]bkdomain.TicketTypeInfo, error) {
	var out []bkdomain.TicketTypeInfo
	for _, id := range ids {
		if s, ok := f.types[id]; ok {
			out = append(out, s.info)
		}
	}
	return out, nil
}

func (f *fakeInventory) Reserve(_ context.Context, items []bkdomain.ReserveItem) error {
	for _, it := range items {
		s := f.types[it.TicketTypeID]
		if s == nil || s.total-s.sold-s.reserved < it.Quantity {
			return bkdomain.ErrInsufficientStock
		}
	}
	for _, it := range items {
		f.types[it.TicketTypeID].reserved += it.Quantity
	}
	return nil
}

func (f *fakeInventory) Commit(_ context.Context, items []bkdomain.ReserveItem) error {
	for _, it := range items {
		s := f.types[it.TicketTypeID]
		s.reserved -= it.Quantity
		s.sold += it.Quantity
	}
	return nil
}

type fakePayments struct{ all []*pmdomain.Payment }

func (f *fakePayments) Create(_ context.Context, p *pmdomain.Payment) error {
	p.ID = uuid.New()
	c := *p
	f.all = append(f.all, &c)
	return nil
}

func (f *fakePayments) GetByIdempotencyKey(_ context.Context, bookingID uuid.UUID, key string) (*pmdomain.Payment, error) {
	for _, p := range f.all {
		if p.BookingID == bookingID && p.IdempotencyKey != nil && *p.IdempotencyKey == key {
			c := *p
			return &c, nil
		}
	}
	return nil, pmdomain.ErrNotFound
}

type fakeTickets struct {
	all []*tkdomain.Ticket
	bk  *fakeBookings
}

func (f *fakeTickets) CreateMany(_ context.Context, ts []*tkdomain.Ticket) error {
	f.all = append(f.all, ts...)
	return nil
}

func (f *fakeTickets) List(_ context.Context, fl tkdomain.Filter) ([]*tkdomain.Ticket, int64, error) {
	var out []*tkdomain.Ticket
	for _, t := range f.all {
		if fl.BookingID != nil && !f.bk.hasItem(*fl.BookingID, t.BookingItemID) {
			continue
		}
		out = append(out, t)
	}
	return out, int64(len(out)), nil
}

type fakeStaff struct {
	byUser   map[uuid.UUID]*sfdomain.Staff
	assigned map[uuid.UUID][]*sfdomain.Staff
}

func (f *fakeStaff) GetByUserID(_ context.Context, userID uuid.UUID) (*sfdomain.Staff, error) {
	s, ok := f.byUser[userID]
	if !ok {
		return nil, sfdomain.ErrNotFound
	}
	return s, nil
}

func (f *fakeStaff) ListAssigned(_ context.Context, eventID uuid.UUID) ([]*sfdomain.Staff, error) {
	return f.assigned[eventID], nil
}

type fakeEvents struct{ byID map[uuid.UUID]*evdomain.Event }

func (f *fakeEvents) GetByID(_ context.Context, id uuid.UUID) (*evdomain.Event, error) {
	e, ok := f.byID[id]
	if !ok {
		return nil, evdomain.ErrNotFound
	}
	c := *e
	return &c, nil
}

type fakeOrgs struct {
	byOwner map[uuid.UUID]*orgdomain.Organizer
}

func (f *fakeOrgs) GetByOwnerID(_ context.Context, owner uuid.UUID) (*orgdomain.Organizer, error) {
	o, ok := f.byOwner[owner]
	if !ok {
		return nil, orgdomain.ErrNotFound
	}
	return o, nil
}

type fakeQR struct{}

func (fakeQR) Token(id uuid.UUID) string { return "tok-" + id.String() }
func (fakeQR) Hash(token string) string  { return "hash-" + token }

// ---------- test environment ----------

type env struct {
	org     *orgdomain.Organizer
	svc     *Service
	bk      *fakeBookings
	inv     *fakeInventory
	pay     *fakePayments
	tk      *fakeTickets
	st      *fakeStaff
	now     time.Time
	event   *evdomain.Event
	staff   *sfdomain.Staff
	posUser uuid.UUID
	ownerID uuid.UUID
	ga, vip uuid.UUID
}

func newEnv(t *testing.T) *env {
	t.Helper()
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	orgID, ownerID, posUser, staffID := uuid.New(), uuid.New(), uuid.New(), uuid.New()

	ev := &evdomain.Event{
		ID: uuid.New(), OrganizerID: orgID, Status: evdomain.StatusPublished,
		StartsAt: now.Add(48 * time.Hour), EndsAt: now.Add(52 * time.Hour),
	}
	staff := &sfdomain.Staff{ID: staffID, OrganizerID: orgID, UserID: posUser, Type: sfdomain.TypePOS, Active: true}

	e := &env{
		now: now, event: ev, staff: staff, posUser: posUser, ownerID: ownerID,
		ga: uuid.New(), vip: uuid.New(),
		bk:  &fakeBookings{byID: map[uuid.UUID]*bkdomain.Booking{}},
		pay: &fakePayments{},
		st: &fakeStaff{
			byUser:   map[uuid.UUID]*sfdomain.Staff{posUser: staff},
			assigned: map[uuid.UUID][]*sfdomain.Staff{ev.ID: {staff}},
		},
	}
	e.tk = &fakeTickets{bk: e.bk}
	e.inv = &fakeInventory{types: map[uuid.UUID]*stock{
		e.ga: {total: 10, info: bkdomain.TicketTypeInfo{
			ID: e.ga, EventID: ev.ID, Name: "GA", Price: decimal.NewFromInt(100), MaxPerPurchase: 4, IsActive: true}},
		e.vip: {total: 2, info: bkdomain.TicketTypeInfo{
			ID: e.vip, EventID: ev.ID, Name: "VIP", Price: decimal.NewFromInt(500), MaxPerPurchase: 2, IsActive: true}},
	}}
	events := &fakeEvents{byID: map[uuid.UUID]*evdomain.Event{ev.ID: ev}}
	org := &orgdomain.Organizer{ID: orgID, Status: orgdomain.StatusApproved}
	orgs := &fakeOrgs{byOwner: map[uuid.UUID]*orgdomain.Organizer{ownerID: org}}
	e.org = org

	e.svc = NewService(e.bk, e.inv, e.pay, e.tk, e.st, events, orgs, fakeQR{}, fakeTx{}, &fakeSales{})
	e.svc.now = func() time.Time { return e.now }
	return e
}

func (e *env) actor() Actor { return Actor{UserID: e.posUser, Role: user.RolePOS} }

func (e *env) sell(key string, items ...ItemInput) (*Sale, error) {
	return e.svc.Sell(context.Background(), e.actor(),
		SellInput{EventID: e.event.ID, Items: items, IdempotencyKey: key})
}

func (e *env) nothingSold(t *testing.T) {
	t.Helper()
	assert.Equal(t, 0, e.inv.types[e.ga].sold)
	assert.Equal(t, 0, e.inv.types[e.ga].reserved)
	assert.Empty(t, e.pay.all)
	assert.Empty(t, e.tk.all)
}

// ---------- sell ----------

func TestSell_Success(t *testing.T) {
	e := newEnv(t)
	s, err := e.svc.Sell(context.Background(), e.actor(), SellInput{
		EventID: e.event.ID, Items: []ItemInput{{e.ga, 2}, {e.vip, 1}},
		CustomerName: "Abebe Kebede", CustomerPhone: "0911000000",
	})
	require.NoError(t, err)

	b := s.Booking
	assert.Equal(t, bkdomain.StatusConfirmed, b.Status)
	assert.Equal(t, bkdomain.ChannelPOS, b.Channel)
	assert.Nil(t, b.AttendeeID)
	require.NotNil(t, b.SoldByStaffID)
	assert.Equal(t, e.staff.ID, *b.SoldByStaffID)
	assert.True(t, b.Total.Equal(decimal.NewFromInt(700)), "total %s", b.Total)
	assert.Equal(t, "Abebe Kebede", b.CustomerName)
	require.NotNil(t, b.CustomerPhone)
	assert.Equal(t, "0911000000", *b.CustomerPhone)
	assert.Nil(t, b.ReservationExpiresAt)
	assert.NotNil(t, b.ConfirmedAt)

	assert.Equal(t, 2, e.inv.types[e.ga].sold)
	assert.Equal(t, 1, e.inv.types[e.vip].sold)
	assert.Equal(t, 0, e.inv.types[e.ga].reserved, "stock must be committed, not left reserved")

	p := s.Payment
	assert.Equal(t, pmdomain.MethodCash, p.Method)
	assert.Equal(t, pmdomain.StatusSuccess, p.Status)
	assert.True(t, p.Amount.Equal(decimal.NewFromInt(700)))
	assert.NotNil(t, p.PaidAt)
	assert.Equal(t, b.ID, p.BookingID)

	require.Len(t, s.Tickets, 3)
	assert.Len(t, e.tk.all, 3)
	numbers := map[string]bool{}
	for _, v := range s.Tickets {
		assert.NotEmpty(t, v.QRToken)
		assert.Equal(t, tkdomain.StatusActive, v.Ticket.Status)
		assert.Equal(t, "hash-"+v.QRToken, v.Ticket.QRTokenHash, "only the hash is stored")
		numbers[v.Ticket.Number] = true
	}
	assert.Len(t, numbers, 3, "ticket numbers must be unique")
}

func TestSell_WalkInDefaults(t *testing.T) {
	e := newEnv(t)
	s, err := e.sell("", ItemInput{e.ga, 1})
	require.NoError(t, err)
	assert.Equal(t, "Walk-in customer", s.Booking.CustomerName)
	assert.Nil(t, s.Booking.CustomerPhone)
	assert.Nil(t, s.Booking.CustomerEmail)
}

func TestSell_InsufficientStock_IssuesNothingMore(t *testing.T) {
	e := newEnv(t)
	_, err := e.sell("", ItemInput{e.vip, 2})
	require.NoError(t, err)

	_, err = e.sell("", ItemInput{e.ga, 1}, ItemInput{e.vip, 1}) // VIP sold out
	assert.ErrorIs(t, err, bkdomain.ErrInsufficientStock)
	assert.Equal(t, 0, e.inv.types[e.ga].sold)
	assert.Equal(t, 0, e.inv.types[e.ga].reserved)
	assert.Len(t, e.pay.all, 1, "no payment for the failed sale")
	assert.Len(t, e.tk.all, 2, "no tickets for the failed sale")
}

func TestSell_Authorization(t *testing.T) {
	cases := map[string]struct {
		mutate func(*env)
		actor  func(*env) Actor
		want   error
	}{
		"attendee role": {
			actor: func(e *env) Actor { return Actor{UserID: e.posUser, Role: user.RoleAttendee} },
			want:  ErrNotAuthorized,
		},
		"pos user without staff row": {
			actor: func(*env) Actor { return Actor{UserID: uuid.New(), Role: user.RolePOS} },
			want:  ErrNotAuthorized,
		},
		"scanner staff": {
			mutate: func(e *env) { e.staff.Type = sfdomain.TypeScanner },
			want:   sfdomain.ErrWrongStaffType,
		},
		"organizer not approved": {
			mutate: func(e *env) { e.org.Status = orgdomain.StatusSuspended },
			want:   ErrNotAuthorized,
		},
		"inactive staff": {
			mutate: func(e *env) { e.staff.Active = false },
			want:   ErrNotAuthorized,
		},
		"event of another organizer": {
			mutate: func(e *env) { e.event.OrganizerID = uuid.New() },
			want:   ErrNotAuthorized,
		},
		"not assigned to the event": {
			mutate: func(e *env) { e.st.assigned[e.event.ID] = nil },
			want:   ErrNotAuthorized,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			if tc.mutate != nil {
				tc.mutate(e)
			}
			actor := e.actor()
			if tc.actor != nil {
				actor = tc.actor(e)
			}
			_, err := e.svc.Sell(context.Background(), actor,
				SellInput{EventID: e.event.ID, Items: []ItemInput{{e.ga, 1}}})
			assert.ErrorIs(t, err, tc.want)
			e.nothingSold(t)
		})
	}
}

func TestSell_EventNotOnSale(t *testing.T) {
	e := newEnv(t)

	e.event.Status = evdomain.StatusDraft
	_, err := e.sell("", ItemInput{e.ga, 1})
	assert.ErrorIs(t, err, bkdomain.ErrEventNotOnSale, "draft")

	e.event.Status = evdomain.StatusCancelled
	_, err = e.sell("", ItemInput{e.ga, 1})
	assert.ErrorIs(t, err, bkdomain.ErrEventNotOnSale, "cancelled")

	e.event.Status = evdomain.StatusPublished
	e.event.EndsAt = e.now.Add(-time.Minute)
	_, err = e.sell("", ItemInput{e.ga, 1})
	assert.ErrorIs(t, err, bkdomain.ErrEventNotOnSale, "ended")
	e.nothingSold(t)
}

func TestSell_UnknownEvent(t *testing.T) {
	e := newEnv(t)
	_, err := e.svc.Sell(context.Background(), e.actor(),
		SellInput{EventID: uuid.New(), Items: []ItemInput{{e.ga, 1}}})
	assert.ErrorIs(t, err, evdomain.ErrNotFound)
}

func TestSell_Validation(t *testing.T) {
	e := newEnv(t)
	cases := map[string]struct {
		in   SellInput
		want error
	}{
		"no event":        {SellInput{Items: []ItemInput{{e.ga, 1}}}, ErrValidation},
		"no items":        {SellInput{EventID: e.event.ID}, ErrValidation},
		"nil ticket type": {SellInput{EventID: e.event.ID, Items: []ItemInput{{uuid.Nil, 1}}}, ErrValidation},
		"zero quantity":   {SellInput{EventID: e.event.ID, Items: []ItemInput{{e.ga, 0}}}, bkdomain.ErrInvalidQuantity},
		"duplicate lines": {SellInput{EventID: e.event.ID, Items: []ItemInput{{e.ga, 1}, {e.ga, 2}}}, bkdomain.ErrDuplicateItem},
		"over per-sale":   {SellInput{EventID: e.event.ID, Items: []ItemInput{{e.ga, 5}}}, bkdomain.ErrInvalidQuantity},
		"unknown type":    {SellInput{EventID: e.event.ID, Items: []ItemInput{{uuid.New(), 1}}}, bkdomain.ErrTicketNotFound},
		"name too long": {SellInput{EventID: e.event.ID, Items: []ItemInput{{e.ga, 1}},
			CustomerName: strings.Repeat("a", maxNameLen+1)}, ErrValidation},
		"phone too long": {SellInput{EventID: e.event.ID, Items: []ItemInput{{e.ga, 1}},
			CustomerPhone: strings.Repeat("1", maxPhoneLen+1)}, ErrValidation},
		"bad email": {SellInput{EventID: e.event.ID, Items: []ItemInput{{e.ga, 1}},
			CustomerEmail: "not-an-email"}, ErrValidation},
		"key too long": {SellInput{EventID: e.event.ID, Items: []ItemInput{{e.ga, 1}},
			IdempotencyKey: strings.Repeat("k", maxKeyLen+1)}, ErrValidation},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := e.svc.Sell(context.Background(), e.actor(), tc.in)
			assert.ErrorIs(t, err, tc.want)
		})
	}
	e.nothingSold(t)
}

func TestSell_TicketTypeProblems(t *testing.T) {
	e := newEnv(t)

	e.inv.types[e.ga].info.EventID = uuid.New()
	_, err := e.sell("", ItemInput{e.ga, 1})
	assert.ErrorIs(t, err, bkdomain.ErrTicketNotFound, "type of another event")

	e.inv.types[e.ga].info.EventID = e.event.ID
	e.inv.types[e.ga].info.IsActive = false
	_, err = e.sell("", ItemInput{e.ga, 1})
	assert.ErrorIs(t, err, bkdomain.ErrTicketNotOnSale, "inactive")
	e.nothingSold(t)
}

func TestSell_IdempotentReplay(t *testing.T) {
	e := newEnv(t)
	first, err := e.sell("sale-1", ItemInput{e.ga, 2})
	require.NoError(t, err)
	second, err := e.sell("sale-1", ItemInput{e.ga, 2})
	require.NoError(t, err)

	assert.Equal(t, first.Booking.ID, second.Booking.ID)
	assert.Equal(t, first.Payment.ID, second.Payment.ID)
	assert.Equal(t, tokens(first), tokens(second), "replay returns the same QR tokens")
	assert.Equal(t, 2, e.inv.types[e.ga].sold, "replay must not sell again")
	assert.Len(t, e.pay.all, 1)
	assert.Len(t, e.tk.all, 2)
}

func TestSell_IdempotencyRace_ReturnsWinner(t *testing.T) {
	e := newEnv(t)
	first, err := e.sell("race", ItemInput{e.ga, 1})
	require.NoError(t, err)

	// The second request misses the key lookup, then loses the insert race.
	e.bk.hideLookup = true
	e.bk.dupOnCreate = true
	second, err := e.sell("race", ItemInput{e.ga, 1})
	require.NoError(t, err)

	assert.Equal(t, first.Booking.ID, second.Booking.ID)
	assert.Equal(t, 1, e.inv.types[e.ga].sold)
	assert.Len(t, e.pay.all, 1)
}

func tokens(s *Sale) map[string]bool {
	m := map[string]bool{}
	for _, v := range s.Tickets {
		m[v.QRToken] = true
	}
	return m
}

// ---------- list ----------

func TestList_FilterByRole(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	_, err := e.svc.List(ctx, e.actor(), ListInput{})
	require.NoError(t, err)
	require.NotNil(t, e.bk.lastFilter.SoldByStaffID)
	assert.Equal(t, e.staff.ID, *e.bk.lastFilter.SoldByStaffID)
	require.NotNil(t, e.bk.lastFilter.Channel)
	assert.Equal(t, bkdomain.ChannelPOS, *e.bk.lastFilter.Channel)
	assert.Nil(t, e.bk.lastFilter.OrganizerID)

	_, err = e.svc.List(ctx, Actor{e.ownerID, user.RoleOrganizer}, ListInput{})
	require.NoError(t, err)
	require.NotNil(t, e.bk.lastFilter.OrganizerID)
	assert.Equal(t, e.event.OrganizerID, *e.bk.lastFilter.OrganizerID)
	assert.Nil(t, e.bk.lastFilter.SoldByStaffID)
	assert.Equal(t, bkdomain.ChannelPOS, *e.bk.lastFilter.Channel)

	_, err = e.svc.List(ctx, Actor{uuid.New(), user.RoleAdmin}, ListInput{})
	require.NoError(t, err)
	assert.Nil(t, e.bk.lastFilter.OrganizerID)
	assert.Nil(t, e.bk.lastFilter.SoldByStaffID)
	assert.Equal(t, bkdomain.ChannelPOS, *e.bk.lastFilter.Channel)
}

func TestList_EmptyForOthers(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for name, a := range map[string]Actor{
		"attendee":             {uuid.New(), user.RoleAttendee},
		"pos user without row": {uuid.New(), user.RolePOS},
		"organizer no profile": {uuid.New(), user.RoleOrganizer},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := e.svc.List(ctx, a, ListInput{})
			require.NoError(t, err)
			assert.Empty(t, res.Items)
		})
	}
}

func TestList_Paging(t *testing.T) {
	e := newEnv(t)
	res, err := e.svc.List(context.Background(), Actor{uuid.New(), user.RoleAdmin}, ListInput{Page: -3, PageSize: 5000})
	require.NoError(t, err)
	assert.Equal(t, 1, res.Page)
	assert.Equal(t, 100, res.PageSize)
}

func (f *fakeOrgs) GetByID(_ context.Context, id uuid.UUID) (*orgdomain.Organizer, error) {
	for _, o := range f.byOwner {
		if o.ID == id {
			return o, nil
		}
	}
	return nil, orgdomain.ErrNotFound
}
