package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// ---------- helpers ----------

type checkinFixture struct {
	*bookingFixture
	posToken     string
	scannerID    string
	scannerToken string
	ids          []string // ticket ids
	qr           []string // QR tokens, same order
}

// seedCheckin sells n tickets through the POS (one per sale) and creates one
// scanner who is NOT yet assigned to the event.
func seedCheckin(t *testing.T, n int) *checkinFixture {
	t.Helper()
	f := &checkinFixture{bookingFixture: seedBookingFixture(t, 10)}

	posID, posToken := posStaff(t, f.bookingFixture, "+251911930001", "POS")
	f.posAssign(t, posID)
	f.posToken = posToken
	f.scannerID, f.scannerToken = posStaff(t, f.bookingFixture, "+251911930002", "SCANNER")

	for i := 0; i < n; i++ {
		w := posSell(f.r, posToken, "", f.posBody(1))
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		tk := dataOf(t, w)["tickets"].([]any)[0].(map[string]any)
		f.ids = append(f.ids, tk["id"].(string))
		f.qr = append(f.qr, tk["qr_token"].(string))
	}
	return f
}

func scanTicket(r *gin.Engine, token, qr string) *httptest.ResponseRecorder {
	return doJSON(r, "POST", "/api/v1/tickets/validate", map[string]string{"qr_token": qr}, token)
}

// expectScan asserts a processed scan (HTTP 200) and returns its data.
func expectScan(t *testing.T, w *httptest.ResponseRecorder, valid bool, reason string) map[string]any {
	t.Helper()
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	d := dataOf(t, w)
	require.Equal(t, valid, d["valid"], w.Body.String())
	if valid {
		require.Nil(t, d["reason"])
	} else {
		require.Equal(t, reason, d["reason"], w.Body.String())
	}
	require.NotEmpty(t, d["message"])
	return d
}

func (f *checkinFixture) attempts(t *testing.T, status string) int64 {
	t.Helper()
	return f.count(t, "ticket_checkin_attempts", "status = ?", status)
}

// ---------- 1. full HTTP flow ----------

