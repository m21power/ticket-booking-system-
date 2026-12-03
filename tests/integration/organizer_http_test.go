package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"ticket-booking-system/internal/application/auth"
	orgapp "ticket-booking-system/internal/application/organizer"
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

func newOrganizerApp(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	db := testdb.New(t)
	testdb.Truncate(t, db, "users")

	jwtSvc, err := security.NewJWTService("0123456789abcdef0123456789abcdef", "test-issuer", 15*time.Minute)
	require.NoError(t, err)
	tx := postgres.NewTxManager(db)

	authSvc := auth.NewService(
		repositories.NewUserRepository(db),
		repositories.NewRefreshTokenRepository(db),
		security.NewPasswordHasher(), jwtSvc, services.NewTokenGenerator(), tx, 24*time.Hour,
	)
	orgSvc := orgapp.NewService(repositories.NewOrganizerRepository(db), tx)

	r := gin.New()
	routes.Setup(r, db, routes.Deps{
		Auth:           handlers.NewAuthHandler(authSvc),
		Organizer:      handlers.NewOrganizerHandler(orgSvc),
		AuthMiddleware: middleware.Authenticate(jwtSvc),
	})
	return r, db
}
func orgData(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	return decodeBody(t, w)["data"].(map[string]any)
}

func TestOrganizerHTTP(t *testing.T) {
	r, db := newOrganizerApp(t)
	ctx := context.Background()

	// Admins cannot self-register, so create one directly.
	hash, err := security.NewPasswordHasher().Hash("AdminPass123!")
	require.NoError(t, err)
	adminPhone := "+251911300401"
	require.NoError(t, repositories.NewUserRepository(db).Create(ctx, &user.User{
		FullName: "Admin", Phone: &adminPhone, PasswordHash: hash, Role: user.RoleAdmin, Active: true,
	}))

	w := doJSON(r, "POST", "/api/v1/auth/login",
		map[string]string{"phone": adminPhone, "password": "AdminPass123!"}, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	adminToken, _ := tokensFrom(t, w)
	adminID := orgData(t, w)["user"].(map[string]any)["id"].(string)

	registerAs := func(phone, role string) string {
		w := doJSON(r, "POST", "/api/v1/auth/register", map[string]string{
			"full_name": "User " + phone, "phone": phone, "password": "Secret123!", "role": role,
		}, "")
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		access, _ := tokensFrom(t, w)
		return access
	}
	orgToken := registerAs("+251911300402", "ORGANIZER")
	attendeeToken := registerAs("+251911300403", "")

	profile := map[string]string{
		"name": "Acme Events", "contact_email": "info@acme.et", "contact_phone": "+251911000001",
	}
	var orgID string

	t.Run("authorization on organizer endpoints", func(t *testing.T) {
		require.Equal(t, http.StatusUnauthorized, doJSON(r, "POST", "/api/v1/organizers/me", profile, "").Code)
		require.Equal(t, http.StatusForbidden, doJSON(r, "POST", "/api/v1/organizers/me", profile, attendeeToken).Code)
		require.Equal(t, http.StatusForbidden, doJSON(r, "GET", "/api/v1/admin/organizers", nil, orgToken).Code)
		require.Equal(t, http.StatusForbidden, doJSON(r, "GET", "/api/v1/admin/organizers", nil, attendeeToken).Code)
	})

	t.Run("organizer has no profile yet", func(t *testing.T) {
		require.Equal(t, http.StatusNotFound, doJSON(r, "GET", "/api/v1/organizers/me", nil, orgToken).Code)
	})

	t.Run("create profile starts as PENDING", func(t *testing.T) {
		w := doJSON(r, "POST", "/api/v1/organizers/me", profile, orgToken)
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		d := orgData(t, w)
		require.Equal(t, "PENDING", d["status"])
		require.Equal(t, "Acme Events", d["name"])
		orgID = d["id"].(string)
	})

	t.Run("duplicate profile 409, bad input 422, bad JSON 400", func(t *testing.T) {
		require.Equal(t, http.StatusConflict, doJSON(r, "POST", "/api/v1/organizers/me", profile, orgToken).Code)
		w := doJSON(r, "POST", "/api/v1/organizers/me", map[string]string{"name": ""}, orgToken)
		require.Equal(t, http.StatusUnprocessableEntity, w.Code)
		require.Equal(t, "validation_failed", errorCode(t, w))
		require.Equal(t, http.StatusBadRequest, doJSON(r, "POST", "/api/v1/organizers/me", "{bad", orgToken).Code)
	})

	t.Run("get and update my profile", func(t *testing.T) {
		w := doJSON(r, "GET", "/api/v1/organizers/me", nil, orgToken)
		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, orgID, orgData(t, w)["id"])

		w = doJSON(r, "PUT", "/api/v1/organizers/me", map[string]string{"name": "Acme Events PLC"}, orgToken)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Equal(t, "Acme Events PLC", orgData(t, w)["name"])
		require.Equal(t, "PENDING", orgData(t, w)["status"])
	})

	t.Run("admin list and filters", func(t *testing.T) {
		w := doJSON(r, "GET", "/api/v1/admin/organizers", nil, adminToken)
		require.Equal(t, http.StatusOK, w.Code)
		require.Len(t, orgData(t, w)["items"].([]any), 1)

		w = doJSON(r, "GET", "/api/v1/admin/organizers?status=APPROVED", nil, adminToken)
		require.Equal(t, http.StatusOK, w.Code)
		require.Len(t, orgData(t, w)["items"].([]any), 0)

		require.Equal(t, http.StatusUnprocessableEntity,
			doJSON(r, "GET", "/api/v1/admin/organizers?status=BOGUS", nil, adminToken).Code)
	})

	path := func(action string) string { return "/api/v1/admin/organizers/" + orgID + "/" + action }

	t.Run("reject needs a reason, then blocks approval", func(t *testing.T) {
		require.Equal(t, http.StatusUnprocessableEntity,
			doJSON(r, "POST", path("reject"), map[string]string{"reason": " "}, adminToken).Code)

		w := doJSON(r, "POST", path("reject"), map[string]string{"reason": "documents incomplete"}, adminToken)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Equal(t, "REJECTED", orgData(t, w)["status"])
		require.Equal(t, "documents incomplete", orgData(t, w)["rejection_reason"])

		w = doJSON(r, "POST", path("approve"), nil, adminToken)
		require.Equal(t, http.StatusConflict, w.Code)
		require.Equal(t, "invalid_state", errorCode(t, w))
	})

	t.Run("editing a rejected profile resubmits it", func(t *testing.T) {
		w := doJSON(r, "PUT", "/api/v1/organizers/me", map[string]string{"name": "Acme Events PLC"}, orgToken)
		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, "PENDING", orgData(t, w)["status"])
		require.Nil(t, orgData(t, w)["rejection_reason"])
	})

	t.Run("approve, suspend, reinstate", func(t *testing.T) {
		w := doJSON(r, "POST", path("approve"), nil, adminToken)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Equal(t, "APPROVED", orgData(t, w)["status"])
		require.Equal(t, adminID, orgData(t, w)["approved_by"])

		require.Equal(t, http.StatusConflict, doJSON(r, "POST", path("approve"), nil, adminToken).Code)

		w = doJSON(r, "POST", path("suspend"), nil, adminToken)
		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, "SUSPENDED", orgData(t, w)["status"])

		w = doJSON(r, "POST", path("reinstate"), nil, adminToken)
		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, "APPROVED", orgData(t, w)["status"])

		require.Equal(t, http.StatusConflict, doJSON(r, "POST", path("reinstate"), nil, adminToken).Code)
	})

	t.Run("admin get by id, unknown id, bad id", func(t *testing.T) {
		require.Equal(t, http.StatusOK, doJSON(r, "GET", "/api/v1/admin/organizers/"+orgID, nil, adminToken).Code)
		require.Equal(t, http.StatusNotFound,
			doJSON(r, "POST", "/api/v1/admin/organizers/00000000-0000-0000-0000-000000000000/approve", nil, adminToken).Code)
		require.Equal(t, http.StatusBadRequest,
			doJSON(r, "POST", "/api/v1/admin/organizers/not-a-uuid/approve", nil, adminToken).Code)
	})
}
