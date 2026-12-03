package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	bookingapp "ticket-booking-system/internal/application/booking"
	"ticket-booking-system/internal/domain/user"
)

func payInitiate(r *gin.Engine, token, bookingID string) *httptest.ResponseRecorder {
	return doJSON(r, "POST", "/api/v1/bookings/"+bookingID+"/payments", nil, token)
}

func paySimulate(r *gin.Engine, token, paymentID, result string) *httptest.ResponseRecorder {
	return doJSON(r, "POST", "/api/v1/payments/"+paymentID+"/simulate", map[string]string{"result": result}, token)
}

func (f *bookingFixture) countTickets(t *testing.T) int64 {
	t.Helper()
	var n int64
	require.NoError(t, f.db.Table("tickets").Count(&n).Error)
	return n
}

func (f *bookingFixture) statusOf(t *testing.T, table, id string) string {
	t.Helper()
	var s string
	require.NoError(t, f.db.Raw("SELECT status FROM "+table+" WHERE id = ?", id).Scan(&s).Error)
	return s
}

// ---------- 1. full HTTP flow ----------

func TestPaymentHTTP(t *testing.T) {
	f := seedBookingFixture(t, 10)
	r := f.r
	att := bkRegister(t, r, "+251911700001", "")
	other := bkRegister(t, r, "+251911700002", "")

	newBooking := func(qty int) string {
		w := bkPost(r, att, "", f.body(qty))
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		return dataOf(t, w)["id"].(string)
	}
	ticketsOf := func(token string) []any {
		w := doJSON(r, "GET", "/api/v1/tickets", nil, token)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		return dataOf(t, w)["items"].([]any)
	}

	bookingID := newBooking(2)
	var payID string

	t.Run("initiate: roles and ownership", func(t *testing.T) {
		require.Equal(t, http.StatusUnauthorized, payInitiate(r, "", bookingID).Code)
		require.Equal(t, http.StatusForbidden, payInitiate(r, f.orgToken, bookingID).Code)
		require.Equal(t, http.StatusNotFound, payInitiate(r, other, bookingID).Code)
		require.Equal(t, http.StatusBadRequest, payInitiate(r, att, "not-a-uuid").Code)
		require.Equal(t, http.StatusNotFound, payInitiate(r, att, uuid.NewString()).Code)
	})

	t.Run("initiate creates one pending payment per booking", func(t *testing.T) {
		w := payInitiate(r, att, bookingID)
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		d := dataOf(t, w)
		require.Equal(t, "PENDING", d["status"])
		require.Equal(t, "SIMULATED_ONLINE", d["method"])
		require.Equal(t, "300.00", d["amount"])
		payID = d["id"].(string)

		w = payInitiate(r, att, bookingID)
		require.Equal(t, http.StatusCreated, w.Code)
		require.Equal(t, payID, dataOf(t, w)["id"], "same pending payment is returned")
	})

	t.Run("simulate: validation and access", func(t *testing.T) {
		path := "/api/v1/payments/" + payID + "/simulate"
		require.Equal(t, http.StatusUnauthorized, paySimulate(r, "", payID, "SUCCESS").Code)
		require.Equal(t, http.StatusBadRequest, doJSON(r, "POST", path, "{bad", att).Code)
		require.Equal(t, http.StatusUnprocessableEntity, paySimulate(r, att, payID, "MAYBE").Code)
		require.Equal(t, http.StatusNotFound, paySimulate(r, other, payID, "SUCCESS").Code)
		require.Equal(t, http.StatusForbidden, paySimulate(r, f.orgToken, payID, "SUCCESS").Code)
		require.Equal(t, http.StatusBadRequest, paySimulate(r, att, "not-a-uuid", "SUCCESS").Code)
		require.Equal(t, http.StatusNotFound, paySimulate(r, att, uuid.NewString(), "SUCCESS").Code)
		require.EqualValues(t, 0, f.countTickets(t))
	})

	t.Run("a failed payment keeps the booking pending and allows a retry", func(t *testing.T) {
		w := paySimulate(r, att, payID, "FAILED")
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Equal(t, "FAILED", dataOf(t, w)["status"])
		require.NotNil(t, dataOf(t, w)["failure_reason"])

		require.Equal(t, "PENDING", f.statusOf(t, "bookings", bookingID))
		require.Equal(t, 2, f.stock(t).ReservedQuantity)
		require.EqualValues(t, 0, f.countTickets(t))

		w = paySimulate(r, att, payID, "SUCCESS")
		require.Equal(t, http.StatusConflict, w.Code)
		require.Equal(t, "payment_already_completed", errorCode(t, w))

		w = payInitiate(r, att, bookingID)
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		require.NotEqual(t, payID, dataOf(t, w)["id"])
		payID = dataOf(t, w)["id"].(string)
	})

	t.Run("a successful payment confirms the booking and issues tickets", func(t *testing.T) {
		w := paySimulate(r, att, payID, "SUCCESS")
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		d := dataOf(t, w)
		require.Equal(t, "SUCCESS", d["status"])
		require.NotNil(t, d["transaction_reference"])
		require.NotNil(t, d["paid_at"])

		require.Equal(t, "CONFIRMED", f.statusOf(t, "bookings", bookingID))
		s := f.stock(t)
		require.Equal(t, 0, s.ReservedQuantity)
		require.Equal(t, 2, s.SoldQuantity)
		require.EqualValues(t, 2, f.countTickets(t))
	})

	t.Run("tickets: the owner gets QR tokens, others do not", func(t *testing.T) {
		mine := ticketsOf(att)
		require.Len(t, mine, 2)
		seen := map[string]bool{}
		for _, it := range mine {
			m := it.(map[string]any)
			require.Equal(t, "ACTIVE", m["status"])
			require.Equal(t, bookingID, m["booking_id"])
			require.Equal(t, f.eventID, m["event_id"])
			require.NotEmpty(t, m["ticket_number"])
			require.NotEmpty(t, m["qr_token"])
			seen[m["qr_token"].(string)] = true
		}
		require.Len(t, seen, 2, "each ticket has its own QR token")

		// the token is stable between calls
		again := ticketsOf(att)
		for i := range mine {
			require.Equal(t, mine[i].(map[string]any)["qr_token"], again[i].(map[string]any)["qr_token"])
		}

		require.Len(t, ticketsOf(other), 0)
		for _, token := range []string{f.orgToken, f.adminToken} {
			items := ticketsOf(token)
			require.Len(t, items, 2)
			require.Nil(t, items[0].(map[string]any)["qr_token"], "organizer and admin never see the QR token")
		}

		require.Equal(t, http.StatusUnauthorized, doJSON(r, "GET", "/api/v1/tickets", nil, "").Code)
		require.Equal(t, http.StatusUnprocessableEntity, doJSON(r, "GET", "/api/v1/tickets?status=bogus", nil, att).Code)
		require.Equal(t, http.StatusBadRequest, doJSON(r, "GET", "/api/v1/tickets?booking_id=nope", nil, att).Code)
		require.Len(t, ticketsOf(att), 2)
	})

	t.Run("a duplicate callback changes nothing", func(t *testing.T) {
		w := paySimulate(r, att, payID, "SUCCESS")
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Equal(t, "SUCCESS", dataOf(t, w)["status"])
		require.EqualValues(t, 2, f.countTickets(t), "no extra tickets")
		require.Equal(t, 2, f.stock(t).SoldQuantity, "stock committed once")

		w = paySimulate(r, att, payID, "FAILED")
		require.Equal(t, http.StatusConflict, w.Code)
		require.Equal(t, "payment_already_completed", errorCode(t, w))
		require.Equal(t, "SUCCESS", f.statusOf(t, "payments", payID))
	})

	t.Run("a confirmed booking can no longer be paid or cancelled", func(t *testing.T) {
		w := payInitiate(r, att, bookingID)
		require.Equal(t, http.StatusConflict, w.Code)
		require.Equal(t, "booking_not_payable", errorCode(t, w))

		require.Equal(t, http.StatusConflict,
			doJSON(r, "POST", "/api/v1/bookings/"+bookingID+"/cancel", nil, att).Code)
		require.Equal(t, 2, f.stock(t).SoldQuantity)
	})

	t.Run("payment after the reservation expired is rejected and rolled back", func(t *testing.T) {
		id := newBooking(3)
		w := payInitiate(r, att, id)
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		pid := dataOf(t, w)["id"].(string)

		require.NoError(t, f.db.Exec(
			"UPDATE bookings SET reservation_expires_at = ? WHERE id = ?",
			time.Now().Add(-time.Minute), id).Error)

		w = paySimulate(r, att, pid, "SUCCESS")
		require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
		require.Equal(t, "booking_not_payable", errorCode(t, w))

		require.Equal(t, "PENDING", f.statusOf(t, "payments", pid), "payment update rolled back")
		require.Equal(t, "PENDING", f.statusOf(t, "bookings", id))
		require.EqualValues(t, 2, f.countTickets(t), "no new tickets")
		require.Equal(t, 3, f.stock(t).ReservedQuantity)

		n, err := f.svc.ExpireDue(context.Background(), 100)
		require.NoError(t, err)
		require.Equal(t, 1, n)
		require.Equal(t, 0, f.stock(t).ReservedQuantity)
		require.Equal(t, 2, f.stock(t).SoldQuantity)
	})
}

