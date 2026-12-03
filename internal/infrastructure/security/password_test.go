package security

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPasswordHasher(t *testing.T) {
	h := NewPasswordHasher()

	hash, err := h.Hash("Secret123!")
	require.NoError(t, err)
	require.NotEqual(t, "Secret123!", hash, "password must not be stored in plain text")

	t.Run("correct password matches", func(t *testing.T) {
		require.True(t, h.Compare(hash, "Secret123!"))
	})

	t.Run("wrong password does not match", func(t *testing.T) {
		require.False(t, h.Compare(hash, "WrongPassword"))
	})

	t.Run("same password gives different hashes", func(t *testing.T) {
		hash2, err := h.Hash("Secret123!")
		require.NoError(t, err)
		require.NotEqual(t, hash, hash2, "bcrypt adds a random salt")
	})
}
