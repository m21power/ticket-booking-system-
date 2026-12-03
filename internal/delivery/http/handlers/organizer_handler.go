package handlers

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	orgapp "ticket-booking-system/internal/application/organizer"
	"ticket-booking-system/internal/delivery/http/response"
	orgdomain "ticket-booking-system/internal/domain/organizer"
)

// ---------- DTOs ----------

type organizerRequest struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	ContactEmail string `json:"contact_email"`
	ContactPhone string `json:"contact_phone"`
}

type rejectRequest struct {
	Reason string `json:"reason"`
}

type organizerResponse struct {
	ID              string     `json:"id"`
	OwnerUserID     string     `json:"owner_user_id"`
	Name            string     `json:"name"`
	Description     *string    `json:"description"`
	ContactEmail    *string    `json:"contact_email"`
	ContactPhone    *string    `json:"contact_phone"`
	Status          string     `json:"status"`
	ApprovedBy      *string    `json:"approved_by"`
	ApprovedAt      *time.Time `json:"approved_at"`
	RejectionReason *string    `json:"rejection_reason"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type organizerListResponse struct {
	Items    []organizerResponse `json:"items"`
	Page     int                 `json:"page"`
	PageSize int                 `json:"page_size"`
	Total    int64               `json:"total"`
}

func toOrganizerResponse(o *orgdomain.Organizer) organizerResponse {
	var approvedBy *string
	if o.ApprovedBy != nil {
		s := o.ApprovedBy.String()
		approvedBy = &s
	}
	return organizerResponse{
		ID: o.ID.String(), OwnerUserID: o.OwnerUserID.String(), Name: o.Name,
		Description: o.Description, ContactEmail: o.ContactEmail, ContactPhone: o.ContactPhone,
		Status: string(o.Status), ApprovedBy: approvedBy, ApprovedAt: o.ApprovedAt,
		RejectionReason: o.RejectionReason, CreatedAt: o.CreatedAt, UpdatedAt: o.UpdatedAt,
	}
}

func (r organizerRequest) toInput() orgapp.ProfileInput {
	return orgapp.ProfileInput{
		Name: r.Name, Description: r.Description,
		ContactEmail: r.ContactEmail, ContactPhone: r.ContactPhone,
	}
}

// ---------- handler ----------

type OrganizerHandler struct {
	svc *orgapp.Service
}

func NewOrganizerHandler(svc *orgapp.Service) *OrganizerHandler {
	return &OrganizerHandler{svc: svc}
}

// --- organizer (owner) endpoints ---

func (h *OrganizerHandler) Create(c *gin.Context) {
	ownerID, ok := currentUserID(c)
	if !ok {
		return
	}
	var req organizerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
		return
	}
	o, err := h.svc.Create(c.Request.Context(), ownerID, req.toInput())
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusCreated, toOrganizerResponse(o))
}

func (h *OrganizerHandler) GetMine(c *gin.Context) {
	ownerID, ok := currentUserID(c)
	if !ok {
		return
	}
	o, err := h.svc.GetMine(c.Request.Context(), ownerID)
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, toOrganizerResponse(o))
}

func (h *OrganizerHandler) UpdateMine(c *gin.Context) {
	ownerID, ok := currentUserID(c)
	if !ok {
		return
	}
	var req organizerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
		return
	}
	o, err := h.svc.UpdateMine(c.Request.Context(), ownerID, req.toInput())
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, toOrganizerResponse(o))
}

// --- admin endpoints ---

func (h *OrganizerHandler) List(c *gin.Context) {
	page, _ := strconv.Atoi(c.Query("page"))
	size, _ := strconv.Atoi(c.Query("page_size"))
	res, err := h.svc.List(c.Request.Context(), orgapp.ListInput{
		Status: c.Query("status"), Page: page, PageSize: size,
	})
	if err != nil {
		respondError(c, err)
		return
	}
	items := make([]organizerResponse, 0, len(res.Items))
	for _, o := range res.Items {
		items = append(items, toOrganizerResponse(o))
	}
	response.JSON(c, http.StatusOK, organizerListResponse{
		Items: items, Page: res.Page, PageSize: res.PageSize, Total: res.Total,
	})
}

func (h *OrganizerHandler) Get(c *gin.Context) {
	id, ok := parseIDParam(c)
	if !ok {
		return
	}
	o, err := h.svc.Get(c.Request.Context(), id)
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, toOrganizerResponse(o))
}

func (h *OrganizerHandler) Approve(c *gin.Context)   { h.transition(c, h.svc.Approve) }
func (h *OrganizerHandler) Suspend(c *gin.Context)   { h.transition(c, h.svc.Suspend) }
func (h *OrganizerHandler) Reinstate(c *gin.Context) { h.transition(c, h.svc.Reinstate) }

func (h *OrganizerHandler) Reject(c *gin.Context) {
	id, ok := parseIDParam(c)
	if !ok {
		return
	}
	adminID, ok := currentUserID(c)
	if !ok {
		return
	}
	var req rejectRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
		return
	}
	o, err := h.svc.Reject(c.Request.Context(), id, adminID, req.Reason)
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, toOrganizerResponse(o))
}

func (h *OrganizerHandler) transition(
	c *gin.Context,
	fn func(ctx context.Context, id, adminID uuid.UUID) (*orgdomain.Organizer, error),
) {
	id, ok := parseIDParam(c)
	if !ok {
		return
	}
	adminID, ok := currentUserID(c)
	if !ok {
		return
	}
	o, err := fn(c.Request.Context(), id, adminID)
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, toOrganizerResponse(o))
}
