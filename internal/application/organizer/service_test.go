package organizer

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	orgdomain "ticket-booking-system/internal/domain/organizer"
)

type fakeRepo struct {
	byID       map[uuid.UUID]*orgdomain.Organizer
	lastFilter orgdomain.ListFilter
}

func (f *fakeRepo) Create(_ context.Context, o *orgdomain.Organizer) error {
	for _, e := range f.byID {
		if e.OwnerUserID == o.OwnerUserID {
			return orgdomain.ErrAlreadyExists
		}
	}
	o.ID = uuid.New()
	cp := *o
	f.byID[o.ID] = &cp
	return nil
}
func (f *fakeRepo) GetByID(_ context.Context, id uuid.UUID) (*orgdomain.Organizer, error) {
	if o, ok := f.byID[id]; ok {
		cp := *o
		return &cp, nil
	}
	return nil, orgdomain.ErrNotFound
}
func (f *fakeRepo) GetByIDForUpdate(ctx context.Context, id uuid.UUID) (*orgdomain.Organizer, error) {
	return f.GetByID(ctx, id)
}
func (f *fakeRepo) GetByOwnerID(_ context.Context, owner uuid.UUID) (*orgdomain.Organizer, error) {
	for _, o := range f.byID {
		if o.OwnerUserID == owner {
			cp := *o
			return &cp, nil
		}
	}
	return nil, orgdomain.ErrNotFound
}
func (f *fakeRepo) Update(_ context.Context, o *orgdomain.Organizer) error {
	if _, ok := f.byID[o.ID]; !ok {
		return orgdomain.ErrNotFound
	}
	cp := *o
	f.byID[o.ID] = &cp
	return nil
}
func (f *fakeRepo) List(_ context.Context, fl orgdomain.ListFilter) ([]*orgdomain.Organizer, int64, error) {
	f.lastFilter = fl
	var out []*orgdomain.Organizer
	for _, o := range f.byID {
		if fl.Status == nil || o.Status == *fl.Status {
			cp := *o
			out = append(out, &cp)
		}
	}
	return out, int64(len(out)), nil
}

type fakeTx struct{}

func (fakeTx) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

func newSvc() (*Service, *fakeRepo) {
	r := &fakeRepo{byID: map[uuid.UUID]*orgdomain.Organizer{}}
	return NewService(r, fakeTx{}), r
}

func validInput() ProfileInput {
	return ProfileInput{Name: "Acme Events", ContactEmail: "info@acme.et", ContactPhone: "+251911000001"}
}

func TestCreate(t *testing.T) {
	ctx := context.Background()

	t.Run("success is pending and empty optionals become nil", func(t *testing.T) {
		s, _ := newSvc()
		o, err := s.Create(ctx, uuid.New(), validInput())
		require.NoError(t, err)
		require.Equal(t, orgdomain.StatusPending, o.Status)
		require.Nil(t, o.Description)
		require.Equal(t, "info@acme.et", *o.ContactEmail)
	})

	t.Run("second profile for same owner", func(t *testing.T) {
		s, _ := newSvc()
		owner := uuid.New()
		_, err := s.Create(ctx, owner, validInput())
		require.NoError(t, err)
		_, err = s.Create(ctx, owner, validInput())
		require.ErrorIs(t, err, orgdomain.ErrAlreadyExists)
	})

	t.Run("validation", func(t *testing.T) {
		cases := map[string]func(*ProfileInput){
			"empty name": func(i *ProfileInput) { i.Name = "  " },
			"long name":  func(i *ProfileInput) { i.Name = strings.Repeat("a", 201) },
			"bad email":  func(i *ProfileInput) { i.ContactEmail = "not-an-email" },
			"bad phone":  func(i *ProfileInput) { i.ContactPhone = "12" },
		}
		for name, mutate := range cases {
			s, _ := newSvc()
			in := validInput()
			mutate(&in)
			_, err := s.Create(ctx, uuid.New(), in)
			require.ErrorIs(t, err, ErrValidation, name)
		}
	})
}

func TestAdminWorkflow(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc()
	owner, admin := uuid.New(), uuid.New()

	o, err := s.Create(ctx, owner, validInput())
	require.NoError(t, err)

	_, err = s.Reject(ctx, o.ID, admin, " ")
	require.ErrorIs(t, err, orgdomain.ErrReasonRequired)

	rejected, err := s.Reject(ctx, o.ID, admin, "documents incomplete")
	require.NoError(t, err)
	require.Equal(t, orgdomain.StatusRejected, rejected.Status)

	_, err = s.Approve(ctx, o.ID, admin)
	require.ErrorIs(t, err, orgdomain.ErrInvalidTransition, "rejected cannot be approved directly")

	// Owner fixes the profile -> back to PENDING
	in := validInput()
	in.Name = "Acme Events PLC"
	resubmitted, err := s.UpdateMine(ctx, owner, in)
	require.NoError(t, err)
	require.Equal(t, orgdomain.StatusPending, resubmitted.Status)
	require.Nil(t, resubmitted.RejectionReason)

	approved, err := s.Approve(ctx, o.ID, admin)
	require.NoError(t, err)
	require.True(t, approved.CanPublishEvents())
	require.Equal(t, admin, *approved.ApprovedBy)

	suspended, err := s.Suspend(ctx, o.ID, admin)
	require.NoError(t, err)
	require.Equal(t, orgdomain.StatusSuspended, suspended.Status)

	back, err := s.Reinstate(ctx, o.ID, admin)
	require.NoError(t, err)
	require.Equal(t, orgdomain.StatusApproved, back.Status)
}

func TestNotFound(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc()

	_, err := s.Approve(ctx, uuid.New(), uuid.New())
	require.ErrorIs(t, err, orgdomain.ErrNotFound)
	_, err = s.GetMine(ctx, uuid.New())
	require.ErrorIs(t, err, orgdomain.ErrNotFound)
	_, err = s.UpdateMine(ctx, uuid.New(), validInput())
	require.ErrorIs(t, err, orgdomain.ErrNotFound)
}

func TestList(t *testing.T) {
	ctx := context.Background()
	s, repo := newSvc()

	_, err := s.List(ctx, ListInput{Status: "BOGUS"})
	require.ErrorIs(t, err, ErrValidation)

	_, err = s.List(ctx, ListInput{})
	require.NoError(t, err)
	require.Equal(t, 20, repo.lastFilter.Limit)
	require.Equal(t, 0, repo.lastFilter.Offset)
	require.Nil(t, repo.lastFilter.Status)

	_, err = s.List(ctx, ListInput{Status: "approved", Page: 3, PageSize: 500})
	require.NoError(t, err)
	require.Equal(t, orgdomain.StatusApproved, *repo.lastFilter.Status)
	require.Equal(t, 100, repo.lastFilter.Limit, "page size is capped")
	require.Equal(t, 200, repo.lastFilter.Offset)
}
