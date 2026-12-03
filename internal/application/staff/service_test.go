package staff

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	evdomain "ticket-booking-system/internal/domain/event"
	orgdomain "ticket-booking-system/internal/domain/organizer"
	sfdomain "ticket-booking-system/internal/domain/staff"
	"ticket-booking-system/internal/domain/user"
)

// ---------- fakes ----------

type fakeTx struct{}

func (fakeTx) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

type fakeHasher struct{}

func (fakeHasher) Hash(p string) (string, error) { return "hash:" + p, nil }

type fakeUsers struct{ created []*user.User }

func (f *fakeUsers) Create(_ context.Context, u *user.User) error {
	for _, x := range f.created {
		if x.Phone != nil && u.Phone != nil && *x.Phone == *u.Phone {
			return user.ErrAlreadyExists
		}
	}
	f.created = append(f.created, u)
	return nil
}

type assignKey struct{ event, staff uuid.UUID }

type fakeStaff struct {
	byID     map[uuid.UUID]*sfdomain.Staff
	assigned map[assignKey]bool
}

func (f *fakeStaff) Create(_ context.Context, s *sfdomain.Staff) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	c := *s
	f.byID[s.ID] = &c
	return nil
}

func (f *fakeStaff) GetByID(_ context.Context, id uuid.UUID) (*sfdomain.Staff, error) {
	s, ok := f.byID[id]
	if !ok {
		return nil, sfdomain.ErrNotFound
	}
	c := *s
	return &c, nil
}

func (f *fakeStaff) ListByOrganizer(_ context.Context, org uuid.UUID, _, _ int) ([]*sfdomain.Staff, int64, error) {
	var out []*sfdomain.Staff
	for _, s := range f.byID {
		if s.OrganizerID == org {
			c := *s
			out = append(out, &c)
		}
	}
	return out, int64(len(out)), nil
}

func (f *fakeStaff) SetActive(_ context.Context, id uuid.UUID, active bool) error {
	s, ok := f.byID[id]
	if !ok {
		return sfdomain.ErrNotFound
	}
	s.Active = active
	return nil
}

func (f *fakeStaff) Assign(_ context.Context, ev, st uuid.UUID, _ sfdomain.Type) error {
	f.assigned[assignKey{ev, st}] = true
	return nil
}

func (f *fakeStaff) Unassign(_ context.Context, ev, st uuid.UUID, _ sfdomain.Type) (bool, error) {
	k := assignKey{ev, st}
	had := f.assigned[k]
	delete(f.assigned, k)
	return had, nil
}

