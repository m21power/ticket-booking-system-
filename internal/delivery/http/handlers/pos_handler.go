package handlers

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	posapp "ticket-booking-system/internal/application/pos"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/delivery/http/response"
)

// ---------- request / response DTOs ----------

type posSaleRequest struct {
	EventID       uuid.UUID            `json:"event_id"`
	Items         []bookingItemRequest `json:"items"`
	CustomerName  string               `json:"customer_name"`
	CustomerPhone string               `json:"customer_phone"`
	CustomerEmail string               `json:"customer_email"`
}

type posPaymentResponse struct {
	ID        string     `json:"id"`
	Reference string     `json:"reference"`
	Method    string     `json:"method"`
	Status    string     `json:"status"`
	Amount    string     `json:"amount"`
	Currency  string     `json:"currency"`
	PaidAt    *time.Time `json:"paid_at"`
}

type posTicketResponse struct {
	ID           string `json:"id"`
	TicketNumber string `json:"ticket_number"`
	TicketTypeID string `json:"ticket_type_id"`
	Status       string `json:"status"`
	QRToken      string `json:"qr_token"`
}

type posSaleResponse struct {
	Booking bookingResponse     `json:"booking"`
	Payment posPaymentResponse  `json:"payment"`
	Tickets []posTicketResponse `json:"tickets"`
}

func toPOSSaleResponse(s *posapp.Sale) posSaleResponse {
	p := s.Payment
	tickets := make([]posTicketResponse, 0, len(s.Tickets))
	for _, v := range s.Tickets {
		tickets = append(tickets, posTicketResponse{
			ID: v.Ticket.ID.String(), TicketNumber: v.Ticket.Number,
			TicketTypeID: v.Ticket.TicketTypeID.String(), Status: string(v.Ticket.Status),
			QRToken: v.QRToken,
		})
	}
	return posSaleResponse{
		Booking: toBookingResponse(s.Booking),
		Payment: posPaymentResponse{
			ID: p.ID.String(), Reference: p.Reference, Method: string(p.Method),
			Status: string(p.Status), Amount: p.Amount.StringFixed(2), Currency: p.Currency, PaidAt: p.PaidAt,
		},
		Tickets: tickets,
	}
}

func currentPOSActor(c *gin.Context) (posapp.Actor, bool) {
	id, ok := currentUserID(c)
	if !ok {
		return posapp.Actor{}, false
	}
	role, _ := middleware.RoleFrom(c)
	return posapp.Actor{UserID: id, Role: role}, true
}

// ---------- handler ----------

type POSHandler struct {
	svc *posapp.Service
}

func NewPOSHandler(svc *posapp.Service) *POSHandler {
	return &POSHandler{svc: svc}
}

func (h *POSHandler) Create(c *gin.Context) {
	actor, ok := currentPOSActor(c)
	if !ok {
		return
	}
	var req posSaleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
		return
	}
	items := make([]posapp.ItemInput, 0, len(req.Items))
	for _, it := range req.Items {
		items = append(items, posapp.ItemInput{TicketTypeID: it.TicketTypeID, Quantity: it.Quantity})
	}
	sale, err := h.svc.Sell(c.Request.Context(), actor, posapp.SellInput{
		EventID: req.EventID, Items: items,
		CustomerName: req.CustomerName, CustomerPhone: req.CustomerPhone, CustomerEmail: req.CustomerEmail,
		IdempotencyKey: c.GetHeader("Idempotency-Key"),
	})
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusCreated, toPOSSaleResponse(sale))
}

func (h *POSHandler) List(c *gin.Context) {
	actor, ok := currentPOSActor(c)
	if !ok {
		return
	}
	page, _ := strconv.Atoi(c.Query("page"))
	size, _ := strconv.Atoi(c.Query("page_size"))

	in := posapp.ListInput{Page: page, PageSize: size}
	if raw := c.Query("event_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			response.Error(c, http.StatusBadRequest, "invalid_id", "event_id must be a valid UUID")
			return
		}
		in.EventID = &id
	}

	res, err := h.svc.List(c.Request.Context(), actor, in)
	if err != nil {
		respondError(c, err)
		return
	}
	items := make([]bookingResponse, 0, len(res.Items))
	for _, b := range res.Items {
		items = append(items, toBookingResponse(b))
	}
	response.JSON(c, http.StatusOK, bookingListResponse{
		Items: items, Page: res.Page, PageSize: res.PageSize, Total: res.Total,
	})
}
