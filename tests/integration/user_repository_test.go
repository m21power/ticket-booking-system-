package integration

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"ticket-booking-system/internal/domain/user"
	"ticket-booking-system/internal/infrastructure/persistence/repositories"
	"ticket-booking-system/tests/integration/testdb"
)

func newTestUser(phone string) *user.User {
	return &user.User{
		FullName:     "Test User",
		Phone:        &phone,
		PasswordHash: "hash",
		Role:         user.RoleAttendee,
		Active:       true,
	}
}

func TestUserRepository(t *testing.T) {
	db := testdb.New(t)
	testdb.Truncate(t, db, "users")
	repo := repositories.NewUserRepository(db)
	ctx := context.Background()

	t.Run("create and get by phone", func(t *testing.T) {
		u := newTestUser("+251911000001")
		require.NoError(t, repo.Create(ctx, u))
		require.NotEmpty(t, u.ID)
		require.False(t, u.CreatedAt.IsZero())

		got, err := repo.GetByPhone(ctx, "+251911000001")
		require.NoError(t, err)
		require.Equal(t, u.ID, got.ID)
		require.Equal(t, user.RoleAttendee, got.Role)
	})

	t.Run("get by id", func(t *testing.T) {
		u := newTestUser("+251911000002")
		require.NoError(t, repo.Create(ctx, u))

		got, err := repo.GetByID(ctx, u.ID)
		require.NoError(t, err)
		require.Equal(t, "+251911000002", *got.Phone)
	})

	t.Run("duplicate phone returns ErrAlreadyExists", func(t *testing.T) {
		require.NoError(t, repo.Create(ctx, newTestUser("+251911000003")))
		err := repo.Create(ctx, newTestUser("+251911000003"))
		require.ErrorIs(t, err, user.ErrAlreadyExists)
	})

	t.Run("unknown phone returns ErrNotFound", func(t *testing.T) {
		_, err := repo.GetByPhone(ctx, "+251900000000")
		require.ErrorIs(t, err, user.ErrNotFound)
	})
}