// ---------- 2. duplicate callbacks racing ----------

func TestPayment_ConcurrentCallbacksIssueTicketsOnce(t *testing.T) {
	const callbacks = 20
	f := seedBookingFixture(t, 10)
	att := bkRegister(t, f.r, "+251911700001", "")

	w := bkPost(f.r, att, "", f.body(3))
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	bookingID := dataOf(t, w)["id"].(string)
	w = payInitiate(f.r, att, bookingID)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	payID := dataOf(t, w)["id"].(string)

	results := make([]*httptest.ResponseRecorder, callbacks)
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for i := 0; i < callbacks; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-gate
			results[i] = paySimulate(f.r, att, payID, "SUCCESS")
		}(i)
	}
	close(gate)
	wg.Wait()

	for i, w := range results {
		require.Equal(t, http.StatusOK, w.Code, "callback %d: %s", i, w.Body.String())
	}
	require.EqualValues(t, 3, f.countTickets(t), "tickets are issued exactly once")
	s := f.stock(t)
	require.Equal(t, 3, s.SoldQuantity)
	require.Equal(t, 0, s.ReservedQuantity)
	require.Equal(t, "CONFIRMED", f.statusOf(t, "bookings", bookingID))
	require.Equal(t, "SUCCESS", f.statusOf(t, "payments", payID))
}