func TestCheckinHTTP(t *testing.T) {
	f := seedCheckin(t, 4)
	r := f.r
	attendee := bkRegister(t, r, "+251911930003", "")

	t.Run("only scanner staff can validate", func(t *testing.T) {
		require.Equal(t, http.StatusUnauthorized, scanTicket(r, "", f.qr[0]).Code)
		for name, token := range map[string]string{
			"attendee": attendee, "pos": f.posToken, "organizer": f.orgToken, "admin": f.adminToken,
		} {
			require.Equal(t, http.StatusForbidden, scanTicket(r, token, f.qr[0]).Code, name)
		}
		require.Equal(t, "ACTIVE", f.statusOf(t, "tickets", f.ids[0]))
	})

	t.Run("a scanner who is not assigned to the event is rejected, and it is recorded", func(t *testing.T) {
		expectScan(t, scanTicket(r, f.scannerToken, f.qr[0]), false, "NOT_ASSIGNED")
		require.Equal(t, "ACTIVE", f.statusOf(t, "tickets", f.ids[0]))
		require.EqualValues(t, 1, f.attempts(t, "REJECTED"))
	})

	f.posAssign(t, f.scannerID)

	t.Run("bad input is an error and is not recorded", func(t *testing.T) {
		before := f.count(t, "ticket_checkin_attempts", "")
		require.Equal(t, http.StatusBadRequest, doJSON(r, "POST", "/api/v1/tickets/validate", "{bad", f.scannerToken).Code)
		require.Equal(t, http.StatusUnprocessableEntity, scanTicket(r, f.scannerToken, "").Code)
		require.Equal(t, http.StatusUnprocessableEntity, scanTicket(r, f.scannerToken, strings.Repeat("a", 201)).Code)
		require.EqualValues(t, before, f.count(t, "ticket_checkin_attempts", ""))
	})

	t.Run("unknown and forged tokens are rejected and recorded without a ticket", func(t *testing.T) {
		d := expectScan(t, scanTicket(r, f.scannerToken, "garbage"), false, "INVALID_TOKEN")
		require.Nil(t, d["ticket"])
		expectScan(t, scanTicket(r, f.scannerToken, f.ids[0]+".AAAA"), false, "INVALID_TOKEN")
		require.EqualValues(t, 2, f.count(t, "ticket_checkin_attempts",
			"status = ? AND ticket_id IS NULL AND scanned_token_hash IS NOT NULL", "REJECTED"))
	})

	t.Run("a valid ticket is checked in once", func(t *testing.T) {
		d := expectScan(t, scanTicket(r, f.scannerToken, f.qr[0]), true, "")
		tk := d["ticket"].(map[string]any)
		require.Equal(t, f.ids[0], tk["id"])
		require.NotEmpty(t, tk["ticket_number"])
		require.Equal(t, "USED", tk["status"])
		require.NotNil(t, tk["used_at"])

		require.Equal(t, "USED", f.statusOf(t, "tickets", f.ids[0]))
		require.EqualValues(t, 1, f.count(t, "ticket_redemptions", ""))
		require.EqualValues(t, 1, f.attempts(t, "SUCCESS"))
	})

	t.Run("scanning it again is rejected and changes nothing", func(t *testing.T) {
		d := expectScan(t, scanTicket(r, f.scannerToken, f.qr[0]), false, "ALREADY_USED")
		require.NotNil(t, d["ticket"].(map[string]any)["used_at"])
		require.EqualValues(t, 1, f.count(t, "ticket_redemptions", ""))
		require.EqualValues(t, 1, f.attempts(t, "SUCCESS"))
	})

	t.Run("a cancelled ticket is rejected", func(t *testing.T) {
		require.NoError(t, f.db.Exec("UPDATE tickets SET status = 'CANCELLED' WHERE id = ?", f.ids[1]).Error)
		expectScan(t, scanTicket(r, f.scannerToken, f.qr[1]), false, "TICKET_CANCELLED")
		require.Equal(t, "CANCELLED", f.statusOf(t, "tickets", f.ids[1]))
	})

	t.Run("a cancelled event is rejected, and the ticket is not consumed", func(t *testing.T) {
		require.NoError(t, f.db.Exec("UPDATE events SET status = 'CANCELLED' WHERE id = ?", f.eventID).Error)
		expectScan(t, scanTicket(r, f.scannerToken, f.qr[2]), false, "EVENT_CANCELLED")
		require.Equal(t, "ACTIVE", f.statusOf(t, "tickets", f.ids[2]))
		require.NoError(t, f.db.Exec("UPDATE events SET status = 'PUBLISHED' WHERE id = ?", f.eventID).Error)
	})

	t.Run("a deactivated scanner and a suspended organizer cannot scan", func(t *testing.T) {
		require.NoError(t, f.db.Exec("UPDATE organizer_staff SET active = false WHERE id = ?", f.scannerID).Error)
		require.Equal(t, http.StatusForbidden, scanTicket(r, f.scannerToken, f.qr[3]).Code)
		require.NoError(t, f.db.Exec("UPDATE organizer_staff SET active = true WHERE id = ?", f.scannerID).Error)

		require.NoError(t, f.db.Exec("UPDATE organizers SET status = 'SUSPENDED'").Error)
		require.Equal(t, http.StatusForbidden, scanTicket(r, f.scannerToken, f.qr[3]).Code)
		require.NoError(t, f.db.Exec("UPDATE organizers SET status = 'APPROVED'").Error)

		require.Equal(t, "ACTIVE", f.statusOf(t, "tickets", f.ids[3]))
	})

	t.Run("after all that a good ticket still checks in", func(t *testing.T) {
		expectScan(t, scanTicket(r, f.scannerToken, f.qr[3]), true, "")
	})

	t.Run("every processed scan was recorded", func(t *testing.T) {
		// success: ticket 0 and ticket 3
		require.EqualValues(t, 2, f.attempts(t, "SUCCESS"))
		// rejected: not assigned 1, invalid 2, already used 1, cancelled 1, event cancelled 1
		require.EqualValues(t, 6, f.attempts(t, "REJECTED"))
		require.EqualValues(t, 2, f.count(t, "ticket_redemptions", ""))
	})
}

// ---------- 2. concurrency: one ticket, many scanners ----------

func TestCheckinConcurrentScansRedeemOnce(t *testing.T) {
	f := seedCheckin(t, 1)
	f.posAssign(t, f.scannerID)
	tokens := []string{f.scannerToken}
	for i := 2; i <= 3; i++ {
		id, tok := posStaff(t, f.bookingFixture, "+25191193010"+strconv.Itoa(i), "SCANNER")
		f.posAssign(t, id)
		tokens = append(tokens, tok)
	}

	const scans = 12
	codes := make([]int, scans)
	valid := make([]bool, scans)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < scans; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			w := scanTicket(f.r, tokens[i%len(tokens)], f.qr[0])
			codes[i] = w.Code
			var body struct {
				Data struct {
					Valid bool `json:"valid"`
				} `json:"data"`
			}
			_ = json.Unmarshal(w.Body.Bytes(), &body)
			valid[i] = body.Data.Valid
		}(i)
	}
	close(start)
	wg.Wait()

	accepted := 0
	for i := range codes {
		require.Equal(t, http.StatusOK, codes[i], "scan %d: %v", i, codes)
		if valid[i] {
			accepted++
		}
	}
	require.Equal(t, 1, accepted, "exactly one scanner gets the ticket in")
	require.Equal(t, "USED", f.statusOf(t, "tickets", f.ids[0]))
	require.EqualValues(t, 1, f.count(t, "ticket_redemptions", ""))
	require.EqualValues(t, 1, f.attempts(t, "SUCCESS"))
	require.EqualValues(t, scans-1, f.attempts(t, "REJECTED"), "every losing scan is recorded")
}
