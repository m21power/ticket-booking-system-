package booking

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bkdomain "ticket-booking-system/internal/domain/booking"
	evdomain "ticket-booking-system/internal/domain/event"
	orgdomain "ticket-booking-system/internal/domain/organizer"
	"ticket-booking-system/internal/domain/user"
)

// ---------- fakes ----------

type fakeTx struct{}

func (fakeTx) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

type fakeBookings struct {
	byID       map[uuid.UUID]*bkdomain.Booking
	raceWinner *bkdomain.Booking // simulates a concurrent request winning the unique index
	lastFilter bkdomain.ListFilter
}

func (f *fakeBookings) Create(_ context.Context, b *bkdomain.Booking) error {
	if f.raceWinner != nil {
		w := *f.raceWinner
		f.byID[w.ID] = &w
		f.raceWinner = nil
		return bkdomain.ErrDuplicateRequest
	}
	if b.ID == uuid.Nil {
		b.ID = uuid.New()
	}
	c := *b
	f.byID[b.ID] = &c
	return nil
}

func (f *fakeBookings) GetByID(_ context.Context, id uuid.UUID) (*bkdomain.Booking, error) {
	b, ok := f.byID[id]
	if !ok {
		return nil, bkdomain.ErrNotFound
	}
	c := *b
	return &c, nil
}

