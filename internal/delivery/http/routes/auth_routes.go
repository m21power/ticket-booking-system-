package routes

import (
	"github.com/gin-gonic/gin"

	"ticket-booking-system/internal/delivery/http/handlers"
)

func registerAuthRoutes(v1 *gin.RouterGroup, h *handlers.AuthHandler, authMW gin.HandlerFunc) {
	g := v1.Group("/auth")
	g.POST("/register", h.Register)
	g.POST("/login", h.Login)
	g.POST("/refresh", h.Refresh)
	g.POST("/logout", h.Logout)
	g.GET("/me", authMW, h.Me)
}
