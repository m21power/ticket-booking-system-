package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const validSecret = "0123456789abcdef0123456789abcdef"

func TestLoad(t *testing.T) {
	t.Run("loads defaults and durations", func(t *testing.T) {
		t.Setenv("DB_PASSWORD", "pw")
		t.Setenv("JWT_SECRET", validSecret)
		t.Setenv("ACCESS_TOKEN_TTL", "")
		t.Setenv("REFRESH_TOKEN_TTL", "")

		cfg, err := Load()
		require.NoError(t, err)
		require.Equal(t, 15*time.Minute, cfg.AccessTokenTTL)
		require.Equal(t, 168*time.Hour, cfg.RefreshTokenTTL)
	})

	t.Run("custom durations", func(t *testing.T) {
		t.Setenv("DB_PASSWORD", "pw")
		t.Setenv("JWT_SECRET", validSecret)
		t.Setenv("ACCESS_TOKEN_TTL", "30m")

		cfg, err := Load()
		require.NoError(t, err)
		require.Equal(t, 30*time.Minute, cfg.AccessTokenTTL)
	})

	t.Run("short secret is rejected", func(t *testing.T) {
		t.Setenv("DB_PASSWORD", "pw")
		t.Setenv("JWT_SECRET", "short")
		_, err := Load()
		require.Error(t, err)
	})

	t.Run("invalid duration is rejected", func(t *testing.T) {
		t.Setenv("DB_PASSWORD", "pw")
		t.Setenv("JWT_SECRET", validSecret)
		t.Setenv("ACCESS_TOKEN_TTL", "7d")
		_, err := Load()
		require.Error(t, err)
	})
}