func (f *fakeBookings) GetByIdempotencyKey(_ context.Context, attendee uuid.UUID, key string) (*bkdomain.Booking, error) {
	for _, b := range f.byID {
		if b.AttendeeID != nil && *b.AttendeeID == attendee && b.IdempotencyKey != nil && *b.IdempotencyKey == key {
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

func (f *fakeBookings) UpdateStatusIfPending(_ context.Context, id uuid.UUID, to bkdomain.Status, at time.Time) (bool, error) {
	b, ok := f.byID[id]
	if !ok || b.Status != bkdomain.StatusPending {
		return false, nil
	}
	b.Status = to
	return true, nil
}

func (f *fakeBookings) ListExpiredPending(_ context.Context, now time.Time, limit int) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	for id, b := range f.byID {
		if b.Status == bkdomain.StatusPending && b.ReservationExpiresAt != nil && !b.ReservationExpiresAt.After(now) {
			ids = append(ids, id)
		}
	}
	return ids, nil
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
	for _, it := range items { // check all first, like a rolled-back transaction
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

func (f *fakeInventory) Release(_ context.Context, items []bkdomain.ReserveItem) error {
	for _, it := range items {
		f.types[it.TicketTypeID].reserved -= it.Quantity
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

type fakeEvents struct{ byID map[uuid.UUID]*evdomain.Event }

func (f *fakeEvents) GetByID(_ context.Context, id uuid.UUID) (*evdomain.Event, error) {
	e, ok := f.byID[id]
	if !ok {
		return nil, evdomain.ErrNotFound
	}
	c := *e
	return &c, nil
}

type fakeUsers struct{ byID map[uuid.UUID]*user.User }

func (f *fakeUsers) GetByID(_ context.Context, id uuid.UUID) (*user.User, error) {
	u, ok := f.byID[id]
	if !ok {
		return nil, user.ErrNotFound
	}
	return u, nil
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

// ---------- test environment ----------

type env struct {
	svc      *Service
	bk       *fakeBookings
	inv      *fakeInventory
	events   *fakeEvents
	orgs     *fakeOrgs
	now      time.Time
	event    *evdomain.Event
	attendee uuid.UUID
	ownerID  uuid.UUID // owner of the event's organizer
	ga, vip  uuid.UUID
}

func newEnv(t *testing.T) *env {
	t.Helper()
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	orgID, ownerID, attendeeID := uuid.New(), uuid.New(), uuid.New()

	ev := &evdomain.Event{
		ID: uuid.New(), OrganizerID: orgID, Status: evdomain.StatusPublished,
		StartsAt: now.Add(48 * time.Hour), EndsAt: now.Add(52 * time.Hour),
	}
	e := &env{
		now: now, event: ev, attendee: attendeeID, ownerID: ownerID,
		ga: uuid.New(), vip: uuid.New(),
		bk:     &fakeBookings{byID: map[uuid.UUID]*bkdomain.Booking{}},
		events: &fakeEvents{byID: map[uuid.UUID]*evdomain.Event{ev.ID: ev}},
		orgs:   &fakeOrgs{byOwner: map[uuid.UUID]*orgdomain.Organizer{ownerID: {ID: orgID}}},
	}
	e.inv = &fakeInventory{types: map[uuid.UUID]*stock{
		e.ga: {total: 10, info: bkdomain.TicketTypeInfo{
			ID: e.ga, EventID: ev.ID, Name: "GA", Price: decimal.NewFromInt(100), MaxPerPurchase: 4, IsActive: true}},
		e.vip: {total: 2, info: bkdomain.TicketTypeInfo{
			ID: e.vip, EventID: ev.ID, Name: "VIP", Price: decimal.NewFromInt(500), MaxPerPurchase: 2, IsActive: true}},
	}}
	phone := "0911000000"
	users := &fakeUsers{byID: map[uuid.UUID]*user.User{
		attendeeID: {ID: attendeeID, FullName: "Abebe Kebede", Phone: &phone, Role: user.RoleAttendee},
	}}
	e.svc = NewService(e.bk, e.inv, e.events, users, e.orgs, fakeTx{})
	e.svc.now = func() time.Time { return e.now }
	return e
}

func (e *env) create(key string, items ...ItemInput) (*bkdomain.Booking, error) {
	return e.svc.Create(context.Background(), e.attendee,
		CreateInput{EventID: e.event.ID, Items: items, IdempotencyKey: key})
}

// ---------- create ----------

func TestCreate_Success(t *testing.T) {
	e := newEnv(t)
	b, err := e.create("", ItemInput{e.ga, 2}, ItemInput{e.vip, 1})
	require.NoError(t, err)

	assert.Equal(t, bkdomain.StatusPending, b.Status)
	assert.Equal(t, bkdomain.ChannelOnline, b.Channel)
	assert.True(t, b.Total.Equal(decimal.NewFromInt(700)), "total %s", b.Total)
	assert.Len(t, b.Items, 2)
	assert.Equal(t, "Abebe Kebede", b.CustomerName)
	assert.True(t, b.ReservationExpiresAt.Equal(e.now.Add(ReservationTTL)))
	assert.Equal(t, 2, e.inv.types[e.ga].reserved)
	assert.Equal(t, 1, e.inv.types[e.vip].reserved)
}

func TestCreate_InsufficientStock_ReservesNothing(t *testing.T) {
	e := newEnv(t)
	_, err := e.create("", ItemInput{e.ga, 1}, ItemInput{e.vip, 2}) // VIP ok
	require.NoError(t, err)

	_, err = e.create("", ItemInput{e.ga, 1}, ItemInput{e.vip, 1}) // VIP sold out
	assert.ErrorIs(t, err, bkdomain.ErrInsufficientStock)
	assert.Equal(t, 1, e.inv.types[e.ga].reserved, "GA from the failed attempt must not stay reserved")
}

func TestCreate_Validation(t *testing.T) {
	e := newEnv(t)
	cases := map[string]struct {
		items []ItemInput
		want  error
	}{
		"no items":        {nil, ErrValidation},
		"nil ticket type": {[]ItemInput{{uuid.Nil, 1}}, ErrValidation},
		"zero quantity":   {[]ItemInput{{e.ga, 0}}, bkdomain.ErrInvalidQuantity},
		"negative":        {[]ItemInput{{e.ga, -1}}, bkdomain.ErrInvalidQuantity},
		"duplicate lines": {[]ItemInput{{e.ga, 1}, {e.ga, 2}}, bkdomain.ErrDuplicateItem},
		"over per-order":  {[]ItemInput{{e.ga, 5}}, bkdomain.ErrInvalidQuantity},
		"unknown type":    {[]ItemInput{{uuid.New(), 1}}, bkdomain.ErrTicketNotFound},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := e.create("", tc.items...)
			assert.ErrorIs(t, err, tc.want)
		})
	}
	assert.Equal(t, 0, e.inv.types[e.ga].reserved)
}

func TestCreate_TicketTypeOfAnotherEvent(t *testing.T) {
	e := newEnv(t)
	e.inv.types[e.ga].info.EventID = uuid.New()
	_, err := e.create("", ItemInput{e.ga, 1})
	assert.ErrorIs(t, err, bkdomain.ErrTicketNotFound)
}

func TestCreate_TicketNotOnSale(t *testing.T) {
	e := newEnv(t)
	future := e.now.Add(time.Hour)
	past := e.now.Add(-time.Hour)

	e.inv.types[e.ga].info.SaleStartsAt = &future
	_, err := e.create("", ItemInput{e.ga, 1})
	assert.ErrorIs(t, err, bkdomain.ErrTicketNotOnSale, "sale not started")

	e.inv.types[e.ga].info.SaleStartsAt = nil
	e.inv.types[e.ga].info.SaleEndsAt = &past
	_, err = e.create("", ItemInput{e.ga, 1})
	assert.ErrorIs(t, err, bkdomain.ErrTicketNotOnSale, "sale ended")

	e.inv.types[e.ga].info.SaleEndsAt = nil
	e.inv.types[e.ga].info.IsActive = false
	_, err = e.create("", ItemInput{e.ga, 1})
	assert.ErrorIs(t, err, bkdomain.ErrTicketNotOnSale, "inactive")
}

func TestCreate_EventNotOnSale(t *testing.T) {
	e := newEnv(t)

	e.event.Status = evdomain.StatusDraft
	_, err := e.create("", ItemInput{e.ga, 1})
	assert.ErrorIs(t, err, bkdomain.ErrEventNotOnSale, "draft")

	e.event.Status = evdomain.StatusCancelled
	_, err = e.create("", ItemInput{e.ga, 1})
	assert.ErrorIs(t, err, bkdomain.ErrEventNotOnSale, "cancelled")

	e.event.Status = evdomain.StatusPublished
	e.event.EndsAt = e.now.Add(-time.Minute)
	_, err = e.create("", ItemInput{e.ga, 1})
	assert.ErrorIs(t, err, bkdomain.ErrEventNotOnSale, "ended")
}

func TestCreate_UnknownEvent(t *testing.T) {
	e := newEnv(t)
	_, err := e.svc.Create(context.Background(), e.attendee,
		CreateInput{EventID: uuid.New(), Items: []ItemInput{{e.ga, 1}}})
	assert.ErrorIs(t, err, evdomain.ErrNotFound)
}

func TestCreate_IdempotentReplay(t *testing.T) {
	e := newEnv(t)
	first, err := e.create("key-1", ItemInput{e.ga, 2})
	require.NoError(t, err)
	second, err := e.create("key-1", ItemInput{e.ga, 2})
	require.NoError(t, err)

	assert.Equal(t, first.ID, second.ID)
	assert.Equal(t, 2, e.inv.types[e.ga].reserved, "replay must not reserve again")
	assert.Len(t, e.bk.byID, 1)
}

func TestCreate_IdempotencyRace_ReturnsWinner(t *testing.T) {
	e := newEnv(t)
	key := "race-key"
	winner := &bkdomain.Booking{ID: uuid.New(), AttendeeID: &e.attendee, IdempotencyKey: &key,
		EventID: e.event.ID, Status: bkdomain.StatusPending}
	e.bk.raceWinner = winner

	b, err := e.create(key, ItemInput{e.ga, 1})
	require.NoError(t, err)
	assert.Equal(t, winner.ID, b.ID)
}

func TestCreate_KeyTooLong(t *testing.T) {
	e := newEnv(t)
	long := make([]byte, maxKeyLen+1)
	for i := range long {
		long[i] = 'a'
	}
	_, err := e.create(string(long), ItemInput{e.ga, 1})
	assert.ErrorIs(t, err, ErrValidation)
}

// ---------- cancel ----------

func TestCancel_ReleasesStockOnce(t *testing.T) {
	e := newEnv(t)
	b, err := e.create("", ItemInput{e.ga, 3})
	require.NoError(t, err)
	actor := Actor{UserID: e.attendee, Role: user.RoleAttendee}

	got, err := e.svc.Cancel(context.Background(), actor, b.ID)
	require.NoError(t, err)
	assert.Equal(t, bkdomain.StatusCancelled, got.Status)
	assert.Equal(t, 0, e.inv.types[e.ga].reserved)

	_, err = e.svc.Cancel(context.Background(), actor, b.ID)
	assert.ErrorIs(t, err, bkdomain.ErrInvalidTransition)
	assert.Equal(t, 0, e.inv.types[e.ga].reserved, "second cancel must not release again")
}

func TestCancel_OtherUserSeesNotFound(t *testing.T) {
	e := newEnv(t)
	b, err := e.create("", ItemInput{e.ga, 1})
	require.NoError(t, err)

	_, err = e.svc.Cancel(context.Background(), Actor{UserID: uuid.New(), Role: user.RoleAttendee}, b.ID)
	assert.ErrorIs(t, err, bkdomain.ErrNotFound)
	assert.Equal(t, 1, e.inv.types[e.ga].reserved)
}

func TestCancel_ConfirmedBookingRejected(t *testing.T) {
	e := newEnv(t)
	b, err := e.create("", ItemInput{e.ga, 1})
	require.NoError(t, err)
	e.bk.byID[b.ID].Status = bkdomain.StatusConfirmed

	_, err = e.svc.Cancel(context.Background(), Actor{UserID: e.attendee, Role: user.RoleAttendee}, b.ID)
	assert.ErrorIs(t, err, bkdomain.ErrInvalidTransition)
}

// ---------- expiry ----------

func TestExpireDue(t *testing.T) {
	e := newEnv(t)
	stale, err := e.create("", ItemInput{e.ga, 2})
	require.NoError(t, err)
	paid, err := e.create("", ItemInput{e.ga, 1})
	require.NoError(t, err)
	e.bk.byID[paid.ID].Status = bkdomain.StatusConfirmed // paid before the deadline

	e.now = e.now.Add(ReservationTTL + time.Minute)

	n, err := e.svc.ExpireDue(context.Background(), 100)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.Equal(t, bkdomain.StatusExpired, e.bk.byID[stale.ID].Status)
	assert.Equal(t, bkdomain.StatusConfirmed, e.bk.byID[paid.ID].Status)
	assert.Equal(t, 1, e.inv.types[e.ga].reserved, "only the stale booking's 2 tickets are released")

	n, err = e.svc.ExpireDue(context.Background(), 100)
	require.NoError(t, err)
	assert.Equal(t, 0, n, "running twice must not release twice")
}

func TestExpireDue_NotYetDue(t *testing.T) {
	e := newEnv(t)
	_, err := e.create("", ItemInput{e.ga, 2})
	require.NoError(t, err)
	n, err := e.svc.ExpireDue(context.Background(), 100)
	require.NoError(t, err)
	assert.Equal(t, 0, n)
	assert.Equal(t, 2, e.inv.types[e.ga].reserved)
}

// ---------- visibility ----------

func TestGet_Visibility(t *testing.T) {
	e := newEnv(t)
	b, err := e.create("", ItemInput{e.ga, 1})
	require.NoError(t, err)
	ctx := context.Background()

	cases := map[string]struct {
		actor Actor
		ok    bool
	}{
		"owner":             {Actor{e.attendee, user.RoleAttendee}, true},
		"other attendee":    {Actor{uuid.New(), user.RoleAttendee}, false},
		"event's organizer": {Actor{e.ownerID, user.RoleOrganizer}, true},
		"other organizer":   {Actor{uuid.New(), user.RoleOrganizer}, false},
		"admin":             {Actor{uuid.New(), user.RoleAdmin}, true},
		"pos staff":         {Actor{uuid.New(), user.RolePOS}, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := e.svc.Get(ctx, tc.actor, b.ID)
			if tc.ok {
				require.NoError(t, err)
				assert.Equal(t, b.ID, got.ID)
				return
			}
			assert.ErrorIs(t, err, bkdomain.ErrNotFound)
		})
	}
}

func TestList_FilterByRole(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()

	_, err := e.svc.List(ctx, Actor{e.attendee, user.RoleAttendee}, ListInput{})
	require.NoError(t, err)
	require.NotNil(t, e.bk.lastFilter.AttendeeID)
	assert.Equal(t, e.attendee, *e.bk.lastFilter.AttendeeID)
	assert.Nil(t, e.bk.lastFilter.OrganizerID)

	_, err = e.svc.List(ctx, Actor{e.ownerID, user.RoleOrganizer}, ListInput{})
	require.NoError(t, err)
	require.NotNil(t, e.bk.lastFilter.OrganizerID)
	assert.Equal(t, e.event.OrganizerID, *e.bk.lastFilter.OrganizerID)
	assert.Nil(t, e.bk.lastFilter.AttendeeID)

	_, err = e.svc.List(ctx, Actor{uuid.New(), user.RoleAdmin}, ListInput{})
	require.NoError(t, err)
	assert.Nil(t, e.bk.lastFilter.AttendeeID)
	assert.Nil(t, e.bk.lastFilter.OrganizerID)
}

func TestList_OrganizerWithoutProfileGetsEmpty(t *testing.T) {
	e := newEnv(t)
	res, err := e.svc.List(context.Background(), Actor{uuid.New(), user.RoleOrganizer}, ListInput{})
	require.NoError(t, err)
	assert.Empty(t, res.Items)
}

func TestList_PagingAndStatusValidation(t *testing.T) {
	e := newEnv(t)
	actor := Actor{uuid.New(), user.RoleAdmin}

	res, err := e.svc.List(context.Background(), actor, ListInput{Page: -3, PageSize: 5000})
	require.NoError(t, err)
	assert.Equal(t, 1, res.Page)
	assert.Equal(t, 100, res.PageSize)

	_, err = e.svc.List(context.Background(), actor, ListInput{Status: "bogus"})
	assert.ErrorIs(t, err, ErrValidation)

	_, err = e.svc.List(context.Background(), actor, ListInput{Status: "pending"})
	require.NoError(t, err)
	require.NotNil(t, e.bk.lastFilter.Status)
	assert.Equal(t, bkdomain.StatusPending, *e.bk.lastFilter.Status)
}
