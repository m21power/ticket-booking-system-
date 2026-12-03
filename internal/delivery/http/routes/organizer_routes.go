package routes

import (
	"github.com/gin-gonic/gin"

	"ticket-booking-system/internal/delivery/http/handlers"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/domain/user"
)

func registerOrganizerRoutes(v1 *gin.RouterGroup, h *handlers.OrganizerHandler, authMW gin.HandlerFunc) {
	me := v1.Group("/organizers/me", authMW, middleware.RequireRoles(user.RoleOrganizer))
	me.POST("", h.Create)
	me.GET("", h.GetMine)
	me.PUT("", h.UpdateMine)

	admin := v1.Group("/admin/organizers", authMW, middleware.RequireRoles(user.RoleAdmin))
	admin.GET("", h.List)
	admin.GET("/:id", h.Get)
	admin.POST("/:id/approve", h.Approve)
	admin.POST("/:id/reject", h.Reject)
	admin.POST("/:id/suspend", h.Suspend)
	admin.POST("/:id/reinstate", h.Reinstate)
}