func (f *fakeStaff) ListAssigned(_ context.Context, ev uuid.UUID) ([]*sfdomain.Staff, error) {
	var out []*sfdomain.Staff
	for k := range f.assigned {
		if k.event == ev {
			c := *f.byID[k.staff]
			out = append(out, &c)
		}
	}
	return out, nil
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

type fakeEvents struct{ byID map[uuid.UUID]*evdomain.Event }

func (f fakeEvents) GetByID(_ context.Context, id uuid.UUID) (*evdomain.Event, error) {
	e, ok := f.byID[id]
	if !ok {
		return nil, evdomain.ErrNotFound
	}
	c := *e
	return &c, nil
}

// ---------- environment ----------

type env struct {
	svc                       *Service
	users                     *fakeUsers
	repo                      *fakeStaff
	ownerA, ownerB, ownerPend uuid.UUID
	orgA, orgB                uuid.UUID
	eventA, eventB            uuid.UUID
	events                    map[uuid.UUID]*evdomain.Event
}

func newEnv() *env {
	e := &env{
		users:  &fakeUsers{},
		repo:   &fakeStaff{byID: map[uuid.UUID]*sfdomain.Staff{}, assigned: map[assignKey]bool{}},
		ownerA: uuid.New(), ownerB: uuid.New(), ownerPend: uuid.New(),
		orgA: uuid.New(), orgB: uuid.New(),
		eventA: uuid.New(), eventB: uuid.New(),
	}
	e.events = map[uuid.UUID]*evdomain.Event{
		e.eventA: {ID: e.eventA, OrganizerID: e.orgA, Status: evdomain.StatusPublished},
		e.eventB: {ID: e.eventB, OrganizerID: e.orgB, Status: evdomain.StatusPublished},
	}
	orgs := fakeOrgs{map[uuid.UUID]*orgdomain.Organizer{
		e.ownerA:    {ID: e.orgA, Status: orgdomain.StatusApproved},
		e.ownerB:    {ID: e.orgB, Status: orgdomain.StatusApproved},
		e.ownerPend: {ID: uuid.New(), Status: orgdomain.StatusPending},
	}}
	e.svc = NewService(e.repo, e.users, orgs, fakeEvents{e.events}, fakeHasher{}, fakeTx{})
	return e
}

func (e *env) addStaff(owner uuid.UUID, phone, typ string) *sfdomain.Staff {
	s, err := e.svc.Create(context.Background(), owner,
		CreateInput{FullName: "Staff " + phone, Phone: phone, Password: "Secret123!", StaffType: typ})
	if err != nil {
		panic(err)
	}
	return s
}

// ---------- create ----------

func TestCreate_Success(t *testing.T) {
	e := newEnv()
	s, err := e.svc.Create(context.Background(), e.ownerA, CreateInput{
		FullName: "  Kebede  ", Phone: "+251 911-000-111", Password: "Secret123!", StaffType: "pos",
	})
	require.NoError(t, err)

	assert.Equal(t, e.orgA, s.OrganizerID)
	assert.Equal(t, sfdomain.TypePOS, s.Type)
	assert.True(t, s.Active)
	assert.Equal(t, "Kebede", s.FullName)
	assert.Equal(t, e.ownerA, s.CreatedBy)

	require.Len(t, e.users.created, 1)
	u := e.users.created[0]
	assert.Equal(t, user.RolePOS, u.Role)
	assert.Equal(t, "+251911000111", *u.Phone)
	assert.Equal(t, "hash:Secret123!", u.PasswordHash, "password is hashed, never stored raw")
	assert.True(t, u.Active)
	assert.Equal(t, u.ID, s.UserID)
}

func TestCreate_ScannerGetsScannerRole(t *testing.T) {
	e := newEnv()
	e.addStaff(e.ownerA, "+251911000112", "SCANNER")
	assert.Equal(t, user.RoleScanner, e.users.created[0].Role)
}

func TestCreate_Validation(t *testing.T) {
	e := newEnv()
	ok := CreateInput{FullName: "A", Phone: "+251911000111", Password: "Secret123!", StaffType: "POS"}
	cases := map[string]func(*CreateInput){
		"empty name":     func(i *CreateInput) { i.FullName = " " },
		"bad phone":      func(i *CreateInput) { i.Phone = "abc" },
		"short password": func(i *CreateInput) { i.Password = "short" },
		"long password":  func(i *CreateInput) { i.Password = string(make([]byte, 73)) },
		"bad type":       func(i *CreateInput) { i.StaffType = "ADMIN" },
		"empty type":     func(i *CreateInput) { i.StaffType = "" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			in := ok
			mutate(&in)
			_, err := e.svc.Create(context.Background(), e.ownerA, in)
			assert.ErrorIs(t, err, ErrValidation)
		})
	}
	assert.Empty(t, e.users.created)
}

func TestCreate_OrganizerRules(t *testing.T) {
	e := newEnv()
	in := CreateInput{FullName: "A", Phone: "+251911000111", Password: "Secret123!", StaffType: "POS"}

	_, err := e.svc.Create(context.Background(), uuid.New(), in)
	assert.ErrorIs(t, err, sfdomain.ErrNoOrganizerProfile)

	_, err = e.svc.Create(context.Background(), e.ownerPend, in)
	assert.ErrorIs(t, err, sfdomain.ErrOrganizerNotApproved)
	assert.Empty(t, e.users.created)
}

func TestCreate_DuplicatePhoneCreatesNoStaff(t *testing.T) {
	e := newEnv()
	e.addStaff(e.ownerA, "+251911000111", "POS")
	_, err := e.svc.Create(context.Background(), e.ownerB, CreateInput{
		FullName: "B", Phone: "+251911000111", Password: "Secret123!", StaffType: "SCANNER"})
	assert.ErrorIs(t, err, user.ErrAlreadyExists)
	assert.Len(t, e.repo.byID, 1)
}

// ---------- list / activate ----------

func TestList_OnlyOwnOrganizersStaff(t *testing.T) {
	e := newEnv()
	e.addStaff(e.ownerA, "+251911000111", "POS")
	e.addStaff(e.ownerA, "+251911000112", "SCANNER")
	e.addStaff(e.ownerB, "+251911000113", "POS")

	res, err := e.svc.List(context.Background(), e.ownerA, ListInput{Page: -1, PageSize: 9999})
	require.NoError(t, err)
	assert.Len(t, res.Items, 2)
	assert.EqualValues(t, 2, res.Total)
	assert.Equal(t, 1, res.Page)
	assert.Equal(t, 100, res.PageSize)

	_, err = e.svc.List(context.Background(), uuid.New(), ListInput{})
	assert.ErrorIs(t, err, sfdomain.ErrNoOrganizerProfile)
}

