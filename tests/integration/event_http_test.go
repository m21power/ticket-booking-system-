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
	eventapp "ticket-booking-system/internal/application/event"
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

func newEventApp(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	db := testdb.New(t)
	testdb.Truncate(t, db, "users") // cascades to organizers, events, ticket_types

	jwtSvc, err := security.NewJWTService("0123456789abcdef0123456789abcdef", "test-issuer", 15*time.Minute)
	require.NoError(t, err)
	tx := postgres.NewTxManager(db)

	authSvc := auth.NewService(
		repositories.NewUserRepository(db),
		repositories.NewRefreshTokenRepository(db),
		security.NewPasswordHasher(), jwtSvc, services.NewTokenGenerator(), tx, 24*time.Hour,
	)
	orgRepo := repositories.NewOrganizerRepository(db)
	orgSvc := orgapp.NewService(orgRepo, tx)
	eventSvc := eventapp.NewService(
		repositories.NewEventRepository(db),
		repositories.NewTicketTypeRepository(db),
		orgRepo, tx,
	)

	r := gin.New()
	routes.Setup(r, db, routes.Deps{
		Auth:           handlers.NewAuthHandler(authSvc),
		Organizer:      handlers.NewOrganizerHandler(orgSvc),
		Event:          handlers.NewEventHandler(eventSvc),
		AuthMiddleware: middleware.Authenticate(jwtSvc),
	})
	return r, db
}

func dataOf(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	return decodeBody(t, w)["data"].(map[string]any)
}

