package routes

import (
	"github.com/gin-gonic/gin"

	"ticket-booking-system/internal/delivery/http/handlers"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/domain/user"
)

func registerCheckinRoutes(v1 *gin.RouterGroup, h *handlers.CheckinHandler, authMW gin.HandlerFunc) {
	g := v1.Group("/tickets", authMW)
	g.POST("/validate", middleware.RequireRoles(user.RoleScanner), h.Validate)
}
