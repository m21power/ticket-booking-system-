package handlers

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	eventapp "ticket-booking-system/internal/application/event"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/delivery/http/response"
	evdomain "ticket-booking-system/internal/domain/event"
	tkdomain "ticket-booking-system/internal/domain/ticket"
)

// ---------- request DTOs ----------

type eventRequest struct {
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Category    string    `json:"category"`
	Venue       string    `json:"venue"`
	Address     string    `json:"address"`
	ImageURL    string    `json:"image_url"`
	StartsAt    time.Time `json:"starts_at"`
	EndsAt      time.Time `json:"ends_at"`
}

type eventPatchRequest struct {
	Title       *string    `json:"title"`
	Description *string    `json:"description"`
	Category    *string    `json:"category"`
	Venue       *string    `json:"venue"`
	Address     *string    `json:"address"`
	ImageURL    *string    `json:"image_url"`
	StartsAt    *time.Time `json:"starts_at"`
	EndsAt      *time.Time `json:"ends_at"`
}

type ticketTypeRequest struct {
	Name           string           `json:"name"`
	Description    string           `json:"description"`
	Price          *decimal.Decimal `json:"price"`
	TotalQuantity  int              `json:"total_quantity"`
	MaxPerPurchase int              `json:"max_per_purchase"`
	SaleStartsAt   *time.Time       `json:"sale_starts_at"`
	SaleEndsAt     *time.Time       `json:"sale_ends_at"`
}

// ---------- response DTOs ----------

