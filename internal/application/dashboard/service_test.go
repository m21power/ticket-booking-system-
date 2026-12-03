package dashboard

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	dbdomain "ticket-booking-system/internal/domain/dashboard"
	fndomain "ticket-booking-system/internal/domain/finance"
	orgdomain "ticket-booking-system/internal/domain/organizer"
	sfdomain "ticket-booking-system/internal/domain/staff"
	"ticket-booking-system/internal/domain/user"
)

type fakeReader struct {
	orgID, staffID uuid.UUID
	dayStart       time.Time
}

func (f *fakeReader) AdminStats(context.Context) (*dbdomain.Admin, error) {
	return &dbdomain.Admin{ConfirmedBookings: 7}, nil
}
func (f *fakeReader) OrganizerStats(_ context.Context, id uuid.UUID) (*dbdomain.Organizer, error) {
	f.orgID = id
	return &dbdomain.Organizer{PendingPayouts: 2}, nil
}
func (f *fakeReader) AttendeeStats(context.Context, uuid.UUID) (*dbdomain.Attendee, error) {
	return &dbdomain.Attendee{}, nil
}
func (f *fakeReader) POSStats(_ context.Context, id uuid.UUID, d time.Time) (*dbdomain.POS, error) {
	f.staffID, f.dayStart = id, d
	return &dbdomain.POS{SalesCount: 3}, nil
}
func (f *fakeReader) ScannerStats(_ context.Context, id uuid.UUID, d time.Time) (*dbdomain.Scanner, error) {
	f.staffID = id
	return &dbdomain.Scanner{SuccessfulScans: 4}, nil
}

type fakeBalances struct{}

func (fakeBalances) Balance(context.Context, uuid.UUID, string) (fndomain.Balance, error) {
	return fndomain.Balance{Ledger: decimal.NewFromInt(1000), Reserved: decimal.NewFromInt(300)}, nil
}

type fakeOrgs struct{ org *orgdomain.Organizer }

func (f fakeOrgs) GetByOwnerID(context.Context, uuid.UUID) (*orgdomain.Organizer, error) {
	if f.org == nil {
		return nil, orgdomain.ErrNotFound
	}
	return f.org, nil
}

type fakeStaff struct{ st *sfdomain.Staff }

func (f fakeStaff) GetByUserID(context.Context, uuid.UUID) (*sfdomain.Staff, error) {
	if f.st == nil {
		return nil, sfdomain.ErrNotFound
	}
	return f.st, nil
}

func TestGet_PicksSectionByRole(t *testing.T) {
	orgID, staffID := uuid.New(), uuid.New()
	rd := &fakeReader{}
	svc := NewService(rd, fakeBalances{},
		fakeOrgs{&orgdomain.Organizer{ID: orgID}}, fakeStaff{&sfdomain.Staff{ID: staffID}})
	ctx := context.Background()

	d, err := svc.Get(ctx, Actor{uuid.New(), user.RoleAdmin})
	require.NoError(t, err)
	assert.Equal(t, int64(7), d.Admin.ConfirmedBookings)
	assert.Nil(t, d.Organizer)

	d, err = svc.Get(ctx, Actor{uuid.New(), user.RoleOrganizer})
	require.NoError(t, err)
	assert.Equal(t, orgID, rd.orgID)
	assert.True(t, d.Organizer.AvailableBalance.Equal(decimal.NewFromInt(700)))

	d, err = svc.Get(ctx, Actor{uuid.New(), user.RolePOS})
	require.NoError(t, err)
	assert.Equal(t, staffID, rd.staffID)
	assert.Equal(t, int64(3), d.POS.SalesCount)

	d, err = svc.Get(ctx, Actor{uuid.New(), user.RoleScanner})
	require.NoError(t, err)
	assert.Equal(t, int64(4), d.Scanner.SuccessfulScans)

	d, err = svc.Get(ctx, Actor{uuid.New(), user.RoleAttendee})
	require.NoError(t, err)
	assert.NotNil(t, d.Attendee)
}

func TestGet_NoProfile(t *testing.T) {
	svc := NewService(&fakeReader{}, fakeBalances{}, fakeOrgs{}, fakeStaff{})
	for _, role := range []user.Role{user.RoleOrganizer, user.RolePOS, user.RoleScanner} {
		_, err := svc.Get(context.Background(), Actor{uuid.New(), role})
		assert.ErrorIs(t, err, ErrNoProfile, string(role))
	}
}

func TestGet_UnknownRole(t *testing.T) {
	svc := NewService(&fakeReader{}, fakeBalances{}, fakeOrgs{}, fakeStaff{})
	_, err := svc.Get(context.Background(), Actor{uuid.New(), user.Role("NOPE")})
	assert.ErrorIs(t, err, ErrRole)
}

func TestDayStart_IsMidnightEthiopiaTime(t *testing.T) {
	svc := NewService(&fakeReader{}, fakeBalances{}, fakeOrgs{}, fakeStaff{})
	svc.now = func() time.Time { return time.Date(2026, 12, 3, 22, 30, 0, 0, time.UTC) } // 01:30 on Dec 4 in EAT
	assert.Equal(t, time.Date(2026, 12, 3, 21, 0, 0, 0, time.UTC), svc.dayStart().UTC())
}
