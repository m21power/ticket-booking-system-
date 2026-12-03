package handlers

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	ticketapp "ticket-booking-system/internal/application/ticket"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/delivery/http/response"
)

type ticketResponse struct {
	ID           string     `json:"id"`
	TicketNumber string     `json:"ticket_number"`
	BookingID    string     `json:"booking_id"`
	EventID      string     `json:"event_id"`
	TicketTypeID string     `json:"ticket_type_id"`
	Status       string     `json:"status"`
	IssuedAt     time.Time  `json:"issued_at"`
	UsedAt       *time.Time `json:"used_at"`
	QRToken      string     `json:"qr_token,omitempty"` // owner only
}

type ticketListResponse struct {
	Items    []ticketResponse `json:"items"`
	Page     int              `json:"page"`
	PageSize int              `json:"page_size"`
	Total    int64            `json:"total"`
}

type TicketHandler struct {
	svc *ticketapp.Service
}

func NewTicketHandler(svc *ticketapp.Service) *TicketHandler {
	return &TicketHandler{svc: svc}
}

// List handles GET /tickets.
func (h *TicketHandler) List(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		return
	}
	role, _ := middleware.RoleFrom(c)

	page, _ := strconv.Atoi(c.Query("page"))
	size, _ := strconv.Atoi(c.Query("page_size"))
	in := ticketapp.ListInput{Page: page, PageSize: size, Status: c.Query("status")}
	if raw := c.Query("booking_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			response.Error(c, http.StatusBadRequest, "invalid_id", "booking_id must be a valid UUID")
			return
		}
		in.BookingID = &id
	}

	res, err := h.svc.List(c.Request.Context(), ticketapp.Actor{UserID: userID, Role: role}, in)
	if err != nil {
		respondError(c, err)
		return
	}
	items := make([]ticketResponse, 0, len(res.Items))
	for _, v := range res.Items {
		t := v.Ticket
		items = append(items, ticketResponse{
			ID: t.ID.String(), TicketNumber: t.Number, BookingID: t.BookingID.String(),
			EventID: t.EventID.String(), TicketTypeID: t.TicketTypeID.String(),
			Status: string(t.Status), IssuedAt: t.IssuedAt, UsedAt: t.UsedAt, QRToken: v.QRToken,
		})
	}
	response.JSON(c, http.StatusOK, ticketListResponse{
		Items: items, Page: res.Page, PageSize: res.PageSize, Total: res.Total,
	})
}