type eventResponse struct {
	ID          string     `json:"id"`
	OrganizerID string     `json:"organizer_id"`
	Title       string     `json:"title"`
	Description *string    `json:"description"`
	Category    *string    `json:"category"`
	Venue       string     `json:"venue"`
	Address     *string    `json:"address"`
	ImageURL    *string    `json:"image_url"`
	StartsAt    time.Time  `json:"starts_at"`
	EndsAt      time.Time  `json:"ends_at"`
	Status      string     `json:"status"`
	PublishedAt *time.Time `json:"published_at"`
	CancelledAt *time.Time `json:"cancelled_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type eventListResponse struct {
	Items    []eventResponse `json:"items"`
	Page     int             `json:"page"`
	PageSize int             `json:"page_size"`
	Total    int64           `json:"total"`
}

type ticketTypeResponse struct {
	ID             string     `json:"id"`
	EventID        string     `json:"event_id"`
	Name           string     `json:"name"`
	Description    *string    `json:"description"`
	Price          string     `json:"price"`
	TotalQuantity  int        `json:"total_quantity"`
	Available      int        `json:"available"`
	MaxPerPurchase int        `json:"max_per_purchase"`
	SaleStartsAt   *time.Time `json:"sale_starts_at"`
	SaleEndsAt     *time.Time `json:"sale_ends_at"`
	IsActive       bool       `json:"is_active"`
}

func toEventResponse(e *evdomain.Event) eventResponse {
	return eventResponse{
		ID: e.ID.String(), OrganizerID: e.OrganizerID.String(), Title: e.Title,
		Description: e.Description, Category: e.Category, Venue: e.Venue, Address: e.Address,
		ImageURL: e.ImageURL, StartsAt: e.StartsAt, EndsAt: e.EndsAt, Status: string(e.Status),
		PublishedAt: e.PublishedAt, CancelledAt: e.CancelledAt, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

func toTicketTypeResponse(t *tkdomain.TicketType) ticketTypeResponse {
	return ticketTypeResponse{
		ID: t.ID.String(), EventID: t.EventID.String(), Name: t.Name, Description: t.Description,
		Price: t.Price.StringFixed(2), TotalQuantity: t.TotalQuantity, Available: t.Available(),
		MaxPerPurchase: t.MaxPerPurchase, SaleStartsAt: t.SaleStartsAt, SaleEndsAt: t.SaleEndsAt,
		IsActive: t.IsActive,
	}
}

func currentActor(c *gin.Context) (eventapp.Actor, bool) {
	id, ok := currentUserID(c)
	if !ok {
		return eventapp.Actor{}, false
	}
	role, _ := middleware.RoleFrom(c)
	return eventapp.Actor{UserID: id, Role: role}, true
}

// ---------- handler ----------

type EventHandler struct {
	svc *eventapp.Service
}

func NewEventHandler(svc *eventapp.Service) *EventHandler {
	return &EventHandler{svc: svc}
}

func (h *EventHandler) Create(c *gin.Context) {
	ownerID, ok := currentUserID(c)
	if !ok {
		return
	}
	var req eventRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
		return
	}
	e, err := h.svc.Create(c.Request.Context(), ownerID, eventapp.EventInput{
		Title: req.Title, Description: req.Description, Category: req.Category, Venue: req.Venue,
		Address: req.Address, ImageURL: req.ImageURL, StartsAt: req.StartsAt, EndsAt: req.EndsAt,
	})
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusCreated, toEventResponse(e))
}

func (h *EventHandler) List(c *gin.Context) {
	page, _ := strconv.Atoi(c.Query("page"))
	size, _ := strconv.Atoi(c.Query("page_size"))
	res, err := h.svc.ListPublished(c.Request.Context(), eventapp.ListInput{Page: page, PageSize: size})
	if err != nil {
		respondError(c, err)
		return
	}
	items := make([]eventResponse, 0, len(res.Items))
	for _, e := range res.Items {
		items = append(items, toEventResponse(e))
	}
	response.JSON(c, http.StatusOK, eventListResponse{Items: items, Page: res.Page, PageSize: res.PageSize, Total: res.Total})
}

func (h *EventHandler) Get(c *gin.Context) {
	id, ok := parseIDParam(c)
	if !ok {
		return
	}
	actor, ok := currentActor(c)
	if !ok {
		return
	}
	e, err := h.svc.Get(c.Request.Context(), actor, id)
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, toEventResponse(e))
}

func (h *EventHandler) Update(c *gin.Context) {
	id, ok := parseIDParam(c)
	if !ok {
		return
	}
	ownerID, ok := currentUserID(c)
	if !ok {
		return
	}
	var req eventPatchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
		return
	}
	e, err := h.svc.Update(c.Request.Context(), ownerID, id, eventapp.PatchInput{
		Title: req.Title, Description: req.Description, Category: req.Category, Venue: req.Venue,
		Address: req.Address, ImageURL: req.ImageURL, StartsAt: req.StartsAt, EndsAt: req.EndsAt,
	})
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, toEventResponse(e))
}

func (h *EventHandler) Publish(c *gin.Context) { h.action(c, h.svc.Publish) }
func (h *EventHandler) Cancel(c *gin.Context)  { h.action(c, h.svc.Cancel) }

func (h *EventHandler) action(c *gin.Context, fn func(ctx context.Context, ownerID, id uuid.UUID) (*evdomain.Event, error)) {
	id, ok := parseIDParam(c)
	if !ok {
		return
	}
	ownerID, ok := currentUserID(c)
	if !ok {
		return
	}
	e, err := fn(c.Request.Context(), ownerID, id)
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, toEventResponse(e))
}

func (h *EventHandler) ListTicketTypes(c *gin.Context) {
	id, ok := parseIDParam(c)
	if !ok {
		return
	}
	actor, ok := currentActor(c)
	if !ok {
		return
	}
	types, err := h.svc.ListTicketTypes(c.Request.Context(), actor, id)
	if err != nil {
		respondError(c, err)
		return
	}
	items := make([]ticketTypeResponse, 0, len(types))
	for _, t := range types {
		items = append(items, toTicketTypeResponse(t))
	}
	response.JSON(c, http.StatusOK, gin.H{"items": items})
}

func (h *EventHandler) CreateTicketType(c *gin.Context) {
	id, ok := parseIDParam(c)
	if !ok {
		return
	}
	ownerID, ok := currentUserID(c)
	if !ok {
		return
	}
	var req ticketTypeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
		return
	}
	t, err := h.svc.CreateTicketType(c.Request.Context(), ownerID, id, eventapp.TicketTypeInput{
		Name: req.Name, Description: req.Description, Price: req.Price,
		TotalQuantity: req.TotalQuantity, MaxPerPurchase: req.MaxPerPurchase,
		SaleStartsAt: req.SaleStartsAt, SaleEndsAt: req.SaleEndsAt,
	})
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusCreated, toTicketTypeResponse(t))
}
