package routes

import (
	"github.com/gin-gonic/gin"

	"ticket-booking-system/internal/delivery/http/handlers"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/domain/user"
)

func registerTicketRoutes(v1 *gin.RouterGroup, h *handlers.TicketHandler, authMW gin.HandlerFunc) {
	v1.GET("/tickets", authMW,
		middleware.RequireRoles(user.RoleAttendee, user.RoleOrganizer, user.RoleAdmin), h.List)
}