func TestEventHTTP(t *testing.T) {
	r, db := newEventApp(t)
	ctx := context.Background()

	// ----- setup: one admin, two organizers, one attendee -----
	hash, err := security.NewPasswordHasher().Hash("AdminPass123!")
	require.NoError(t, err)
	adminPhone := "+251911400001"
	require.NoError(t, repositories.NewUserRepository(db).Create(ctx, &user.User{
		FullName: "Admin", Phone: &adminPhone, PasswordHash: hash, Role: user.RoleAdmin, Active: true,
	}))
	w := doJSON(r, "POST", "/api/v1/auth/login",
		map[string]string{"phone": adminPhone, "password": "AdminPass123!"}, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	adminToken, _ := tokensFrom(t, w)

	registerAs := func(phone, role string) string {
		w := doJSON(r, "POST", "/api/v1/auth/register", map[string]string{
			"full_name": "User " + phone, "phone": phone, "password": "Secret123!", "role": role,
		}, "")
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		access, _ := tokensFrom(t, w)
		return access
	}
	org1Token := registerAs("+251911400002", "ORGANIZER")
	org2Token := registerAs("+251911400003", "ORGANIZER")
	attendeeToken := registerAs("+251911400004", "")

	w = doJSON(r, "POST", "/api/v1/organizers/me", map[string]string{"name": "Acme Events"}, org1Token)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	org1ID := dataOf(t, w)["id"].(string)

	start := time.Now().Add(48 * time.Hour).UTC()
	end := start.Add(3 * time.Hour)
	eventBody := func(title string) map[string]any {
		return map[string]any{
			"title": title, "venue": "Millennium Hall",
			"starts_at": start.Format(time.RFC3339), "ends_at": end.Format(time.RFC3339),
		}
	}

	var eventID, draftID string

	t.Run("only organizers with a profile can create events", func(t *testing.T) {
		require.Equal(t, http.StatusUnauthorized, doJSON(r, "POST", "/api/v1/events", eventBody("x"), "").Code)
		require.Equal(t, http.StatusForbidden, doJSON(r, "POST", "/api/v1/events", eventBody("x"), attendeeToken).Code)

		w := doJSON(r, "POST", "/api/v1/events", eventBody("x"), org2Token) // no profile yet
		require.Equal(t, http.StatusForbidden, w.Code)
		require.Equal(t, "organizer_profile_required", errorCode(t, w))
	})

	t.Run("create validates input and starts as DRAFT", func(t *testing.T) {
		bad := eventBody("Bad dates")
		bad["ends_at"] = start.Add(-time.Hour).Format(time.RFC3339)
		require.Equal(t, http.StatusUnprocessableEntity, doJSON(r, "POST", "/api/v1/events", bad, org1Token).Code)
		require.Equal(t, http.StatusUnprocessableEntity, doJSON(r, "POST", "/api/v1/events", eventBody(" "), org1Token).Code)
		require.Equal(t, http.StatusBadRequest, doJSON(r, "POST", "/api/v1/events", "{bad", org1Token).Code)

		w := doJSON(r, "POST", "/api/v1/events", eventBody("Addis Music Night"), org1Token)
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		require.Equal(t, "DRAFT", dataOf(t, w)["status"])
		eventID = dataOf(t, w)["id"].(string)
	})

	t.Run("patch changes only the given fields", func(t *testing.T) {
		w := doJSON(r, "PATCH", "/api/v1/events/"+eventID, map[string]any{"title": "Addis Jazz Night"}, org1Token)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Equal(t, "Addis Jazz Night", dataOf(t, w)["title"])
		require.Equal(t, "Millennium Hall", dataOf(t, w)["venue"])

		w = doJSON(r, "PATCH", "/api/v1/events/"+eventID,
			map[string]any{"ends_at": start.Add(-time.Hour).Format(time.RFC3339)}, org1Token)
		require.Equal(t, http.StatusUnprocessableEntity, w.Code)
	})

	t.Run("another organizer cannot modify the event", func(t *testing.T) {
		require.Equal(t, http.StatusCreated,
			doJSON(r, "POST", "/api/v1/organizers/me", map[string]string{"name": "Other Org"}, org2Token).Code)

		require.Equal(t, http.StatusForbidden,
			doJSON(r, "PATCH", "/api/v1/events/"+eventID, map[string]any{"title": "Hijacked"}, org2Token).Code)
		require.Equal(t, http.StatusForbidden, doJSON(r, "POST", "/api/v1/events/"+eventID+"/publish", nil, org2Token).Code)
		require.Equal(t, http.StatusForbidden, doJSON(r, "POST", "/api/v1/events/"+eventID+"/cancel", nil, org2Token).Code)
		require.Equal(t, http.StatusForbidden,
			doJSON(r, "POST", "/api/v1/events/"+eventID+"/ticket-types",
				map[string]any{"name": "VIP", "price": "10.00", "total_quantity": 5}, org2Token).Code)
	})

	t.Run("publishing needs an approved organizer and a ticket type", func(t *testing.T) {
		w := doJSON(r, "POST", "/api/v1/events/"+eventID+"/publish", nil, org1Token)
		require.Equal(t, http.StatusForbidden, w.Code)
		require.Equal(t, "organizer_not_approved", errorCode(t, w))

		require.Equal(t, http.StatusOK,
			doJSON(r, "POST", "/api/v1/admin/organizers/"+org1ID+"/approve", nil, adminToken).Code)

		w = doJSON(r, "POST", "/api/v1/events/"+eventID+"/publish", nil, org1Token)
		require.Equal(t, http.StatusUnprocessableEntity, w.Code, "no ticket types yet")

		tt := map[string]any{"name": "Regular", "price": "150.00", "total_quantity": 100}
		require.Equal(t, http.StatusForbidden,
			doJSON(r, "POST", "/api/v1/events/"+eventID+"/ticket-types", tt, attendeeToken).Code)
		require.Equal(t, http.StatusUnprocessableEntity,
			doJSON(r, "POST", "/api/v1/events/"+eventID+"/ticket-types",
				map[string]any{"name": "Bad", "price": "-5", "total_quantity": 10}, org1Token).Code)
		require.Equal(t, http.StatusUnprocessableEntity,
			doJSON(r, "POST", "/api/v1/events/"+eventID+"/ticket-types",
				map[string]any{"name": "NoPrice", "total_quantity": 10}, org1Token).Code)

		w = doJSON(r, "POST", "/api/v1/events/"+eventID+"/ticket-types", tt, org1Token)
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		require.Equal(t, "150.00", dataOf(t, w)["price"])
		require.Equal(t, float64(100), dataOf(t, w)["available"])

		w = doJSON(r, "POST", "/api/v1/events/"+eventID+"/publish", nil, org1Token)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Equal(t, "PUBLISHED", dataOf(t, w)["status"])

		w = doJSON(r, "POST", "/api/v1/events/"+eventID+"/publish", nil, org1Token)
		require.Equal(t, http.StatusConflict, w.Code, "cannot publish twice")
	})

	t.Run("the list shows published events only", func(t *testing.T) {
		w := doJSON(r, "POST", "/api/v1/events", eventBody("Secret draft"), org1Token)
		require.Equal(t, http.StatusCreated, w.Code)
		draftID = dataOf(t, w)["id"].(string)

		require.Equal(t, http.StatusUnauthorized, doJSON(r, "GET", "/api/v1/events", nil, "").Code)

		w = doJSON(r, "GET", "/api/v1/events", nil, attendeeToken)
		require.Equal(t, http.StatusOK, w.Code)
		items := dataOf(t, w)["items"].([]any)
		require.Len(t, items, 1)
		require.Equal(t, eventID, items[0].(map[string]any)["id"])
	})

	t.Run("drafts are visible only to their owner and admins", func(t *testing.T) {
		require.Equal(t, http.StatusOK, doJSON(r, "GET", "/api/v1/events/"+eventID, nil, attendeeToken).Code)
		require.Equal(t, http.StatusNotFound, doJSON(r, "GET", "/api/v1/events/"+draftID, nil, attendeeToken).Code)
		require.Equal(t, http.StatusNotFound, doJSON(r, "GET", "/api/v1/events/"+draftID, nil, org2Token).Code)
		require.Equal(t, http.StatusOK, doJSON(r, "GET", "/api/v1/events/"+draftID, nil, org1Token).Code)
		require.Equal(t, http.StatusOK, doJSON(r, "GET", "/api/v1/events/"+draftID, nil, adminToken).Code)
		require.Equal(t, http.StatusBadRequest, doJSON(r, "GET", "/api/v1/events/not-a-uuid", nil, org1Token).Code)
	})

	t.Run("attendees can list ticket types of a published event", func(t *testing.T) {
		w := doJSON(r, "GET", "/api/v1/events/"+eventID+"/ticket-types", nil, attendeeToken)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		items := dataOf(t, w)["items"].([]any)
		require.Len(t, items, 1)
		require.Equal(t, "Regular", items[0].(map[string]any)["name"])

		require.Equal(t, http.StatusNotFound,
			doJSON(r, "GET", "/api/v1/events/"+draftID+"/ticket-types", nil, attendeeToken).Code)
	})

	t.Run("cancel", func(t *testing.T) {
		w := doJSON(r, "POST", "/api/v1/events/"+eventID+"/cancel", nil, org1Token)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Equal(t, "CANCELLED", dataOf(t, w)["status"])

		require.Equal(t, http.StatusConflict, doJSON(r, "POST", "/api/v1/events/"+eventID+"/cancel", nil, org1Token).Code)
		require.Equal(t, http.StatusConflict,
			doJSON(r, "PATCH", "/api/v1/events/"+eventID, map[string]any{"title": "Late edit"}, org1Token).Code)

		w = doJSON(r, "GET", "/api/v1/events", nil, attendeeToken)
		require.Len(t, dataOf(t, w)["items"].([]any), 0)

		w = doJSON(r, "GET", "/api/v1/events/"+eventID, nil, attendeeToken)
		require.Equal(t, http.StatusOK, w.Code, "cancelled events stay visible to attendees")
		require.Equal(t, "CANCELLED", dataOf(t, w)["status"])
	})
}
