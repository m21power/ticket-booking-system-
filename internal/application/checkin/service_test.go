package checkin

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bkdomain "ticket-booking-system/internal/domain/booking"
	ckdomain "ticket-booking-system/internal/domain/checkin"
	evdomain "ticket-booking-system/internal/domain/event"
	orgdomain "ticket-booking-system/internal/domain/organizer"
	sfdomain "ticket-booking-system/internal/domain/staff"
	tkdomain "ticket-booking-system/internal/domain/ticket"
	"ticket-booking-system/internal/domain/user"
)

// ---------- fakes ----------

type fakeTx struct{}

func (fakeTx) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

type fakeRepo struct {
	byHash      map[string]*ckdomain.TicketInfo
	attempts    []*ckdomain.Attempt
	redemptions int
	loseRace    bool // the next Redeem loses to a concurrent scanner
}

func (f *fakeRepo) FindTicketByHash(_ context.Context, hash string) (*ckdomain.TicketInfo, error) {
	in, ok := f.byHash[hash]
	if !ok {
		return nil, ckdomain.ErrTicketNotFound
	}
	c := *in
	return &c, nil
}

func (f *fakeRepo) Redeem(_ context.Context, id, _ uuid.UUID, at time.Time) (bool, error) {
	for _, in := range f.byHash {
		if in.ID != id {
			continue
		}
		if f.loseRace {
			f.loseRace = false
			in.Status = tkdomain.StatusUsed
			in.UsedAt = &at
			return false, nil
		}
		if in.Status != tkdomain.StatusActive {
			return false, nil
		}
		in.Status = tkdomain.StatusUsed
		in.UsedAt = &at
		f.redemptions++
		return true, nil
	}
	return false, nil
}

func (f *fakeRepo) RecordAttempt(_ context.Context, a *ckdomain.Attempt) error {
	c := *a
	f.attempts = append(f.attempts, &c)
	return nil
}

type fakeStaff struct {
	byUser   map[uuid.UUID]*sfdomain.Staff
	assigned map[uuid.UUID][]*sfdomain.Staff
}

