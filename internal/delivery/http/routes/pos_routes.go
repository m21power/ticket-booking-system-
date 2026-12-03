package routes

import (
	"github.com/gin-gonic/gin"

	"ticket-booking-system/internal/delivery/http/handlers"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/domain/user"
)

func registerPOSRoutes(v1 *gin.RouterGroup, h *handlers.POSHandler, authMW gin.HandlerFunc) {
	g := v1.Group("/pos/sales", authMW)

	// selling: POS staff only
	g.POST("", middleware.RequireRoles(user.RolePOS), h.Create)

	// reading: the service narrows what each role can see
	g.GET("", middleware.RequireRoles(user.RolePOS, user.RoleOrganizer, user.RoleAdmin), h.List)
}