// ---------- 3. payment racing against cancel ----------

func TestPayment_PayVersusCancelRace(t *testing.T) {
	const pairs = 10
	f := seedBookingFixture(t, 10)
	att := bkRegister(t, f.r, "+251911700001", "")

	w := bkPost(f.r, att, "", f.body(3))
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	bookingID := dataOf(t, w)["id"].(string)
	actor := bookingapp.Actor{UserID: uuid.MustParse(dataOf(t, w)["attendee_id"].(string)), Role: user.RoleAttendee}
	w = payInitiate(f.r, att, bookingID)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	payID := dataOf(t, w)["id"].(string)

	payCodes := make([]int, pairs)
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for i := 0; i < pairs; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			<-gate
			payCodes[i] = paySimulate(f.r, att, payID, "SUCCESS").Code
		}(i)
		go func() {
			defer wg.Done()
			<-gate
			_, _ = f.svc.Cancel(context.Background(), actor, uuid.MustParse(bookingID))
		}()
	}
	close(gate)
	wg.Wait()

	status := f.statusOf(t, "bookings", bookingID)
	s := f.stock(t)
	require.Equal(t, 0, s.ReservedQuantity, "reserved stock is always resolved")

	switch status {
	case "CONFIRMED":
		require.EqualValues(t, 3, f.countTickets(t))
		require.Equal(t, 3, s.SoldQuantity)
		for _, c := range payCodes {
			require.Equal(t, http.StatusOK, c)
		}
	case "CANCELLED":
		require.EqualValues(t, 0, f.countTickets(t), "a cancelled booking never gets tickets")
		require.Equal(t, 0, s.SoldQuantity)
		for _, c := range payCodes {
			require.Equal(t, http.StatusConflict, c)
		}
	default:
		t.Fatalf("unexpected final booking status %q", status)
	}
}
