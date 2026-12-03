package handlers

import (
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"

	"ticket-booking-system/internal/application/auth"
	"ticket-booking-system/internal/delivery/http/response"
	"ticket-booking-system/internal/domain/user"
)

// respondError maps application/domain errors to HTTP responses.
// Unknown errors are logged, and the client only sees a generic message.
func respondError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, auth.ErrValidation):
		response.Error(c, http.StatusUnprocessableEntity, "validation_failed", err.Error())
	case errors.Is(err, auth.ErrInvalidCredentials):
		response.Error(c, http.StatusUnauthorized, "invalid_credentials", "invalid phone or password")
	case errors.Is(err, auth.ErrInvalidRefreshToken):
		response.Error(c, http.StatusUnauthorized, "invalid_refresh_token", "invalid or expired refresh token")
	case errors.Is(err, auth.ErrAccountDisabled):
		response.Error(c, http.StatusForbidden, "account_disabled", "account is disabled")
	case errors.Is(err, user.ErrAlreadyExists):
		response.Error(c, http.StatusConflict, "already_exists", "a user with this phone number already exists")
	case errors.Is(err, user.ErrNotFound):
		response.Error(c, http.StatusNotFound, "not_found", "user not found")
	default:
		log.Printf("internal error: %v", err)
		response.Error(c, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}
