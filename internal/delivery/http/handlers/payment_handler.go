package handlers

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	paymentapp "ticket-booking-system/internal/application/payment"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/delivery/http/response"
	pmdomain "ticket-booking-system/internal/domain/payment"
)

type simulateRequest struct {
	Result string `json:"result"`
	Reason string `json:"reason"`
}

type paymentResponse struct {
	ID                   string     `json:"id"`
	BookingID            string     `json:"booking_id"`
	Reference            string     `json:"reference"`
	Method               string     `json:"method"`
	Status               string     `json:"status"`
	Amount               string     `json:"amount"`
	Currency             string     `json:"currency"`
	TransactionReference *string    `json:"transaction_reference"`
	FailureReason        *string    `json:"failure_reason"`
	PaidAt               *time.Time `json:"paid_at"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

func toPaymentResponse(p *pmdomain.Payment) paymentResponse {
	return paymentResponse{
		ID: p.ID.String(), BookingID: p.BookingID.String(), Reference: p.Reference,
		Method: string(p.Method), Status: string(p.Status), Amount: p.Amount.StringFixed(2),
		Currency: p.Currency, TransactionReference: p.TransactionReference,
		FailureReason: p.FailureReason, PaidAt: p.PaidAt, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

type PaymentHandler struct {
	svc *paymentapp.Service
}

func NewPaymentHandler(svc *paymentapp.Service) *PaymentHandler {
	return &PaymentHandler{svc: svc}
}

// Initiate handles POST /bookings/:id/payments.
func (h *PaymentHandler) Initiate(c *gin.Context) {
	bookingID, ok := parseIDParam(c)
	if !ok {
		return
	}
	userID, ok := currentUserID(c)
	if !ok {
		return
	}
	p, err := h.svc.Initiate(c.Request.Context(), userID, bookingID, c.GetHeader("Idempotency-Key"))
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusCreated, toPaymentResponse(p))
}

// Simulate handles POST /payments/:id/simulate.
func (h *PaymentHandler) Simulate(c *gin.Context) {
	paymentID, ok := parseIDParam(c)
	if !ok {
		return
	}
	userID, ok := currentUserID(c)
	if !ok {
		return
	}
	role, _ := middleware.RoleFrom(c)

	var req simulateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
		return
	}
	p, err := h.svc.Simulate(c.Request.Context(), paymentapp.Actor{UserID: userID, Role: role},
		paymentID, req.Result, req.Reason)
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, toPaymentResponse(p))
}
