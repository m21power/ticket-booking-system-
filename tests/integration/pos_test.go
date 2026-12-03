package integration

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// ---------- helpers ----------

func posSell(r *gin.Engine, token, key string, body any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/pos/sales", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func (f *bookingFixture) posBody(qty int) map[string]any {
	return map[string]any{
		"event_id": f.eventID,
		"items": []map[string]any{
			{"ticket_type_id": f.ticketTypeID, "quantity": qty},
		},
	}
}

// posStaff creates a staff member through the API and logs them in.
func posStaff(t *testing.T, f *bookingFixture, phone, typ string) (staffID, token string) {
	t.Helper()

	w := doJSON(f.r, "POST", "/api/v1/organizers/me/staff", map[string]any{
		"full_name":  "Staff " + phone,
		"phone":      phone,
		"password":   "Staff123!!",
		"staff_type": typ,
	}, f.orgToken)

	require.Contains(t, []int{http.StatusOK, http.StatusCreated}, w.Code, w.Body.String())
	staffID = dataOf(t, w)["id"].(string)

	w = doJSON(f.r, "POST", "/api/v1/auth/login",
		map[string]string{"phone": phone, "password": "Staff123!!"}, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	token, _ = tokensFrom(t, w)
	return staffID, token
}

func (f *bookingFixture) posAssign(t *testing.T, staffID string) {
	t.Helper()

	w := doJSON(f.r, "POST", "/api/v1/events/"+f.eventID+"/assignments",
		map[string]string{"staff_id": staffID}, f.orgToken)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

func (f *bookingFixture) count(t *testing.T, table, where string, args ...any) int64 {
	t.Helper()

	var n int64
	q := f.db.Table(table)
	if where != "" {
		q = q.Where(where, args...)
	}
	require.NoError(t, q.Count(&n).Error)
	return n
}

func posListItems(t *testing.T, r *gin.Engine, token, query string) []any {
	t.Helper()

	w := doJSON(r, "GET", "/api/v1/pos/sales"+query, nil, token)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	return dataOf(t, w)["items"].([]any)
}

// ---------- 1. full HTTP flow ----------

func TestPOSHTTP(t *testing.T) {
	f := seedBookingFixture(t, 10)
	r := f.r

	attendee := bkRegister(t, r, "+251911900001", "")
	posID, posToken := posStaff(t, f, "+251911900002", "POS")
	_, scannerToken := posStaff(t, f, "+251911900003", "SCANNER")
	_, otherPOSToken := posStaff(t, f, "+251911900004", "POS") // never assigned

	t.Run("only assigned, active POS staff can sell", func(t *testing.T) {
		require.Equal(t, http.StatusUnauthorized, posSell(r, "", "", f.posBody(1)).Code)
		require.Equal(t, http.StatusForbidden, posSell(r, attendee, "", f.posBody(1)).Code)
		require.Equal(t, http.StatusForbidden, posSell(r, scannerToken, "", f.posBody(1)).Code)
		require.Equal(t, http.StatusForbidden, posSell(r, f.orgToken, "", f.posBody(1)).Code)
		require.Equal(t, http.StatusForbidden, posSell(r, f.adminToken, "", f.posBody(1)).Code)

		w := posSell(r, posToken, "", f.posBody(1))
		require.Equal(t, http.StatusForbidden, w.Code, "POS staff not assigned to the event: "+w.Body.String())

		w = posSell(r, otherPOSToken, "", f.posBody(1))
		require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())

		stock := f.stock(t)
		require.Equal(t, 0, stock.SoldQuantity)
		require.Equal(t, 0, stock.ReservedQuantity)
	})

	f.posAssign(t, posID)

	t.Run("validation", func(t *testing.T) {
		require.Equal(t, http.StatusBadRequest, posSell(r, posToken, "", "{bad").Code)

		require.Equal(t, http.StatusUnprocessableEntity,
			posSell(r, posToken, "", map[string]any{
				"event_id": f.eventID,
				"items":    []any{},
			}).Code)

		require.Equal(t, http.StatusUnprocessableEntity, posSell(r, posToken, "", f.posBody(0)).Code)

		bad := f.posBody(1)
		bad["items"] = []map[string]any{
			{"ticket_type_id": uuid.NewString(), "quantity": 1},
		}
		require.Equal(t, http.StatusUnprocessableEntity, posSell(r, posToken, "", bad).Code)

		unknownEvent := f.posBody(1)
		unknownEvent["event_id"] = uuid.NewString()
		require.Equal(t, http.StatusNotFound, posSell(r, posToken, "", unknownEvent).Code)

		require.EqualValues(t, 0, f.count(t, "bookings", "sales_channel = ?", "POS"))
	})

	var firstBookingID string

	t.Run("a sale confirms the booking, takes cash, commits stock and issues tickets", func(t *testing.T) {
		body := f.posBody(2)
		body["customer_name"] = "Abebe Kebede"

		w := posSell(r, posToken, "", body)
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())

		d := dataOf(t, w)
		b := d["booking"].(map[string]any)

		require.Equal(t, "CONFIRMED", b["status"])
		require.Equal(t, "POS", b["channel"])
		require.Equal(t, "300.00", b["total"])
		require.Nil(t, b["attendee_id"])
		require.Equal(t, "Abebe Kebede", b["customer_name"])

		firstBookingID = b["id"].(string)

		p := d["payment"].(map[string]any)
		require.Equal(t, "CASH", p["method"])
		require.Equal(t, "SUCCESS", p["status"])
		require.Equal(t, "300.00", p["amount"])
		require.NotNil(t, p["paid_at"])

		tickets := d["tickets"].([]any)
		require.Len(t, tickets, 2)

		for _, x := range tickets {
			tk := x.(map[string]any)
			require.NotEmpty(t, tk["qr_token"])
			require.NotEmpty(t, tk["ticket_number"])
			require.Equal(t, "ACTIVE", tk["status"])
		}

		stock := f.stock(t)
		require.Equal(t, 2, stock.SoldQuantity)
		require.Equal(t, 0, stock.ReservedQuantity, "stock must be committed, not left reserved")

		require.EqualValues(t, 2, f.countTickets(t))
		require.EqualValues(t, 1, f.count(t, "payments",
			"method = ? AND status = ? AND paid_at IS NOT NULL", "CASH", "SUCCESS"))
		require.EqualValues(t, 1, f.count(t, "bookings",
			"sales_channel = ? AND sold_by_staff_id = ?", "POS", posID))
	})

	t.Run("walk-in customer defaults", func(t *testing.T) {
		w := posSell(r, posToken, "", f.posBody(1))
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())

		require.Equal(t, "Walk-in customer",
			dataOf(t, w)["booking"].(map[string]any)["customer_name"])
	})

	t.Run("a repeated Idempotency-Key returns the same sale and sells nothing more", func(t *testing.T) {
		soldBefore := f.stock(t).SoldQuantity
		ticketsBefore := f.countTickets(t)

		w1 := posSell(r, posToken, "till-1", f.posBody(1))
		require.Equal(t, http.StatusCreated, w1.Code, w1.Body.String())

		w2 := posSell(r, posToken, "till-1", f.posBody(1))
		require.Equal(t, http.StatusCreated, w2.Code, w2.Body.String())

		d1, d2 := dataOf(t, w1), dataOf(t, w2)

		require.Equal(t,
			d1["booking"].(map[string]any)["id"],
			d2["booking"].(map[string]any)["id"])

		require.Equal(t,
			d1["payment"].(map[string]any)["id"],
			d2["payment"].(map[string]any)["id"])

		require.Equal(t,
			d1["tickets"].([]any)[0].(map[string]any)["qr_token"],
			d2["tickets"].([]any)[0].(map[string]any)["qr_token"])

		soldAfter := f.stock(t).SoldQuantity
		require.Equal(t, soldBefore+1, soldAfter, "only the first request sells")
		require.EqualValues(t, ticketsBefore+1, f.countTickets(t))
	})

	t.Run("listing is scoped by role and shows POS sales only", func(t *testing.T) {
		// An online booking must never appear in the POS list.
		require.Equal(t, http.StatusCreated, bkPost(r, attendee, "", f.body(1)).Code)

		mine := posListItems(t, r, posToken, "")
		require.Len(t, mine, 3)

		for _, x := range mine {
			require.Equal(t, "POS", x.(map[string]any)["channel"])
		}

		require.Len(t, posListItems(t, r, otherPOSToken, ""), 0,
			"another POS user sees none of these")
		require.Len(t, posListItems(t, r, f.orgToken, ""), 3)
		require.Len(t, posListItems(t, r, f.adminToken, ""), 3)
		require.Len(t, posListItems(t, r, posToken, "?event_id="+f.eventID), 3)
		require.Len(t, posListItems(t, r, posToken, "?event_id="+uuid.NewString()), 0)

		require.Equal(t, http.StatusUnauthorized,
			doJSON(r, "GET", "/api/v1/pos/sales", nil, "").Code)
		require.Equal(t, http.StatusForbidden,
			doJSON(r, "GET", "/api/v1/pos/sales", nil, attendee).Code)
		require.Equal(t, http.StatusForbidden,
			doJSON(r, "GET", "/api/v1/pos/sales", nil, scannerToken).Code)
		require.Equal(t, http.StatusBadRequest,
			doJSON(r, "GET", "/api/v1/pos/sales?event_id=nope", nil, posToken).Code)
	})

	t.Run("a POS sale is visible through the booking endpoints to the organizer", func(t *testing.T) {
		w := doJSON(r, "GET", "/api/v1/bookings/"+firstBookingID, nil, f.orgToken)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Equal(t, "POS", dataOf(t, w)["channel"])

		require.Equal(t, http.StatusNotFound,
			doJSON(r, "GET", "/api/v1/bookings/"+firstBookingID, nil, attendee).Code)
	})

	t.Run("a deactivated staff member cannot sell", func(t *testing.T) {
		require.NoError(t,
			f.db.Exec("UPDATE organizer_staff SET active = false WHERE id = ?", posID).Error)

		require.Equal(t, http.StatusForbidden,
			posSell(r, posToken, "", f.posBody(1)).Code)

		require.NoError(t,
			f.db.Exec("UPDATE organizer_staff SET active = true WHERE id = ?", posID).Error)

		require.Equal(t, http.StatusCreated,
			posSell(r, posToken, "", f.posBody(1)).Code)
	})

	t.Run("a suspended organizer's staff cannot sell", func(t *testing.T) {
		require.NoError(t,
			f.db.Exec("UPDATE organizers SET status = 'SUSPENDED'").Error)

		w := posSell(r, posToken, "", f.posBody(1))
		require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())

		require.NoError(t,
			f.db.Exec("UPDATE organizers SET status = 'APPROVED'").Error)

		require.Equal(t, http.StatusCreated,
			posSell(r, posToken, "", f.posBody(1)).Code)
	})

	t.Run("an event that is no longer published cannot be sold", func(t *testing.T) {
		require.NoError(t,
			f.db.Exec("UPDATE events SET status = 'CANCELLED' WHERE id = ?", f.eventID).Error)

		w := posSell(r, posToken, "", f.posBody(1))
		require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	})
}

