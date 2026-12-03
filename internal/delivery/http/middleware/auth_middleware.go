package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"ticket-booking-system/internal/delivery/http/response"
	"ticket-booking-system/internal/domain/user"
	"ticket-booking-system/internal/infrastructure/security"
)

const (
	ctxUserID = "auth.user_id"
	ctxRole   = "auth.role"
)

// TokenParser is satisfied by security.JWTService.
type TokenParser interface {
	Parse(raw string) (*security.Claims, error)
}

// Authenticate requires a valid "Authorization: Bearer <token>" header.
func Authenticate(parser TokenParser) gin.HandlerFunc {
	return func(c *gin.Context) {
		scheme, token, ok := strings.Cut(c.GetHeader("Authorization"), " ")
		token = strings.TrimSpace(token)
		if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" {
			response.AbortError(c, http.StatusUnauthorized, "unauthorized", "missing or malformed Authorization header")
			return
		}

		claims, err := parser.Parse(token)
		if err != nil {
			response.AbortError(c, http.StatusUnauthorized, "unauthorized", "invalid or expired token")
			return
		}

		c.Set(ctxUserID, claims.UserID)
		c.Set(ctxRole, claims.Role)
		c.Next()
	}
}

func UserIDFrom(c *gin.Context) (uuid.UUID, bool) {
	v, ok := c.Get(ctxUserID)
	if !ok {
		return uuid.Nil, false
	}
	id, ok := v.(uuid.UUID)
	return id, ok
}

func RoleFrom(c *gin.Context) (user.Role, bool) {
	v, ok := c.Get(ctxRole)
	if !ok {
		return "", false
	}
	r, ok := v.(user.Role)
	return r, ok
}
