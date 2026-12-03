package ticket

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	orgdomain "ticket-booking-system/internal/domain/organizer"
	tkdomain "ticket-booking-system/internal/domain/ticket"
	"ticket-booking-system/internal/domain/user"
)

type fakeRepo struct {
	tkdomain.TicketRepository
	last   tkdomain.Filter
	result []*tkdomain.Ticket
}

func (f *fakeRepo) List(_ context.Context, fl tkdomain.Filter) ([]*tkdomain.Ticket, int64, error) {
	f.last = fl
	return f.result, int64(len(f.result)), nil
}

type fakeOrgs struct {
	byOwner map[uuid.UUID]*orgdomain.Organizer
}

func (f fakeOrgs) GetByOwnerID(_ context.Context, owner uuid.UUID) (*orgdomain.Organizer, error) {
	if o, ok := f.byOwner[owner]; ok {
		return o, nil
	}
	return nil, orgdomain.ErrNotFound
}

type fakeQR struct{}

func (fakeQR) Token(id uuid.UUID) string { return "tok-" + id.String() }
func (fakeQR) Hash(t string) string      { return "h-" + t }

func setup() (*Service, *fakeRepo, uuid.UUID, uuid.UUID) {
	ownerID, orgID := uuid.New(), uuid.New()
	repo := &fakeRepo{result: []*tkdomain.Ticket{{ID: uuid.New()}}}
	svc := NewService(repo, fakeOrgs{map[uuid.UUID]*orgdomain.Organizer{ownerID: {ID: orgID}}}, fakeQR{})
	return svc, repo, ownerID, orgID
}

func TestList_AttendeeGetsOwnTicketsWithTokens(t *testing.T) {
	svc, repo, _, _ := setup()
	me := uuid.New()
	res, err := svc.List(context.Background(), Actor{me, user.RoleAttendee}, ListInput{})
	require.NoError(t, err)

	require.NotNil(t, repo.last.AttendeeID)
	assert.Equal(t, me, *repo.last.AttendeeID)
	require.Len(t, res.Items, 1)
	assert.Equal(t, "tok-"+res.Items[0].Ticket.ID.String(), res.Items[0].QRToken)
}

func TestList_OrganizerAndAdminNeverGetTokens(t *testing.T) {
	svc, repo, ownerID, orgID := setup()
	ctx := context.Background()

	res, err := svc.List(ctx, Actor{ownerID, user.RoleOrganizer}, ListInput{})
	require.NoError(t, err)
	require.NotNil(t, repo.last.OrganizerID)
	assert.Equal(t, orgID, *repo.last.OrganizerID)
	assert.Empty(t, res.Items[0].QRToken)

	res, err = svc.List(ctx, Actor{uuid.New(), user.RoleAdmin}, ListInput{})
	require.NoError(t, err)
	assert.Nil(t, repo.last.AttendeeID)
	assert.Nil(t, repo.last.OrganizerID)
	assert.Empty(t, res.Items[0].QRToken)
}

func TestList_OtherRolesAndMissingProfileGetNothing(t *testing.T) {
	svc, _, _, _ := setup()
	ctx := context.Background()

	res, err := svc.List(ctx, Actor{uuid.New(), user.RoleOrganizer}, ListInput{})
	require.NoError(t, err)
	assert.Empty(t, res.Items)

	res, err = svc.List(ctx, Actor{uuid.New(), user.RoleScanner}, ListInput{})
	require.NoError(t, err)
	assert.Empty(t, res.Items)
}

func TestList_PagingAndStatus(t *testing.T) {
	svc, repo, _, _ := setup()
	ctx := context.Background()
	admin := Actor{uuid.New(), user.RoleAdmin}

	res, err := svc.List(ctx, admin, ListInput{Page: -1, PageSize: 9999})
	require.NoError(t, err)
	assert.Equal(t, 1, res.Page)
	assert.Equal(t, 100, res.PageSize)

	_, err = svc.List(ctx, admin, ListInput{Status: "bogus"})
	assert.ErrorIs(t, err, ErrValidation)

	_, err = svc.List(ctx, admin, ListInput{Status: "used"})
	require.NoError(t, err)
	require.NotNil(t, repo.last.Status)
	assert.Equal(t, tkdomain.StatusUsed, *repo.last.Status)
}
