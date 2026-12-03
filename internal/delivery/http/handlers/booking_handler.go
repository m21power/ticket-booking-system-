package handlers

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	bookingapp "ticket-booking-system/internal/application/booking"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/delivery/http/response"
	bkdomain "ticket-booking-system/internal/domain/booking"
)

// ---------- request DTOs ----------

type bookingItemRequest struct {
	TicketTypeID uuid.UUID `json:"ticket_type_id"`
	Quantity     int       `json:"quantity"`
}

type bookingRequest struct {
	EventID uuid.UUID            `json:"event_id"`
	Items   []bookingItemRequest `json:"items"`
}

// ---------- response DTOs ----------

type bookingItemResponse struct {
	ID           string `json:"id"`
	TicketTypeID string `json:"ticket_type_id"`
	Quantity     int    `json:"quantity"`
	UnitPrice    string `json:"unit_price"`
	Subtotal     string `json:"subtotal"`
}

type bookingResponse struct {
	ID                   string                `json:"id"`
	Reference            string                `json:"reference"`
	EventID              string                `json:"event_id"`
	AttendeeID           *string               `json:"attendee_id"`
	Channel              string                `json:"channel"`
	Status               string                `json:"status"`
	CustomerName         string                `json:"customer_name"`
	CustomerPhone        *string               `json:"customer_phone"`
	CustomerEmail        *string               `json:"customer_email"`
	Subtotal             string                `json:"subtotal"`
	Total                string                `json:"total"`
	Currency             string                `json:"currency"`
	ReservationExpiresAt *time.Time            `json:"reservation_expires_at"`
	ConfirmedAt          *time.Time            `json:"confirmed_at"`
	Items                []bookingItemResponse `json:"items"`
	CreatedAt            time.Time             `json:"created_at"`
	UpdatedAt            time.Time             `json:"updated_at"`
}

type bookingListResponse struct {
	Items    []bookingResponse `json:"items"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
	Total    int64             `json:"total"`
}

func toBookingResponse(b *bkdomain.Booking) bookingResponse {
	var attendee *string
	if b.AttendeeID != nil {
		s := b.AttendeeID.String()
		attendee = &s
	}
	items := make([]bookingItemResponse, 0, len(b.Items))
	for _, it := range b.Items {
		items = append(items, bookingItemResponse{
			ID: it.ID.String(), TicketTypeID: it.TicketTypeID.String(), Quantity: it.Quantity,
			UnitPrice: it.UnitPrice.StringFixed(2), Subtotal: it.Subtotal.StringFixed(2),
		})
	}
	return bookingResponse{
		ID: b.ID.String(), Reference: b.Reference, EventID: b.EventID.String(), AttendeeID: attendee,
		Channel: string(b.Channel), Status: string(b.Status), CustomerName: b.CustomerName,
		CustomerPhone: b.CustomerPhone, CustomerEmail: b.CustomerEmail,
		Subtotal: b.Subtotal.StringFixed(2), Total: b.Total.StringFixed(2), Currency: b.Currency,
		ReservationExpiresAt: b.ReservationExpiresAt, ConfirmedAt: b.ConfirmedAt,
		Items: items, CreatedAt: b.CreatedAt, UpdatedAt: b.UpdatedAt,
	}
}

func currentBookingActor(c *gin.Context) (bookingapp.Actor, bool) {
	id, ok := currentUserID(c)
	if !ok {
		return bookingapp.Actor{}, false
	}
	role, _ := middleware.RoleFrom(c)
	return bookingapp.Actor{UserID: id, Role: role}, true
}

// ---------- handler ----------

type BookingHandler struct {
	svc *bookingapp.Service
}

func NewBookingHandler(svc *bookingapp.Service) *BookingHandler {
	return &BookingHandler{svc: svc}
}

func (h *BookingHandler) Create(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		return
	}
	var req bookingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
		return
	}
	items := make([]bookingapp.ItemInput, 0, len(req.Items))
	for _, it := range req.Items {
		items = append(items, bookingapp.ItemInput{TicketTypeID: it.TicketTypeID, Quantity: it.Quantity})
	}
	b, err := h.svc.Create(c.Request.Context(), userID, bookingapp.CreateInput{
		EventID: req.EventID, Items: items, IdempotencyKey: c.GetHeader("Idempotency-Key"),
	})
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusCreated, toBookingResponse(b))
}

func (h *BookingHandler) List(c *gin.Context) {
	actor, ok := currentBookingActor(c)
	if !ok {
		return
	}
	page, _ := strconv.Atoi(c.Query("page"))
	size, _ := strconv.Atoi(c.Query("page_size"))

	in := bookingapp.ListInput{Page: page, PageSize: size, Status: c.Query("status")}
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

func (h *BookingHandler) Get(c *gin.Context) {
	id, ok := parseIDParam(c)
	if !ok {
		return
	}
	actor, ok := currentBookingActor(c)
	if !ok {
		return
	}
	b, err := h.svc.Get(c.Request.Context(), actor, id)
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, toBookingResponse(b))
}

func (h *BookingHandler) Cancel(c *gin.Context) {
	id, ok := parseIDParam(c)
	if !ok {
		return
	}
	actor, ok := currentBookingActor(c)
	if !ok {
		return
	}
	b, err := h.svc.Cancel(c.Request.Context(), actor, id)
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, toBookingResponse(b))
}