func TestSetActive(t *testing.T) {
	e := newEnv()
	s := e.addStaff(e.ownerA, "+251911000111", "POS")
	ctx := context.Background()

	got, err := e.svc.SetActive(ctx, e.ownerA, s.ID, false)
	require.NoError(t, err)
	assert.False(t, got.Active)
	assert.False(t, e.repo.byID[s.ID].Active)

	got, err = e.svc.SetActive(ctx, e.ownerA, s.ID, true)
	require.NoError(t, err)
	assert.True(t, got.Active)

	_, err = e.svc.SetActive(ctx, e.ownerB, s.ID, false)
	assert.ErrorIs(t, err, sfdomain.ErrNotFound, "other organizer's staff is hidden")
	assert.True(t, e.repo.byID[s.ID].Active)

	_, err = e.svc.SetActive(ctx, e.ownerA, uuid.New(), false)
	assert.ErrorIs(t, err, sfdomain.ErrNotFound)
}

// ---------- assignments ----------

func TestAssign_IsIdempotent(t *testing.T) {
	e := newEnv()
	s := e.addStaff(e.ownerA, "+251911000111", "POS")
	ctx := context.Background()

	for i := 0; i < 2; i++ {
		got, err := e.svc.Assign(ctx, e.ownerA, e.eventA, s.ID)
		require.NoError(t, err)
		assert.Equal(t, s.ID, got.ID)
	}
	assert.Len(t, e.repo.assigned, 1)

	list, err := e.svc.ListAssigned(ctx, e.ownerA, e.eventA)
	require.NoError(t, err)
	assert.Len(t, list, 1)
}

func TestAssign_Rules(t *testing.T) {
	e := newEnv()
	mine := e.addStaff(e.ownerA, "+251911000111", "POS")
	theirs := e.addStaff(e.ownerB, "+251911000112", "SCANNER")
	ctx := context.Background()

	_, err := e.svc.Assign(ctx, e.ownerA, e.eventB, mine.ID)
	assert.ErrorIs(t, err, evdomain.ErrForbidden, "event of another organizer")

	_, err = e.svc.Assign(ctx, e.ownerA, e.eventA, theirs.ID)
	assert.ErrorIs(t, err, sfdomain.ErrNotFound, "staff of another organizer")

	_, err = e.svc.Assign(ctx, e.ownerA, uuid.New(), mine.ID)
	assert.ErrorIs(t, err, evdomain.ErrNotFound)

	_, err = e.svc.Assign(ctx, uuid.New(), e.eventA, mine.ID)
	assert.ErrorIs(t, err, sfdomain.ErrNoOrganizerProfile)

	_, err = e.svc.SetActive(ctx, e.ownerA, mine.ID, false)
	require.NoError(t, err)
	_, err = e.svc.Assign(ctx, e.ownerA, e.eventA, mine.ID)
	assert.ErrorIs(t, err, sfdomain.ErrStaffInactive)

	_, err = e.svc.SetActive(ctx, e.ownerA, mine.ID, true)
	require.NoError(t, err)
	e.events[e.eventA].Status = evdomain.StatusCancelled
	_, err = e.svc.Assign(ctx, e.ownerA, e.eventA, mine.ID)
	assert.ErrorIs(t, err, sfdomain.ErrEventCancelled)

	assert.Empty(t, e.repo.assigned)
}

func TestUnassign(t *testing.T) {
	e := newEnv()
	s := e.addStaff(e.ownerA, "+251911000111", "SCANNER")
	ctx := context.Background()
	_, err := e.svc.Assign(ctx, e.ownerA, e.eventA, s.ID)
	require.NoError(t, err)

	require.NoError(t, e.svc.Unassign(ctx, e.ownerA, e.eventA, s.ID))
	assert.ErrorIs(t, e.svc.Unassign(ctx, e.ownerA, e.eventA, s.ID), sfdomain.ErrNotAssigned)
	assert.ErrorIs(t, e.svc.Unassign(ctx, e.ownerB, e.eventA, s.ID), evdomain.ErrForbidden)
}

func TestListAssigned_OwnerOnly(t *testing.T) {
	e := newEnv()
	_, err := e.svc.ListAssigned(context.Background(), e.ownerB, e.eventA)
	assert.ErrorIs(t, err, evdomain.ErrForbidden)
}
