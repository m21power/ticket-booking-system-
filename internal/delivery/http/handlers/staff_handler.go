package handlers

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	staffapp "ticket-booking-system/internal/application/staff"
	"ticket-booking-system/internal/delivery/http/response"
	sfdomain "ticket-booking-system/internal/domain/staff"
)

type staffRequest struct {
	FullName  string `json:"full_name"`
	Phone     string `json:"phone"`
	Password  string `json:"password"`
	StaffType string `json:"staff_type"`
}

type assignRequest struct {
	StaffID uuid.UUID `json:"staff_id"`
}

type staffResponse struct {
	ID          string    `json:"id"`
	OrganizerID string    `json:"organizer_id"`
	UserID      string    `json:"user_id"`
	StaffType   string    `json:"staff_type"`
	Active      bool      `json:"active"`
	FullName    string    `json:"full_name"`
	Phone       *string   `json:"phone"`
	CreatedAt   time.Time `json:"created_at"`
}

func toStaffResponse(s *sfdomain.Staff) staffResponse {
	return staffResponse{
		ID: s.ID.String(), OrganizerID: s.OrganizerID.String(), UserID: s.UserID.String(),
		StaffType: string(s.Type), Active: s.Active, FullName: s.FullName, Phone: s.Phone, CreatedAt: s.CreatedAt,
	}
}

func staffList(items []*sfdomain.Staff) []staffResponse {
	out := make([]staffResponse, 0, len(items))
	for _, s := range items {
		out = append(out, toStaffResponse(s))
	}
	return out
}

// parseUUIDParam reads a named path parameter, replying 400 if it is not a UUID.
func parseUUIDParam(c *gin.Context, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param(name))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "invalid_id", name+" must be a valid UUID")
		return uuid.Nil, false
	}
	return id, true
}

type StaffHandler struct {
	svc *staffapp.Service
}

func NewStaffHandler(svc *staffapp.Service) *StaffHandler { return &StaffHandler{svc: svc} }

func (h *StaffHandler) Create(c *gin.Context) {
	ownerID, ok := currentUserID(c)
	if !ok {
		return
	}
	var req staffRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
		return
	}
	s, err := h.svc.Create(c.Request.Context(), ownerID, staffapp.CreateInput{
		FullName: req.FullName, Phone: req.Phone, Password: req.Password, StaffType: req.StaffType,
	})
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusCreated, toStaffResponse(s))
}

func (h *StaffHandler) List(c *gin.Context) {
	ownerID, ok := currentUserID(c)
	if !ok {
		return
	}
	page, _ := strconv.Atoi(c.Query("page"))
	size, _ := strconv.Atoi(c.Query("page_size"))
	res, err := h.svc.List(c.Request.Context(), ownerID, staffapp.ListInput{Page: page, PageSize: size})
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, gin.H{
		"items": staffList(res.Items), "page": res.Page, "page_size": res.PageSize, "total": res.Total,
	})
}

func (h *StaffHandler) Activate(c *gin.Context)   { h.setActive(c, true) }
func (h *StaffHandler) Deactivate(c *gin.Context) { h.setActive(c, false) }

func (h *StaffHandler) setActive(c *gin.Context, active bool) {
	id, ok := parseIDParam(c)
	if !ok {
		return
	}
	ownerID, ok := currentUserID(c)
	if !ok {
		return
	}
	s, err := h.svc.SetActive(c.Request.Context(), ownerID, id, active)
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, toStaffResponse(s))
}

func (h *StaffHandler) Assign(c *gin.Context) {
	eventID, ok := parseIDParam(c)
	if !ok {
		return
	}
	ownerID, ok := currentUserID(c)
	if !ok {
		return
	}
	var req assignRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
		return
	}
	s, err := h.svc.Assign(c.Request.Context(), ownerID, eventID, req.StaffID)
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, toStaffResponse(s))
}

func (h *StaffHandler) Unassign(c *gin.Context) {
	eventID, ok := parseIDParam(c)
	if !ok {
		return
	}
	staffID, ok := parseUUIDParam(c, "staff_id")
	if !ok {
		return
	}
	ownerID, ok := currentUserID(c)
	if !ok {
		return
	}
	if err := h.svc.Unassign(c.Request.Context(), ownerID, eventID, staffID); err != nil {
		respondError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *StaffHandler) ListAssigned(c *gin.Context) {
	eventID, ok := parseIDParam(c)
	if !ok {
		return
	}
	ownerID, ok := currentUserID(c)
	if !ok {
		return
	}
	items, err := h.svc.ListAssigned(c.Request.Context(), ownerID, eventID)
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, gin.H{"items": staffList(items)})
}
