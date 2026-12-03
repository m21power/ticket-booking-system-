package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"ticket-booking-system/internal/application/auth"
	bookingapp "ticket-booking-system/internal/application/booking"
	checkinapp "ticket-booking-system/internal/application/checkin"
	eventapp "ticket-booking-system/internal/application/event"
	financeapp "ticket-booking-system/internal/application/finance"
	orgapp "ticket-booking-system/internal/application/organizer"
	paymentapp "ticket-booking-system/internal/application/payment"
	posapp "ticket-booking-system/internal/application/pos"
	staffapp "ticket-booking-system/internal/application/staff"
	ticketapp "ticket-booking-system/internal/application/ticket"
	"ticket-booking-system/internal/delivery/http/handlers"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/delivery/http/routes"
	bkdomain "ticket-booking-system/internal/domain/booking"
	"ticket-booking-system/internal/domain/user"
	"ticket-booking-system/internal/infrastructure/persistence/postgres"
	"ticket-booking-system/internal/infrastructure/persistence/repositories"
	"ticket-booking-system/internal/infrastructure/security"
	"ticket-booking-system/internal/infrastructure/services"
	"ticket-booking-system/tests/integration/testdb"
)

// ---------- fixture ----------

type bookingFixture struct {
	r            *gin.Engine
	db           *gorm.DB
	svc          *bookingapp.Service
	adminToken   string
	orgToken     string
	eventID      string
	ticketTypeID string
}

func newBookingApp(t *testing.T) (*gin.Engine, *gorm.DB, *bookingapp.Service) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	db := testdb.New(t)
	testdb.Truncate(t, db, "users") // cascades to organizers, events, ticket_types, bookings

	jwtSvc, err := security.NewJWTService("0123456789abcdef0123456789abcdef", "test-issuer", 15*time.Minute)
	require.NoError(t, err)
	tx := postgres.NewTxManager(db)

	userRepo := repositories.NewUserRepository(db)
	orgRepo := repositories.NewOrganizerRepository(db)
	eventRepo := repositories.NewEventRepository(db)

	authSvc := auth.NewService(
		userRepo, repositories.NewRefreshTokenRepository(db),
		security.NewPasswordHasher(), jwtSvc, services.NewTokenGenerator(), tx, 24*time.Hour,
	)
	orgSvc := orgapp.NewService(orgRepo, tx)
	eventSvc := eventapp.NewService(eventRepo, repositories.NewTicketTypeRepository(db), orgRepo, tx)
	bookingSvc := bookingapp.NewService(
		repositories.NewBookingRepository(db), repositories.NewInventoryRepository(db),
		eventRepo, userRepo, orgRepo, tx,
	)

	accountCipher, err := security.NewAccountCipher("0123456789abcdef0123456789abcdef")
	require.NoError(t, err)
	financeRepo := repositories.NewFinanceRepository(db)
	financeSvc := financeapp.NewService(
		financeRepo, financeRepo, financeRepo, eventRepo, orgRepo, accountCipher, tx,
	)

	ticketRepo := repositories.NewTicketRepository(db)
	qr := services.NewQRGenerator("test-qr-secret")
	paymentSvc := paymentapp.NewService(
		repositories.NewPaymentRepository(db), repositories.NewBookingRepository(db),
		repositories.NewInventoryRepository(db), ticketRepo, qr, tx, financeSvc,
	)
	ticketSvc := ticketapp.NewService(ticketRepo, orgRepo, qr)
	checkinSvc := checkinapp.NewService(
		repositories.NewCheckinRepository(db), repositories.NewStaffRepository(db),
		eventRepo, orgRepo, qr, tx,
	)
	posSvc := posapp.NewService(
		repositories.NewBookingRepository(db), repositories.NewInventoryRepository(db),
		repositories.NewPaymentRepository(db), ticketRepo, repositories.NewStaffRepository(db),
		eventRepo, orgRepo, qr, tx, financeSvc,
	)

	staffSvc := staffapp.NewService(
		repositories.NewStaffRepository(db), userRepo, orgRepo, eventRepo,
		security.NewPasswordHasher(), tx,
	)

	r := gin.New()
	routes.Setup(r, db, routes.Deps{
		Auth:           handlers.NewAuthHandler(authSvc),
		Organizer:      handlers.NewOrganizerHandler(orgSvc),
		Event:          handlers.NewEventHandler(eventSvc),
		Booking:        handlers.NewBookingHandler(bookingSvc),
		Payment:        handlers.NewPaymentHandler(paymentSvc),
		Ticket:         handlers.NewTicketHandler(ticketSvc),
		Staff:          handlers.NewStaffHandler(staffSvc),
		POS:            handlers.NewPOSHandler(posSvc),
		Checkin:        handlers.NewCheckinHandler(checkinSvc),
		Finance:        handlers.NewFinanceHandler(financeSvc),
		AuthMiddleware: middleware.Authenticate(jwtSvc),
	})
	return r, db, bookingSvc
}

