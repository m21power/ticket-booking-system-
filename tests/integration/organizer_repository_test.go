package integration

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	orgapp "ticket-booking-system/internal/application/organizer"
	orgdomain "ticket-booking-system/internal/domain/organizer"
	"ticket-booking-system/internal/domain/user"
	"ticket-booking-system/internal/infrastructure/persistence/postgres"
	"ticket-booking-system/internal/infrastructure/persistence/repositories"
	"ticket-booking-system/tests/integration/testdb"
)

func mkUser(t *testing.T, repo *repositories.UserRepository, phone string, role user.Role) *user.User {
	t.Helper()
	u := newTestUser(phone)
	u.Role = role
	require.NoError(t, repo.Create(context.Background(), u))
	return u
}

func TestOrganizerRepository(t *testing.T) {
	db := testdb.New(t)
	testdb.Truncate(t, db, "users") // cascades to organizers
	ctx := context.Background()
	users := repositories.NewUserRepository(db)
	repo := repositories.NewOrganizerRepository(db)

	owner := mkUser(t, users, "+251911300101", user.RoleOrganizer)
	admin := mkUser(t, users, "+251911300102", user.RoleAdmin)
	desc := "We run concerts"

	o := orgdomain.New(owner.ID, orgdomain.Profile{Name: "Acme", Description: &desc})

	t.Run("create and read back", func(t *testing.T) {
		require.NoError(t, repo.Create(ctx, o))
		require.NotEqual(t, uuid.Nil, o.ID)
		require.False(t, o.CreatedAt.IsZero())

		byID, err := repo.GetByID(ctx, o.ID)
		require.NoError(t, err)
		require.Equal(t, "Acme", byID.Name)
		require.Equal(t, orgdomain.StatusPending, byID.Status)
		require.Equal(t, desc, *byID.Description)

		byOwner, err := repo.GetByOwnerID(ctx, owner.ID)
		require.NoError(t, err)
		require.Equal(t, o.ID, byOwner.ID)
	})

	t.Run("one organizer per owner", func(t *testing.T) {
		err := repo.Create(ctx, orgdomain.New(owner.ID, orgdomain.Profile{Name: "Second"}))
		require.ErrorIs(t, err, orgdomain.ErrAlreadyExists)
	})

	t.Run("not found", func(t *testing.T) {
		_, err := repo.GetByID(ctx, uuid.New())
		require.ErrorIs(t, err, orgdomain.ErrNotFound)
		_, err = repo.GetByOwnerID(ctx, uuid.New())
		require.ErrorIs(t, err, orgdomain.ErrNotFound)
		require.ErrorIs(t, repo.Update(ctx, orgdomain.New(uuid.New(), orgdomain.Profile{Name: "x"})), orgdomain.ErrNotFound)
	})

	t.Run("update persists status, and nil really clears columns", func(t *testing.T) {
		require.NoError(t, o.Approve(admin.ID, time.Now()))
		o.Description = nil
		require.NoError(t, repo.Update(ctx, o))

		got, err := repo.GetByID(ctx, o.ID)
		require.NoError(t, err)
		require.Equal(t, orgdomain.StatusApproved, got.Status)
		require.Equal(t, admin.ID, *got.ApprovedBy)
		require.NotNil(t, got.ApprovedAt)
		require.Nil(t, got.Description)

		// Rejecting again clears approval fields
		got.Status = orgdomain.StatusPending
		require.NoError(t, got.Reject("nope", time.Now()))
		require.NoError(t, repo.Update(ctx, got))
		again, err := repo.GetByID(ctx, o.ID)
		require.NoError(t, err)
		require.Nil(t, again.ApprovedBy)
		require.Equal(t, "nope", *again.RejectionReason)
	})
}

func TestOrganizerRepository_List(t *testing.T) {
	db := testdb.New(t)
	testdb.Truncate(t, db, "users")
	ctx := context.Background()
	users := repositories.NewUserRepository(db)
	repo := repositories.NewOrganizerRepository(db)
	admin := mkUser(t, users, "+251911300200", user.RoleAdmin)

	for i, phone := range []string{"+251911300201", "+251911300202", "+251911300203"} {
		owner := mkUser(t, users, phone, user.RoleOrganizer)
		o := orgdomain.New(owner.ID, orgdomain.Profile{Name: "Org " + phone})
		require.NoError(t, repo.Create(ctx, o))
		if i == 0 {
			require.NoError(t, o.Approve(admin.ID, time.Now()))
			require.NoError(t, repo.Update(ctx, o))
		}
	}

	all, total, err := repo.List(ctx, orgdomain.ListFilter{Limit: 2})
	require.NoError(t, err)
	require.Equal(t, int64(3), total)
	require.Len(t, all, 2, "limit applies to items, not to total")

	approved := orgdomain.StatusApproved
	items, total, err := repo.List(ctx, orgdomain.ListFilter{Status: &approved, Limit: 10})
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Len(t, items, 1)
}

// Five admins approve the same organizer at once: exactly one may win.
func TestOrganizerApprove_Concurrent(t *testing.T) {
	db := testdb.New(t)
	testdb.Truncate(t, db, "users")
	ctx := context.Background()
	users := repositories.NewUserRepository(db)
	svc := orgapp.NewService(repositories.NewOrganizerRepository(db), postgres.NewTxManager(db))

	owner := mkUser(t, users, "+251911300301", user.RoleOrganizer)
	admin := mkUser(t, users, "+251911300302", user.RoleAdmin)
	o, err := svc.Create(ctx, owner.ID, orgapp.ProfileInput{Name: "Acme"})
	require.NoError(t, err)

	errs := make([]error, 5)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = svc.Approve(ctx, o.ID, admin.ID)
		}(i)
	}
	wg.Wait()

	succeeded := 0
	for _, e := range errs {
		if e == nil {
			succeeded++
		} else {
			require.ErrorIs(t, e, orgdomain.ErrInvalidTransition)
		}
	}
	require.Equal(t, 1, succeeded)
}