// ---------- 2. concurrency: the last tickets ----------

func TestPOSConcurrentLastTickets(t *testing.T) {
	const stock, buyers = 3, 10

	f := seedBookingFixture(t, stock)
	posID, posToken := posStaff(t, f, "+251911910001", "POS")
	f.posAssign(t, posID)

	codes := make([]int, buyers)
	var wg sync.WaitGroup
	start := make(chan struct{})

	for i := 0; i < buyers; i++ {
		wg.Add(1)

		go func(i int) {
			defer wg.Done()
			<-start
			codes[i] = posSell(f.r, posToken, "", f.posBody(1)).Code
		}(i)
	}

	close(start)
	wg.Wait()

	ok, conflict := 0, 0

	for _, c := range codes {
		switch c {
		case http.StatusCreated:
			ok++
		case http.StatusConflict:
			conflict++
		default:
			t.Fatalf("unexpected status %d in %v", c, codes)
		}
	}

	require.Equal(t, stock, ok, "exactly the stock is sold: %v", codes)
	require.Equal(t, buyers-stock, conflict)

	stockAfter := f.stock(t)
	require.Equal(t, stock, stockAfter.SoldQuantity)
	require.Equal(t, 0, stockAfter.ReservedQuantity)

	require.EqualValues(t, stock, f.countTickets(t), "no ticket for a failed sale")
	require.EqualValues(t, stock, f.count(t, "payments",
		"method = ? AND status = ?", "CASH", "SUCCESS"))
	require.EqualValues(t, stock, f.count(t, "bookings", "sales_channel = ?", "POS"))
}

