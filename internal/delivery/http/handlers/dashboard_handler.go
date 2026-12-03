package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	dashapp "ticket-booking-system/internal/application/dashboard"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/delivery/http/response"
)

type DashboardHandler struct{ svc *dashapp.Service }

func NewDashboardHandler(svc *dashapp.Service) *DashboardHandler { return &DashboardHandler{svc: svc} }

func (h *DashboardHandler) Get(c *gin.Context) {
	id, ok := currentUserID(c)
	if !ok {
		return
	}
	role, _ := middleware.RoleFrom(c)
	d, err := h.svc.Get(c.Request.Context(), dashapp.Actor{UserID: id, Role: role})
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, d)
}