func (f *fakeStaff) GetByUserID(_ context.Context, id uuid.UUID) (*sfdomain.Staff, error) {
	s, ok := f.byUser[id]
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

type fakeOrgs struct{ org *orgdomain.Organizer }

func (f *fakeOrgs) GetByID(_ context.Context, id uuid.UUID) (*orgdomain.Organizer, error) {
	if f.org != nil && f.org.ID == id {
		return f.org, nil
	}
	return nil, orgdomain.ErrNotFound
}

type fakeQR struct{}

func (fakeQR) Token(id uuid.UUID) string { return "tok-" + id.String() }
func (fakeQR) Hash(token string) string  { return "h-" + token }

// ---------- test environment ----------

const goodToken = "tok-1"

type env struct {
	svc         *Service
	repo        *fakeRepo
	staffs      *fakeStaff
	now         time.Time
	event       *evdomain.Event
	org         *orgdomain.Organizer
	staff       *sfdomain.Staff
	info        *ckdomain.TicketInfo
	scannerUser uuid.UUID
}

func newEnv(t *testing.T) *env {
	t.Helper()
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	orgID, scannerUser, staffID := uuid.New(), uuid.New(), uuid.New()

	ev := &evdomain.Event{
		ID: uuid.New(), OrganizerID: orgID, Status: evdomain.StatusPublished,
		StartsAt: now.Add(-time.Hour), EndsAt: now.Add(4 * time.Hour),
	}
	org := &orgdomain.Organizer{ID: orgID, Status: orgdomain.StatusApproved}
	staff := &sfdomain.Staff{ID: staffID, OrganizerID: orgID, UserID: scannerUser, Type: sfdomain.TypeScanner, Active: true}
	info := &ckdomain.TicketInfo{
		ID: uuid.New(), EventID: ev.ID, Number: "TKT-AAAA", TicketTypeName: "GA",
		CustomerName: "Abebe Kebede", BookingStatus: bkdomain.StatusConfirmed, Status: tkdomain.StatusActive,
	}

	e := &env{
		now: now, event: ev, org: org, staff: staff, info: info, scannerUser: scannerUser,
		repo: &fakeRepo{byHash: map[string]*ckdomain.TicketInfo{"h-" + goodToken: info}},
		staffs: &fakeStaff{
			byUser:   map[uuid.UUID]*sfdomain.Staff{scannerUser: staff},
			assigned: map[uuid.UUID][]*sfdomain.Staff{ev.ID: {staff}},
		},
	}
	events := &fakeEvents{byID: map[uuid.UUID]*evdomain.Event{ev.ID: ev}}
	e.svc = NewService(e.repo, e.staffs, events, &fakeOrgs{org: org}, fakeQR{}, fakeTx{})
	e.svc.now = func() time.Time { return e.now }
	return e
}

func (e *env) actor() Actor { return Actor{UserID: e.scannerUser, Role: user.RoleScanner} }

func (e *env) scan(token string) (*Result, error) {
	return e.svc.Validate(context.Background(), e.actor(), token)
}

func (e *env) onlyAttempt(t *testing.T) *ckdomain.Attempt {
	t.Helper()
	require.Len(t, e.repo.attempts, 1)
	return e.repo.attempts[0]
}

// ---------- accepted scans ----------

func TestValidate_Success(t *testing.T) {
	e := newEnv(t)
	res, err := e.scan(goodToken)
	require.NoError(t, err)

	assert.True(t, res.Valid)
	assert.Empty(t, res.Reason)
	require.NotNil(t, res.Ticket)
	assert.Equal(t, "TKT-AAAA", res.Ticket.Number)
	assert.Equal(t, tkdomain.StatusUsed, res.Ticket.Status)
	require.NotNil(t, res.Ticket.UsedAt)
	assert.True(t, res.Ticket.UsedAt.Equal(e.now))

	assert.Equal(t, 1, e.repo.redemptions)
	a := e.onlyAttempt(t)
	assert.Equal(t, ckdomain.StatusSuccess, a.Status)
	require.NotNil(t, a.TicketID)
	assert.Equal(t, e.info.ID, *a.TicketID)
	assert.Equal(t, e.staff.ID, a.ScannerStaffID)
	assert.Equal(t, "h-"+goodToken, a.TokenHash)
	assert.Empty(t, a.Reason)
}

func TestValidate_TokenIsTrimmed(t *testing.T) {
	e := newEnv(t)
	res, err := e.scan("  " + goodToken + "\n")
	require.NoError(t, err)
	assert.True(t, res.Valid)
}

func TestValidate_SecondScanIsRejected(t *testing.T) {
	e := newEnv(t)
	_, err := e.scan(goodToken)
	require.NoError(t, err)

	res, err := e.scan(goodToken)
	require.NoError(t, err)
	assert.False(t, res.Valid)
	assert.Equal(t, ckdomain.ReasonAlreadyUsed, res.Reason)
	require.NotNil(t, res.Ticket)
	assert.NotNil(t, res.Ticket.UsedAt, "the scanner is told when it was used")

	assert.Equal(t, 1, e.repo.redemptions, "a ticket is redeemed once")
	require.Len(t, e.repo.attempts, 2)
	assert.Equal(t, ckdomain.StatusRejected, e.repo.attempts[1].Status)
	assert.Equal(t, ckdomain.ReasonAlreadyUsed, e.repo.attempts[1].Reason)
}

func TestValidate_LostRaceIsRecordedAsRejected(t *testing.T) {
	e := newEnv(t)
	e.repo.loseRace = true

	res, err := e.scan(goodToken)
	require.NoError(t, err)
	assert.False(t, res.Valid)
	assert.Equal(t, ckdomain.ReasonAlreadyUsed, res.Reason)

	a := e.onlyAttempt(t)
	assert.Equal(t, ckdomain.StatusRejected, a.Status, "the loser must not record a success")
	assert.Equal(t, 0, e.repo.redemptions)
}

// ---------- rejected scans are recorded ----------

func TestValidate_UnknownToken(t *testing.T) {
	e := newEnv(t)
	res, err := e.scan("garbage")
	require.NoError(t, err)

	assert.False(t, res.Valid)
	assert.Equal(t, ckdomain.ReasonInvalidToken, res.Reason)
	assert.Nil(t, res.Ticket)

	a := e.onlyAttempt(t)
	assert.Equal(t, ckdomain.StatusRejected, a.Status)
	assert.Nil(t, a.TicketID)
	assert.Equal(t, "h-garbage", a.TokenHash, "the hash is stored, not the scanned text")
}

func TestValidate_RejectionReasons(t *testing.T) {
	cases := map[string]struct {
		mutate func(*env)
		want   ckdomain.Reason
	}{
		"ticket of another organizer": {
			mutate: func(e *env) { e.event.OrganizerID = uuid.New() },
			want:   ckdomain.ReasonInvalidToken,
		},
		"scanner not assigned to the event": {
			mutate: func(e *env) { e.staffs.assigned[e.event.ID] = nil },
			want:   ckdomain.ReasonNotAssigned,
		},
		"event cancelled": {
			mutate: func(e *env) { e.event.Status = evdomain.StatusCancelled },
			want:   ckdomain.ReasonEventCancelled,
		},
		"event ended": {
			mutate: func(e *env) { e.event.EndsAt = e.now.Add(-time.Minute) },
			want:   ckdomain.ReasonEventEnded,
		},
		"booking refunded": {
			mutate: func(e *env) { e.info.BookingStatus = bkdomain.StatusRefunded },
			want:   ckdomain.ReasonNotConfirmed,
		},
		"ticket already used": {
			mutate: func(e *env) { e.info.Status = tkdomain.StatusUsed },
			want:   ckdomain.ReasonAlreadyUsed,
		},
		"ticket cancelled": {
			mutate: func(e *env) { e.info.Status = tkdomain.StatusCancelled },
			want:   ckdomain.ReasonTicketCanceled,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			tc.mutate(e)

			res, err := e.scan(goodToken)
			require.NoError(t, err)
			assert.False(t, res.Valid)
			assert.Equal(t, tc.want, res.Reason)
			assert.Equal(t, 0, e.repo.redemptions)

			a := e.onlyAttempt(t)
			assert.Equal(t, ckdomain.StatusRejected, a.Status)
			assert.Equal(t, tc.want, a.Reason)
		})
	}
}

