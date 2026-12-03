package integration

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"ticket-booking-system/internal/application/auth"
	"ticket-booking-system/internal/delivery/http/handlers"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/delivery/http/routes"
	"ticket-booking-system/internal/domain/user"
	"ticket-booking-system/internal/infrastructure/persistence/postgres"
	"ticket-booking-system/internal/infrastructure/persistence/repositories"
	"ticket-booking-system/internal/infrastructure/security"
	"ticket-booking-system/internal/infrastructure/services"
	"ticket-booking-system/tests/integration/testdb"
)

func newAuthRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)

	db := testdb.New(t)
	testdb.Truncate(t, db, "users")

	jwtSvc, err := security.NewJWTService("0123456789abcdef0123456789abcdef", "test-issuer", 15*time.Minute)
	require.NoError(t, err)

	svc := auth.NewService(
		repositories.NewUserRepository(db),
		repositories.NewRefreshTokenRepository(db),
		security.NewPasswordHasher(),
		jwtSvc,
		services.NewTokenGenerator(),
		postgres.NewTxManager(db),
		24*time.Hour,
	)

	r := gin.New()
	routes.Setup(r, db, routes.Deps{
		Auth:           handlers.NewAuthHandler(svc),
		AuthMiddleware: middleware.Authenticate(jwtSvc),
	})

	// Test-only route to prove role authorization works.
	r.GET("/test/admin-only",
		middleware.Authenticate(jwtSvc),
		middleware.RequireRoles(user.RoleAdmin),
		func(c *gin.Context) { c.Status(http.StatusOK) },
	)
	return r
}

// doJSON sends a request. A string body is sent raw; anything else is JSON-encoded.
func doJSON(r http.Handler, method, path string, body any, token string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	switch b := body.(type) {
	case nil:
	case string:
		buf.WriteString(b)
	default:
		_ = json.NewEncoder(&buf).Encode(b)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func decodeBody(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &m), w.Body.String())
	return m
}

func tokensFrom(t *testing.T, w *httptest.ResponseRecorder) (access, refresh string) {
	t.Helper()
	data := decodeBody(t, w)["data"].(map[string]any)
	tokens := data["tokens"].(map[string]any)
	return tokens["access_token"].(string), tokens["refresh_token"].(string)
}

func errorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	return decodeBody(t, w)["error"].(map[string]any)["code"].(string)
}

func TestAuthHTTP(t *testing.T) {
	r := newAuthRouter(t)

	reg := map[string]string{
		"full_name": "Abel Tesfaye",
		"phone":     "+251911000201",
		"password":  "Secret123!",
	}

	var access, refresh string

	t.Run("register succeeds and never leaks the hash", func(t *testing.T) {
		w := doJSON(r, "POST", "/api/v1/auth/register", reg, "")
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "password")
		access, refresh = tokensFrom(t, w)
		require.NotEmpty(t, access)
		require.NotEmpty(t, refresh)

		data := decodeBody(t, w)["data"].(map[string]any)
		require.Equal(t, "ATTENDEE", data["user"].(map[string]any)["role"])
	})

	t.Run("duplicate phone returns 409", func(t *testing.T) {
		w := doJSON(r, "POST", "/api/v1/auth/register", reg, "")
		require.Equal(t, http.StatusConflict, w.Code)
		require.Equal(t, "already_exists", errorCode(t, w))
	})

	t.Run("validation errors return 422", func(t *testing.T) {
		w := doJSON(r, "POST", "/api/v1/auth/register",
			map[string]string{"full_name": "X", "phone": "abc", "password": "Secret123!"}, "")
		require.Equal(t, http.StatusUnprocessableEntity, w.Code)
		require.Equal(t, "validation_failed", errorCode(t, w))
	})

	t.Run("cannot self-register as admin", func(t *testing.T) {
		w := doJSON(r, "POST", "/api/v1/auth/register", map[string]string{
			"full_name": "Eve", "phone": "+251911000299", "password": "Secret123!", "role": "ADMIN",
		}, "")
		require.Equal(t, http.StatusUnprocessableEntity, w.Code)
	})

	t.Run("malformed JSON returns 400", func(t *testing.T) {
		w := doJSON(r, "POST", "/api/v1/auth/register", "{not json", "")
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("login succeeds", func(t *testing.T) {
		w := doJSON(r, "POST", "/api/v1/auth/login",
			map[string]string{"phone": "+251911000201", "password": "Secret123!"}, "")
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		access, refresh = tokensFrom(t, w)
	})

	t.Run("wrong password returns 401", func(t *testing.T) {
		w := doJSON(r, "POST", "/api/v1/auth/login",
			map[string]string{"phone": "+251911000201", "password": "wrong"}, "")
		require.Equal(t, http.StatusUnauthorized, w.Code)
		require.Equal(t, "invalid_credentials", errorCode(t, w))
	})

	t.Run("me requires a token", func(t *testing.T) {
		require.Equal(t, http.StatusUnauthorized, doJSON(r, "GET", "/api/v1/auth/me", nil, "").Code)
		require.Equal(t, http.StatusUnauthorized, doJSON(r, "GET", "/api/v1/auth/me", nil, "garbage").Code)
	})

	t.Run("me returns the current user", func(t *testing.T) {
		w := doJSON(r, "GET", "/api/v1/auth/me", nil, access)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		data := decodeBody(t, w)["data"].(map[string]any)
		require.Equal(t, "+251911000201", data["phone"])
		require.NotContains(t, w.Body.String(), "password")
	})

	t.Run("role middleware returns 403 for non-admin", func(t *testing.T) {
		w := doJSON(r, "GET", "/test/admin-only", nil, access)
		require.Equal(t, http.StatusForbidden, w.Code)
		require.Equal(t, http.StatusUnauthorized, doJSON(r, "GET", "/test/admin-only", nil, "").Code)
	})

	t.Run("refresh rotates, and replaying the old token kills the family", func(t *testing.T) {
		w := doJSON(r, "POST", "/api/v1/auth/refresh", map[string]string{"refresh_token": refresh}, "")
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		_, newRefresh := tokensFrom(t, w)
		require.NotEqual(t, refresh, newRefresh)

		// Replay the OLD token
		w = doJSON(r, "POST", "/api/v1/auth/refresh", map[string]string{"refresh_token": refresh}, "")
		require.Equal(t, http.StatusUnauthorized, w.Code)
		require.Equal(t, "invalid_refresh_token", errorCode(t, w))

		// The newer token was revoked as a precaution
		w = doJSON(r, "POST", "/api/v1/auth/refresh", map[string]string{"refresh_token": newRefresh}, "")
		require.Equal(t, http.StatusUnauthorized, w.Code)
	})

	t.Run("logout revokes the refresh token", func(t *testing.T) {
		w := doJSON(r, "POST", "/api/v1/auth/login",
			map[string]string{"phone": "+251911000201", "password": "Secret123!"}, "")
		require.Equal(t, http.StatusOK, w.Code)
		_, rt := tokensFrom(t, w)

		w = doJSON(r, "POST", "/api/v1/auth/logout", map[string]string{"refresh_token": rt}, "")
		require.Equal(t, http.StatusNoContent, w.Code)

		w = doJSON(r, "POST", "/api/v1/auth/refresh", map[string]string{"refresh_token": rt}, "")
		require.Equal(t, http.StatusUnauthorized, w.Code)

		// Logout twice is fine
		w = doJSON(r, "POST", "/api/v1/auth/logout", map[string]string{"refresh_token": rt}, "")
		require.Equal(t, http.StatusNoContent, w.Code)
	})
}
