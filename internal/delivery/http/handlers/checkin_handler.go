package handlers

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	checkinapp "ticket-booking-system/internal/application/checkin"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/delivery/http/response"
)

type validateRequest struct {
	QRToken string `json:"qr_token"`
}

type checkinTicketResponse struct {
	ID           string     `json:"id"`
	TicketNumber string     `json:"ticket_number"`
	TicketType   string     `json:"ticket_type"`
	CustomerName string     `json:"customer_name"`
	EventID      string     `json:"event_id"`
	Status       string     `json:"status"`
	UsedAt       *time.Time `json:"used_at"`
}

type validateResponse struct {
	Valid     bool                   `json:"valid"`
	Reason    *string                `json:"reason"`
	Message   string                 `json:"message"`
	Ticket    *checkinTicketResponse `json:"ticket"`
	ScannedAt time.Time              `json:"scanned_at"`
}

func toValidateResponse(r *checkinapp.Result) validateResponse {
	out := validateResponse{Valid: r.Valid, ScannedAt: r.ScannedAt}
	if r.Valid {
		out.Message = "ticket is valid, entry granted"
	} else {
		reason := string(r.Reason)
		out.Reason = &reason
		out.Message = r.Reason.Message()
	}
	if t := r.Ticket; t != nil {
		out.Ticket = &checkinTicketResponse{
			ID: t.ID.String(), TicketNumber: t.Number, TicketType: t.TicketTypeName,
			CustomerName: t.CustomerName, EventID: t.EventID.String(),
			Status: string(t.Status), UsedAt: t.UsedAt,
		}
	}
	return out
}

type CheckinHandler struct {
	svc *checkinapp.Service
}

func NewCheckinHandler(svc *checkinapp.Service) *CheckinHandler {
	return &CheckinHandler{svc: svc}
}

// Validate answers 200 for every scan that was processed, valid or rejected.
// Read "valid" and "reason" in the body. Errors are for real problems only.
func (h *CheckinHandler) Validate(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		return
	}
	role, _ := middleware.RoleFrom(c)

	var req validateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
		return
	}
	res, err := h.svc.Validate(c.Request.Context(), checkinapp.Actor{UserID: userID, Role: role}, req.QRToken)
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, toValidateResponse(res))
}
