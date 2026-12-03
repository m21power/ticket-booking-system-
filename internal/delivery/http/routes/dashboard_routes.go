package routes

import (
	"github.com/gin-gonic/gin"

	"ticket-booking-system/internal/delivery/http/handlers"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/domain/user"
)

func registerDashboardRoutes(v1 *gin.RouterGroup, h *handlers.DashboardHandler, authMW gin.HandlerFunc) {
	v1.GET("/dashboard", authMW,
		middleware.RequireRoles(user.RoleAdmin, user.RoleOrganizer, user.RoleAttendee, user.RolePOS, user.RoleScanner),
		h.Get)
}