func bkRegister(t *testing.T, r *gin.Engine, phone, role string) string {
	t.Helper()
	w := doJSON(r, "POST", "/api/v1/auth/register", map[string]string{
		"full_name": "User " + phone, "phone": phone, "password": "Secret123!", "role": role,
	}, "")
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	access, _ := tokensFrom(t, w)
	return access
}

// seedBookingFixture creates an approved organizer with one PUBLISHED event
// that has a single ticket type of `qty` tickets priced 150.00.
func seedBookingFixture(t *testing.T, qty int) *bookingFixture {
	t.Helper()
	r, db, svc := newBookingApp(t)
	ctx := context.Background()

	hash, err := security.NewPasswordHasher().Hash("AdminPass123!")
	require.NoError(t, err)
	adminPhone := "+251911500001"
	require.NoError(t, repositories.NewUserRepository(db).Create(ctx, &user.User{
		FullName: "Admin", Phone: &adminPhone, PasswordHash: hash, Role: user.RoleAdmin, Active: true,
	}))
	w := doJSON(r, "POST", "/api/v1/auth/login",
		map[string]string{"phone": adminPhone, "password": "AdminPass123!"}, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	adminToken, _ := tokensFrom(t, w)

	orgToken := bkRegister(t, r, "+251911500002", "ORGANIZER")
	w = doJSON(r, "POST", "/api/v1/organizers/me", map[string]string{"name": "Booking Org"}, orgToken)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	orgID := dataOf(t, w)["id"].(string)
	require.Equal(t, http.StatusOK,
		doJSON(r, "POST", "/api/v1/admin/organizers/"+orgID+"/approve", nil, adminToken).Code)

	start := time.Now().Add(48 * time.Hour).UTC()
	w = doJSON(r, "POST", "/api/v1/events", map[string]any{
		"title": "Booking Test Event", "venue": "Hall",
		"starts_at": start.Format(time.RFC3339), "ends_at": start.Add(3 * time.Hour).Format(time.RFC3339),
	}, orgToken)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	eventID := dataOf(t, w)["id"].(string)

	w = doJSON(r, "POST", "/api/v1/events/"+eventID+"/ticket-types", map[string]any{
		"name": "Regular", "price": "150.00", "total_quantity": qty, "max_per_purchase": 10,
	}, orgToken)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	typeID := dataOf(t, w)["id"].(string)

	require.Equal(t, http.StatusOK, doJSON(r, "POST", "/api/v1/events/"+eventID+"/publish", nil, orgToken).Code)

	return &bookingFixture{
		r: r, db: db, svc: svc, adminToken: adminToken, orgToken: orgToken,
		eventID: eventID, ticketTypeID: typeID,
	}
}

func (f *bookingFixture) body(qty int) map[string]any {
	return map[string]any{
		"event_id": f.eventID,
		"items":    []map[string]any{{"ticket_type_id": f.ticketTypeID, "quantity": qty}},
	}
}

type bkStockRow struct {
	ReservedQuantity int
	SoldQuantity     int
}

func (f *bookingFixture) stock(t *testing.T) bkStockRow {
	t.Helper()
	var s bkStockRow
	require.NoError(t, f.db.Raw(
		"SELECT reserved_quantity, sold_quantity FROM ticket_types WHERE id = ?", f.ticketTypeID).Scan(&s).Error)
	return s
}

func (f *bookingFixture) countBookings(t *testing.T, where string, args ...any) int64 {
	t.Helper()
	var n int64
	require.NoError(t, f.db.Table("bookings").Where(where, args...).Count(&n).Error)
	return n
}

// bkPost sends POST /bookings with an optional Idempotency-Key header.
// It never touches *testing.T, so goroutines may call it.
func bkPost(r *gin.Engine, token, key string, body any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bookings", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// ---------- 1. HTTP behaviour ----------

func TestBookingHTTP(t *testing.T) {
	f := seedBookingFixture(t, 10)
	r := f.r
	att1 := bkRegister(t, r, "+251911600001", "")
	att2 := bkRegister(t, r, "+251911600002", "")

	var bookingID string

	t.Run("only attendees can create bookings", func(t *testing.T) {
		require.Equal(t, http.StatusUnauthorized, bkPost(r, "", "", f.body(1)).Code)
		require.Equal(t, http.StatusForbidden, bkPost(r, f.orgToken, "", f.body(1)).Code)
		require.Equal(t, http.StatusForbidden, bkPost(r, f.adminToken, "", f.body(1)).Code)
	})

	t.Run("validation", func(t *testing.T) {
		require.Equal(t, http.StatusBadRequest,
			doJSON(r, "POST", "/api/v1/bookings", "{bad", att1).Code)

		empty := map[string]any{"event_id": f.eventID, "items": []any{}}
		require.Equal(t, http.StatusUnprocessableEntity, bkPost(r, att1, "", empty).Code)
		require.Equal(t, http.StatusUnprocessableEntity, bkPost(r, att1, "", f.body(0)).Code)
		require.Equal(t, http.StatusUnprocessableEntity, bkPost(r, att1, "", f.body(11)).Code, "max_per_purchase is 10")

		dup := f.body(1)
		dup["items"] = []map[string]any{
			{"ticket_type_id": f.ticketTypeID, "quantity": 1},
			{"ticket_type_id": f.ticketTypeID, "quantity": 1},
		}
		require.Equal(t, http.StatusUnprocessableEntity, bkPost(r, att1, "", dup).Code)

		unknownType := f.body(1)
		unknownType["items"] = []map[string]any{{"ticket_type_id": uuid.NewString(), "quantity": 1}}
		require.Equal(t, http.StatusUnprocessableEntity, bkPost(r, att1, "", unknownType).Code)

		unknownEvent := f.body(1)
		unknownEvent["event_id"] = uuid.NewString()
		require.Equal(t, http.StatusNotFound, bkPost(r, att1, "", unknownEvent).Code)

		require.Equal(t, 0, f.stock(t).ReservedQuantity, "failed requests must reserve nothing")
	})

	t.Run("create reserves stock and returns a pending booking", func(t *testing.T) {
		w := bkPost(r, att1, "demo-key-1", f.body(2))
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		d := dataOf(t, w)
		require.Equal(t, "PENDING", d["status"])
		require.Equal(t, "ONLINE", d["channel"])
		require.Equal(t, "300.00", d["total"])
		require.NotNil(t, d["reservation_expires_at"])
		require.Len(t, d["items"].([]any), 1)
		bookingID = d["id"].(string)
		require.Equal(t, 2, f.stock(t).ReservedQuantity)
	})

	t.Run("idempotent replay returns the same booking", func(t *testing.T) {
		w := bkPost(r, att1, "demo-key-1", f.body(2))
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		require.Equal(t, bookingID, dataOf(t, w)["id"])
		require.Equal(t, 2, f.stock(t).ReservedQuantity, "replay must not reserve again")
		require.EqualValues(t, 1, f.countBookings(t, "id = ?", bookingID))
	})

	t.Run("the same key from another user is a separate booking", func(t *testing.T) {
		w := bkPost(r, att2, "demo-key-1", f.body(1))
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		require.NotEqual(t, bookingID, dataOf(t, w)["id"])
		require.Equal(t, 3, f.stock(t).ReservedQuantity)
	})

	t.Run("visibility on retrieve", func(t *testing.T) {
		path := "/api/v1/bookings/" + bookingID
		require.Equal(t, http.StatusOK, doJSON(r, "GET", path, nil, att1).Code)
		require.Equal(t, http.StatusNotFound, doJSON(r, "GET", path, nil, att2).Code)
		require.Equal(t, http.StatusOK, doJSON(r, "GET", path, nil, f.orgToken).Code)
		require.Equal(t, http.StatusOK, doJSON(r, "GET", path, nil, f.adminToken).Code)
		require.Equal(t, http.StatusUnauthorized, doJSON(r, "GET", path, nil, "").Code)
		require.Equal(t, http.StatusBadRequest, doJSON(r, "GET", "/api/v1/bookings/not-a-uuid", nil, att1).Code)
		require.Equal(t, http.StatusNotFound,
			doJSON(r, "GET", "/api/v1/bookings/"+uuid.NewString(), nil, att1).Code)
	})

	t.Run("list shows what each role may see", func(t *testing.T) {
		count := func(token, query string) int {
			w := doJSON(r, "GET", "/api/v1/bookings"+query, nil, token)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			return len(dataOf(t, w)["items"].([]any))
		}
		require.Equal(t, 1, count(att1, ""))
		require.Equal(t, 1, count(att2, ""))
		require.Equal(t, 2, count(f.orgToken, ""))
		require.Equal(t, 2, count(f.adminToken, ""))
		require.Equal(t, 2, count(f.adminToken, "?status=pending"))
		require.Equal(t, 0, count(f.adminToken, "?status=CANCELLED"))
		require.Equal(t, 2, count(f.adminToken, "?event_id="+f.eventID))

		require.Equal(t, http.StatusUnprocessableEntity,
			doJSON(r, "GET", "/api/v1/bookings?status=bogus", nil, att1).Code)
		require.Equal(t, http.StatusBadRequest,
			doJSON(r, "GET", "/api/v1/bookings?event_id=nope", nil, att1).Code)
		require.Equal(t, http.StatusUnauthorized, doJSON(r, "GET", "/api/v1/bookings", nil, "").Code)
	})

	t.Run("cancel releases stock exactly once", func(t *testing.T) {
		path := "/api/v1/bookings/" + bookingID + "/cancel"
		require.Equal(t, http.StatusNotFound, doJSON(r, "POST", path, nil, att2).Code, "not the owner")
		require.Equal(t, http.StatusForbidden, doJSON(r, "POST", path, nil, f.orgToken).Code)

		w := doJSON(r, "POST", path, nil, att1)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Equal(t, "CANCELLED", dataOf(t, w)["status"])
		require.Equal(t, 1, f.stock(t).ReservedQuantity, "only att2's single ticket is still held")

		w = doJSON(r, "POST", path, nil, att1)
		require.Equal(t, http.StatusConflict, w.Code)
		require.Equal(t, "invalid_state", errorCode(t, w))
		require.Equal(t, 1, f.stock(t).ReservedQuantity, "second cancel must not release again")
	})

	t.Run("a cancelled event cannot be booked", func(t *testing.T) {
		require.Equal(t, http.StatusOK,
			doJSON(r, "POST", "/api/v1/events/"+f.eventID+"/cancel", nil, f.orgToken).Code)
		w := bkPost(r, att1, "", f.body(1))
		require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
		require.Equal(t, "not_on_sale", errorCode(t, w))
	})
}

// ---------- 2. overselling ----------

func TestBooking_NoOversell(t *testing.T) {
	const (
		stock  = 10
		buyers = 50
	)
	f := seedBookingFixture(t, stock)

	tokens := make([]string, buyers)
	for i := range tokens {
		tokens[i] = bkRegister(t, f.r, fmt.Sprintf("+2519117%05d", i), "")
	}

	results := make([]*httptest.ResponseRecorder, buyers)
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for i := 0; i < buyers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-gate // release every goroutine at the same moment
			results[i] = bkPost(f.r, tokens[i], "", f.body(1))
		}(i)
	}
	close(gate)
	wg.Wait()

	created, soldOut := 0, 0
	for i, w := range results {
		switch w.Code {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
			require.Equal(t, "insufficient_stock", errorCode(t, w), "buyer %d", i)
			soldOut++
		default:
			t.Fatalf("buyer %d: unexpected status %d: %s", i, w.Code, w.Body.String())
		}
	}
	require.Equal(t, stock, created, "exactly the available tickets are sold")
	require.Equal(t, buyers-stock, soldOut)

	s := f.stock(t)
	require.Equal(t, stock, s.ReservedQuantity)
	require.Equal(t, 0, s.SoldQuantity)
	require.EqualValues(t, stock, f.countBookings(t, "status = ?", "PENDING"))
	require.EqualValues(t, stock, f.countBookings(t, "1 = 1"), "rejected requests leave no booking rows")
}

