package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"ticket-booking-system/internal/delivery/http/response"
	"ticket-booking-system/internal/domain/user"
)

// RequireRoles must be placed after Authenticate.
func RequireRoles(allowed ...user.Role) gin.HandlerFunc {
	return func(c *gin.Context) {
		role, ok := RoleFrom(c)
		if !ok {
			response.AbortError(c, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		for _, a := range allowed {
			if role == a {
				c.Next()
				return
			}
		}
		response.AbortError(c, http.StatusForbidden, "forbidden", "you do not have permission to perform this action")
	}
}