// ---------- 3. concurrency: the same retried request ----------

func TestPOSConcurrentSameKeySellsOnce(t *testing.T) {
	f := seedBookingFixture(t, 10)
	posID, posToken := posStaff(t, f, "+251911920001", "POS")
	f.posAssign(t, posID)

	const callers = 6

	codes := make([]int, callers)
	ids := make([]string, callers)

	var wg sync.WaitGroup
	start := make(chan struct{})

	for i := 0; i < callers; i++ {
		wg.Add(1)

		go func(i int) {
			defer wg.Done()
			<-start

			w := posSell(f.r, posToken, "same-key", f.posBody(1))
			codes[i] = w.Code

			if w.Code == http.StatusCreated {
				ids[i] = dataOf(t, w)["booking"].(map[string]any)["id"].(string)
			}
		}(i)
	}

	close(start)
	wg.Wait()

	for i := range codes {
		require.Equal(t, http.StatusCreated, codes[i], "caller %d: %v", i, codes)
		require.Equal(t, ids[0], ids[i], "every caller gets the same sale")
	}

	stockAfter := f.stock(t)
	require.Equal(t, 1, stockAfter.SoldQuantity, "retries must not sell twice")
	require.Equal(t, 0, stockAfter.ReservedQuantity)

	require.EqualValues(t, 1, f.countTickets(t))
	require.EqualValues(t, 1, f.count(t, "payments", "method = ?", "CASH"))
}