func TestValidate_OtherOrganizersTicketRevealsNothing(t *testing.T) {
	e := newEnv(t)
	e.event.OrganizerID = uuid.New()

	res, err := e.scan(goodToken)
	require.NoError(t, err)
	assert.Nil(t, res.Ticket, "no ticket details for another organizer's ticket")
	assert.Nil(t, e.onlyAttempt(t).TicketID)
}

// ---------- authorization and validation: errors, nothing recorded ----------

func TestValidate_NotAllowed(t *testing.T) {
	cases := map[string]struct {
		mutate func(*env)
		actor  func(*env) Actor
		want   error
	}{
		"attendee role": {
			actor: func(e *env) Actor { return Actor{UserID: e.scannerUser, Role: user.RoleAttendee} },
			want:  ErrNotAuthorized,
		},
		"admin role": {
			actor: func(e *env) Actor { return Actor{UserID: e.scannerUser, Role: user.RoleAdmin} },
			want:  ErrNotAuthorized,
		},
		"scanner user without staff row": {
			actor: func(*env) Actor { return Actor{UserID: uuid.New(), Role: user.RoleScanner} },
			want:  ErrNotAuthorized,
		},
		"POS staff": {
			mutate: func(e *env) { e.staff.Type = sfdomain.TypePOS },
			want:   ckdomain.ErrNotScanner,
		},
		"inactive scanner": {
			mutate: func(e *env) { e.staff.Active = false },
			want:   ErrNotAuthorized,
		},
		"organizer suspended": {
			mutate: func(e *env) { e.org.Status = orgdomain.StatusSuspended },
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
			_, err := e.svc.Validate(context.Background(), actor, goodToken)
			assert.ErrorIs(t, err, tc.want)
			assert.Empty(t, e.repo.attempts)
			assert.Equal(t, 0, e.repo.redemptions)
		})
	}
}

func TestValidate_BadInput(t *testing.T) {
	e := newEnv(t)
	for name, tok := range map[string]string{
		"empty":    "",
		"blank":    "   ",
		"too long": strings.Repeat("a", maxTokenLen+1),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := e.scan(tok)
			assert.ErrorIs(t, err, ErrValidation)
		})
	}
	assert.Empty(t, e.repo.attempts)
}
