package integration

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestStaffHTTP(t *testing.T) {
	f := seedBookingFixture(t, 10) // org1 is approved and owns f.eventID
	r := f.r

	attendee := bkRegister(t, r, "+251911800001", "")
	org2 := bkRegister(t, r, "+251911800002", "ORGANIZER") // approved below
	org3 := bkRegister(t, r, "+251911800003", "ORGANIZER") // profile, but pending
	org4 := bkRegister(t, r, "+251911800004", "ORGANIZER") // no profile

	w := doJSON(r, "POST", "/api/v1/organizers/me", map[string]string{"name": "Second Org"}, org2)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	require.Equal(t, http.StatusOK, doJSON(r, "POST",
		"/api/v1/admin/organizers/"+dataOf(t, w)["id"].(string)+"/approve", nil, f.adminToken).Code)
	require.Equal(t, http.StatusCreated,
		doJSON(r, "POST", "/api/v1/organizers/me", map[string]string{"name": "Pending Org"}, org3).Code)

	const staffPath = "/api/v1/organizers/me/staff"
	mk := func(token, phone, typ string) *httptest.ResponseRecorder {
		return doJSON(r, "POST", staffPath, map[string]any{
			"full_name": "Staff " + phone, "phone": phone, "password": "Staff123!!", "staff_type": typ,
		}, token)
	}

	var posID, scannerID, otherOrgStaffID string

	t.Run("only organizers manage staff", func(t *testing.T) {
		require.Equal(t, http.StatusUnauthorized, mk("", "+251911800101", "POS").Code)
		require.Equal(t, http.StatusForbidden, mk(attendee, "+251911800101", "POS").Code)
		require.Equal(t, http.StatusForbidden, mk(f.adminToken, "+251911800101", "POS").Code)
		require.Equal(t, http.StatusForbidden, doJSON(r, "GET", staffPath, nil, attendee).Code)
	})

	t.Run("an organizer needs a profile, and approval, to add staff", func(t *testing.T) {
		w := mk(org4, "+251911800101", "POS")
		require.Equal(t, http.StatusForbidden, w.Code)
		require.Equal(t, "organizer_profile_required", errorCode(t, w))

		w = mk(org3, "+251911800101", "POS")
		require.Equal(t, http.StatusForbidden, w.Code)
		require.Equal(t, "organizer_not_approved", errorCode(t, w))
	})

	t.Run("validation", func(t *testing.T) {
		require.Equal(t, http.StatusBadRequest, doJSON(r, "POST", staffPath, "{bad", f.orgToken).Code)
		require.Equal(t, http.StatusUnprocessableEntity, mk(f.orgToken, "abc", "POS").Code)
		require.Equal(t, http.StatusUnprocessableEntity, mk(f.orgToken, "+251911800101", "ADMIN").Code)
		require.Equal(t, http.StatusUnprocessableEntity,
			doJSON(r, "POST", staffPath, map[string]any{
				"full_name": "X", "phone": "+251911800101", "password": "short", "staff_type": "POS"}, f.orgToken).Code)
	})

	t.Run("create POS and scanner staff who can log in", func(t *testing.T) {
		w := mk(f.orgToken, "+251911800101", "pos")
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		d := dataOf(t, w)
		require.Equal(t, "POS", d["staff_type"])
		require.Equal(t, true, d["active"])
		require.Equal(t, "+251911800101", d["phone"])
		require.NotContains(t, w.Body.String(), "password")
		posID = d["id"].(string)

		w = mk(f.orgToken, "+251911800102", "SCANNER")
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		scannerID = dataOf(t, w)["id"].(string)

		var role string
		require.NoError(t, f.db.Raw("SELECT role FROM users WHERE phone = ?", "+251911800101").Scan(&role).Error)
		require.Equal(t, "POS", role)
		require.NoError(t, f.db.Raw("SELECT role FROM users WHERE phone = ?", "+251911800102").Scan(&role).Error)
		require.Equal(t, "SCANNER", role)

		w = doJSON(r, "POST", "/api/v1/auth/login",
			map[string]string{"phone": "+251911800101", "password": "Staff123!!"}, "")
		require.Equal(t, http.StatusOK, w.Code, "staff must be able to log in: "+w.Body.String())
	})

	t.Run("a duplicate phone is rejected and creates no staff row", func(t *testing.T) {
		w := mk(f.orgToken, "+251911800101", "POS")
		require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
		var n int64
		require.NoError(t, f.db.Table("organizer_staff").Count(&n).Error)
		require.EqualValues(t, 2, n)
	})

	t.Run("each organizer lists only its own staff", func(t *testing.T) {
		w := mk(org2, "+251911800103", "SCANNER")
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		otherOrgStaffID = dataOf(t, w)["id"].(string)

		count := func(token string) int {
			w := doJSON(r, "GET", staffPath, nil, token)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			return len(dataOf(t, w)["items"].([]any))
		}
		require.Equal(t, 2, count(f.orgToken))
		require.Equal(t, 1, count(org2))
	})

	assignPath := "/api/v1/events/" + f.eventID + "/assignments"
	assign := func(token, staffID string) *httptest.ResponseRecorder {
		return doJSON(r, "POST", assignPath, map[string]string{"staff_id": staffID}, token)
	}
	assignedCount := func(token string) int {
		w := doJSON(r, "GET", assignPath, nil, token)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		return len(dataOf(t, w)["items"].([]any))
	}
	tableCount := func(table string) int64 {
		var n int64
		require.NoError(t, f.db.Table(table).Count(&n).Error)
		return n
	}

	t.Run("assign puts POS and scanner staff in the right tables, idempotently", func(t *testing.T) {
		require.Equal(t, http.StatusOK, assign(f.orgToken, posID).Code)
		require.Equal(t, http.StatusOK, assign(f.orgToken, posID).Code, "repeat is fine")
		require.Equal(t, http.StatusOK, assign(f.orgToken, scannerID).Code)

		require.EqualValues(t, 1, tableCount("event_pos_assignments"))
		require.EqualValues(t, 1, tableCount("event_scanner_assignments"))
		require.Equal(t, 2, assignedCount(f.orgToken))
	})

	t.Run("assignment access control", func(t *testing.T) {
		require.Equal(t, http.StatusUnauthorized, assign("", posID).Code)
		require.Equal(t, http.StatusForbidden, assign(attendee, posID).Code)
		require.Equal(t, http.StatusForbidden, assign(org2, posID).Code, "event is not org2's")
		require.Equal(t, http.StatusNotFound, assign(f.orgToken, otherOrgStaffID).Code, "staff is not org1's")
		require.Equal(t, http.StatusNotFound, assign(f.orgToken, uuid.NewString()).Code)
		require.Equal(t, http.StatusBadRequest, doJSON(r, "POST", assignPath, "{bad", f.orgToken).Code)
		require.Equal(t, http.StatusNotFound,
			doJSON(r, "POST", "/api/v1/events/"+uuid.NewString()+"/assignments",
				map[string]string{"staff_id": posID}, f.orgToken).Code)
		require.Equal(t, http.StatusBadRequest,
			doJSON(r, "GET", "/api/v1/events/not-a-uuid/assignments", nil, f.orgToken).Code)

		require.Equal(t, http.StatusForbidden, doJSON(r, "GET", assignPath, nil, org2).Code)
		require.Equal(t, http.StatusForbidden, doJSON(r, "GET", assignPath, nil, attendee).Code)
		require.EqualValues(t, 1, tableCount("event_pos_assignments"))
	})

	t.Run("unassign removes once, then reports not found", func(t *testing.T) {
		path := assignPath + "/" + scannerID
		require.Equal(t, http.StatusForbidden, doJSON(r, "DELETE", path, nil, org2).Code)
		require.Equal(t, http.StatusNoContent, doJSON(r, "DELETE", path, nil, f.orgToken).Code)
		require.Equal(t, http.StatusNotFound, doJSON(r, "DELETE", path, nil, f.orgToken).Code)
		require.Equal(t, http.StatusBadRequest, doJSON(r, "DELETE", assignPath+"/nope", nil, f.orgToken).Code)
		require.EqualValues(t, 0, tableCount("event_scanner_assignments"))
		require.Equal(t, 1, assignedCount(f.orgToken))
	})

	t.Run("inactive staff cannot be assigned until reactivated", func(t *testing.T) {
		act := func(token, id, action string) int {
			return doJSON(r, "POST", staffPath+"/"+id+"/"+action, nil, token).Code
		}
		require.Equal(t, http.StatusNotFound, act(org2, scannerID, "deactivate"), "not org2's staff")
		require.Equal(t, http.StatusOK, act(f.orgToken, scannerID, "deactivate"))

		w := assign(f.orgToken, scannerID)
		require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
		require.Equal(t, "invalid_state", errorCode(t, w))

		require.Equal(t, http.StatusOK, act(f.orgToken, scannerID, "activate"))
		require.Equal(t, http.StatusOK, assign(f.orgToken, scannerID).Code)
		require.Equal(t, http.StatusBadRequest, act(f.orgToken, "nope", "activate"))
	})

	t.Run("a cancelled event accepts no new assignments", func(t *testing.T) {
		require.Equal(t, http.StatusOK,
			doJSON(r, "POST", "/api/v1/events/"+f.eventID+"/cancel", nil, f.orgToken).Code)
		require.Equal(t, http.StatusConflict, assign(f.orgToken, posID).Code)
	})
}