// ---------- 3. idempotency race ----------

func TestBooking_IdempotencyRace(t *testing.T) {
	const parallel = 20
	f := seedBookingFixture(t, 10)
	token := bkRegister(t, f.r, "+251911600001", "")

	results := make([]*httptest.ResponseRecorder, parallel)
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for i := 0; i < parallel; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-gate
			results[i] = bkPost(f.r, token, "same-key", f.body(2))
		}(i)
	}
	close(gate)
	wg.Wait()

	var firstID string
	for i, w := range results {
		require.Equal(t, http.StatusCreated, w.Code, "request %d: %s", i, w.Body.String())
		id := dataOf(t, w)["id"].(string)
		if firstID == "" {
			firstID = id
		}
		require.Equal(t, firstID, id, "request %d must return the winner's booking", i)
	}
	require.EqualValues(t, 1, f.countBookings(t, "1 = 1"), "one key means one booking")
	require.Equal(t, 2, f.stock(t).ReservedQuantity, "stock is reserved once, not %d times", parallel)
}

// ---------- 4. cancel vs expiry race ----------

func TestBooking_CancelAndExpiryRace(t *testing.T) {
	f := seedBookingFixture(t, 10)
	token := bkRegister(t, f.r, "+251911600001", "")

	w := bkPost(f.r, token, "", f.body(3))
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	bookingID := uuid.MustParse(dataOf(t, w)["id"].(string))
	attendeeID := uuid.MustParse(dataOf(t, w)["attendee_id"].(string))
	require.Equal(t, 3, f.stock(t).ReservedQuantity)

	// Make the reservation overdue so the expiry worker also wants it.
	require.NoError(t, f.db.Exec(
		"UPDATE bookings SET reservation_expires_at = ? WHERE id = ?",
		time.Now().Add(-time.Minute), bookingID).Error)

	actor := bookingapp.Actor{UserID: attendeeID, Role: user.RoleAttendee}
	ctx := context.Background()

	var (
		cancelled, expired int64
		mu                 sync.Mutex
		unexpected         []error
		wg                 sync.WaitGroup
	)
	gate := make(chan struct{})
	for i := 0; i < 10; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-gate
			_, err := f.svc.Cancel(ctx, actor, bookingID)
			switch {
			case err == nil:
				atomic.AddInt64(&cancelled, 1)
			case errors.Is(err, bkdomain.ErrInvalidTransition):
				// lost the race: expected
			default:
				mu.Lock()
				unexpected = append(unexpected, err)
				mu.Unlock()
			}
		}()
		go func() {
			defer wg.Done()
			<-gate
			n, err := f.svc.ExpireDue(ctx, 100)
			if err != nil {
				mu.Lock()
				unexpected = append(unexpected, err)
				mu.Unlock()
			}
			atomic.AddInt64(&expired, int64(n))
		}()
	}
	close(gate)
	wg.Wait()

	require.Empty(t, unexpected)
	require.EqualValues(t, 1, cancelled+expired, "exactly one actor may finish the booking")
	require.Equal(t, 0, f.stock(t).ReservedQuantity, "stock released exactly once")

	var status string
	require.NoError(t, f.db.Raw("SELECT status FROM bookings WHERE id = ?", bookingID).Scan(&status).Error)
	if cancelled == 1 {
		require.Equal(t, "CANCELLED", status)
	} else {
		require.Equal(t, "EXPIRED", status)
	}
}
