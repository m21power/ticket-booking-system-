package integration

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ticket-booking-system/internal/domain/user"
	"ticket-booking-system/internal/infrastructure/persistence/repositories"
	"ticket-booking-system/tests/integration/testdb"
)

func TestRefreshTokenRepository(t *testing.T) {
	db := testdb.New(t)
	testdb.Truncate(t, db, "users") // cascades to refresh_tokens
	ctx := context.Background()

	users := repositories.NewUserRepository(db)
	repo := repositories.NewRefreshTokenRepository(db)

	u := newTestUser("+251911000101")
	require.NoError(t, users.Create(ctx, u))

	newToken := func(hash string) *user.RefreshToken {
		return &user.RefreshToken{
			UserID:    u.ID,
			TokenHash: hash,
			ExpiresAt: time.Now().Add(time.Hour),
		}
	}

	t.Run("create and get by hash", func(t *testing.T) {
		tok := newToken("hash-1")
		require.NoError(t, repo.Create(ctx, tok))

		got, err := repo.GetByHash(ctx, "hash-1")
		require.NoError(t, err)
		require.Equal(t, tok.ID, got.ID)
		require.Equal(t, u.ID, got.UserID)
		require.Nil(t, got.RevokedAt)
	})

	t.Run("unknown hash returns not found", func(t *testing.T) {
		_, err := repo.GetByHash(ctx, "nope")
		require.ErrorIs(t, err, user.ErrRefreshTokenNotFound)
	})

	t.Run("revoke works once, then reports already revoked", func(t *testing.T) {
		tok := newToken("hash-2")
		require.NoError(t, repo.Create(ctx, tok))

		require.NoError(t, repo.Revoke(ctx, tok.ID))
		require.ErrorIs(t, repo.Revoke(ctx, tok.ID), user.ErrRefreshTokenAlreadyRevoked)

		got, err := repo.GetByHash(ctx, "hash-2")
		require.NoError(t, err)
		require.NotNil(t, got.RevokedAt)
	})

	t.Run("revoke all for user", func(t *testing.T) {
		require.NoError(t, repo.Create(ctx, newToken("hash-3")))
		require.NoError(t, repo.Create(ctx, newToken("hash-4")))

		require.NoError(t, repo.RevokeAllForUser(ctx, u.ID))

		for _, h := range []string{"hash-3", "hash-4"} {
			got, err := repo.GetByHash(ctx, h)
			require.NoError(t, err)
			require.NotNil(t, got.RevokedAt, h)
		}
	})
}
