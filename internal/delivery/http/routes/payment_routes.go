package routes

import (
	"github.com/gin-gonic/gin"

	"ticket-booking-system/internal/delivery/http/handlers"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/domain/user"
)

func registerPaymentRoutes(v1 *gin.RouterGroup, h *handlers.PaymentHandler, authMW gin.HandlerFunc) {
	v1.POST("/bookings/:id/payments", authMW, middleware.RequireRoles(user.RoleAttendee), h.Initiate)
	v1.POST("/payments/:id/simulate", authMW, middleware.RequireRoles(user.RoleAttendee, user.RoleAdmin), h.Simulate)
}
