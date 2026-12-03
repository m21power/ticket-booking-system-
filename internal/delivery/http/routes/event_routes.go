package routes

import (
	"github.com/gin-gonic/gin"

	"ticket-booking-system/internal/delivery/http/handlers"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/domain/user"
)

func registerEventRoutes(v1 *gin.RouterGroup, h *handlers.EventHandler, authMW gin.HandlerFunc) {
	g := v1.Group("/events", authMW)

	// any logged-in user
	g.GET("", h.List)
	g.GET("/:id", h.Get)
	g.GET("/:id/ticket-types", h.ListTicketTypes)

	// organizers only (ownership is checked in the service)
	org := g.Group("", middleware.RequireRoles(user.RoleOrganizer))
	org.POST("", h.Create)
	org.PATCH("/:id", h.Update)
	org.POST("/:id/publish", h.Publish)
	org.POST("/:id/cancel", h.Cancel)
	org.POST("/:id/ticket-types", h.CreateTicketType)
}
