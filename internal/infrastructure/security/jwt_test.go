package security

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"ticket-booking-system/internal/domain/user"
)

const testSecret = "0123456789abcdef0123456789abcdef"

func newSvc(t *testing.T, secret string, ttl time.Duration) *JWTService {
	t.Helper()
	s, err := NewJWTService(secret, "test-issuer", ttl)
	require.NoError(t, err)
	return s
}

func TestJWT_RoundTrip(t *testing.T) {
	s := newSvc(t, testSecret, time.Minute)
	id := uuid.New()

	token, exp, err := s.Generate(id, user.RoleOrganizer)
	require.NoError(t, err)
	require.True(t, exp.After(time.Now()))

	claims, err := s.Parse(token)
	require.NoError(t, err)
	require.Equal(t, id, claims.UserID)
	require.Equal(t, user.RoleOrganizer, claims.Role)
}

func TestJWT_Rejects(t *testing.T) {
	s := newSvc(t, testSecret, time.Minute)
	id := uuid.New()

	t.Run("short secret is refused", func(t *testing.T) {
		_, err := NewJWTService("short", "x", time.Minute)
		require.Error(t, err)
	})

	t.Run("expired token", func(t *testing.T) {
		expired := newSvc(t, testSecret, -time.Minute)
		token, _, _ := expired.Generate(id, user.RoleAttendee)
		_, err := s.Parse(token)
		require.ErrorIs(t, err, ErrInvalidToken)
	})

	t.Run("signed with a different secret", func(t *testing.T) {
		other := newSvc(t, "ffffffffffffffffffffffffffffffff", time.Minute)
		token, _, _ := other.Generate(id, user.RoleAttendee)
		_, err := s.Parse(token)
		require.ErrorIs(t, err, ErrInvalidToken)
	})

	t.Run("tampered payload", func(t *testing.T) {
		token, _, _ := s.Generate(id, user.RoleAttendee)
		parts := strings.Split(token, ".")
		parts[1] = parts[1] + "x"
		_, err := s.Parse(strings.Join(parts, "."))
		require.ErrorIs(t, err, ErrInvalidToken)
	})

	t.Run("alg none is rejected", func(t *testing.T) {
		claims := accessClaims{
			Role: string(user.RoleAdmin),
			RegisteredClaims: jwt.RegisteredClaims{
				Subject:   id.String(),
				Issuer:    "test-issuer",
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
			},
		}
		token, err := jwt.NewWithClaims(jwt.SigningMethodNone, claims).
			SignedString(jwt.UnsafeAllowNoneSignatureType)
		require.NoError(t, err)

		_, err = s.Parse(token)
		require.ErrorIs(t, err, ErrInvalidToken)
	})

	t.Run("garbage", func(t *testing.T) {
		_, err := s.Parse("not-a-token")
		require.ErrorIs(t, err, ErrInvalidToken)
	})
}
