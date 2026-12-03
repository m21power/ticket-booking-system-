package routes

import (
	"github.com/gin-gonic/gin"

	"ticket-booking-system/internal/delivery/http/handlers"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/domain/user"
)

func registerBookingRoutes(v1 *gin.RouterGroup, h *handlers.BookingHandler, authMW gin.HandlerFunc) {
	g := v1.Group("/bookings", authMW)

	// read: the service narrows what each role can see
	read := g.Group("", middleware.RequireRoles(user.RoleAttendee, user.RoleOrganizer, user.RoleAdmin))
	read.GET("", h.List)
	read.GET("/:id", h.Get)

	// write: attendees only
	write := g.Group("", middleware.RequireRoles(user.RoleAttendee))
	write.POST("", h.Create)
	write.POST("/:id/cancel", h.Cancel)
}
