package routes

import (
	"github.com/gin-gonic/gin"

	"ticket-booking-system/internal/delivery/http/handlers"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/domain/user"
)

func registerFinanceRoutes(v1 *gin.RouterGroup, h *handlers.FinanceHandler, authMW gin.HandlerFunc) {
	org := v1.Group("/finance", authMW, middleware.RequireRoles(user.RoleOrganizer))
	org.GET("/balance", h.Balance)
	org.POST("/accounts", h.CreateAccount)
	org.GET("/accounts", h.ListAccounts)
	org.POST("/payouts", h.RequestPayout)
	org.GET("/payouts", h.ListMyPayouts)

	admin := v1.Group("/admin/payouts", authMW, middleware.RequireRoles(user.RoleAdmin))
	admin.GET("", h.ListAllPayouts)
	admin.POST("/:id/approve", h.Approve)
	admin.POST("/:id/reject", h.Reject)
}
