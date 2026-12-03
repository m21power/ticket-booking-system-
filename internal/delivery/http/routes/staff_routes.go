package routes

import (
	"github.com/gin-gonic/gin"

	"ticket-booking-system/internal/delivery/http/handlers"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/domain/user"
)

func registerStaffRoutes(v1 *gin.RouterGroup, h *handlers.StaffHandler, authMW gin.HandlerFunc) {
	g := v1.Group("", authMW, middleware.RequireRoles(user.RoleOrganizer))

	g.POST("/organizers/me/staff", h.Create)
	g.GET("/organizers/me/staff", h.List)
	g.POST("/organizers/me/staff/:id/activate", h.Activate)
	g.POST("/organizers/me/staff/:id/deactivate", h.Deactivate)

	g.GET("/events/:id/assignments", h.ListAssigned)
	g.POST("/events/:id/assignments", h.Assign)
	g.DELETE("/events/:id/assignments/:staff_id", h.Unassign)
}
