package handlers

import (
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"ticket-booking-system/internal/application/auth"
	bookingapp "ticket-booking-system/internal/application/booking"
	checkinapp "ticket-booking-system/internal/application/checkin"
	dashapp "ticket-booking-system/internal/application/dashboard"
	eventapp "ticket-booking-system/internal/application/event"
	financeapp "ticket-booking-system/internal/application/finance"
	orgapp "ticket-booking-system/internal/application/organizer"
	paymentapp "ticket-booking-system/internal/application/payment"
	posapp "ticket-booking-system/internal/application/pos"
	staffapp "ticket-booking-system/internal/application/staff"
	ticketapp "ticket-booking-system/internal/application/ticket"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/delivery/http/response"
	bkdomain "ticket-booking-system/internal/domain/booking"
	ckdomain "ticket-booking-system/internal/domain/checkin"
	evdomain "ticket-booking-system/internal/domain/event"
	fndomain "ticket-booking-system/internal/domain/finance"
	orgdomain "ticket-booking-system/internal/domain/organizer"
	pmdomain "ticket-booking-system/internal/domain/payment"
	sfdomain "ticket-booking-system/internal/domain/staff"
	"ticket-booking-system/internal/domain/user"
)

// respondError maps application/domain errors to HTTP responses.
// Unknown errors are logged, and the client only sees a generic message.
func respondError(c *gin.Context, err error) {
	switch {
	// authentication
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

	// organizers
	case errors.Is(err, orgapp.ErrValidation):
		response.Error(c, http.StatusUnprocessableEntity, "validation_failed", err.Error())
	case errors.Is(err, orgdomain.ErrReasonRequired):
		response.Error(c, http.StatusUnprocessableEntity, "validation_failed", "a reason is required")
	case errors.Is(err, orgdomain.ErrNotFound):
		response.Error(c, http.StatusNotFound, "not_found", "organizer not found")
	case errors.Is(err, orgdomain.ErrAlreadyExists):
		response.Error(c, http.StatusConflict, "already_exists", "you already have an organizer profile")
	case errors.Is(err, orgdomain.ErrInvalidTransition):
		response.Error(c, http.StatusConflict, "invalid_state", err.Error())

	// events
	case errors.Is(err, eventapp.ErrValidation):
		response.Error(c, http.StatusUnprocessableEntity, "validation_failed", err.Error())
	case errors.Is(err, evdomain.ErrNotFound):
		response.Error(c, http.StatusNotFound, "not_found", "event not found")
	case errors.Is(err, evdomain.ErrForbidden):
		response.Error(c, http.StatusForbidden, "forbidden", "you do not own this event")
	case errors.Is(err, evdomain.ErrNoOrganizerProfile):
		response.Error(c, http.StatusForbidden, "organizer_profile_required", "create your organizer profile first")
	case errors.Is(err, evdomain.ErrOrganizerNotApproved):
		response.Error(c, http.StatusForbidden, "organizer_not_approved", "your organizer account must be approved before you can publish events")
	case errors.Is(err, evdomain.ErrNoTicketTypes), errors.Is(err, evdomain.ErrEventEnded):
		response.Error(c, http.StatusUnprocessableEntity, "validation_failed", err.Error())
	case errors.Is(err, evdomain.ErrInvalidTransition):
		response.Error(c, http.StatusConflict, "invalid_state", err.Error())
		// bookings
	case errors.Is(err, bookingapp.ErrValidation),
		errors.Is(err, bkdomain.ErrInvalidQuantity),
		errors.Is(err, bkdomain.ErrDuplicateItem),
		errors.Is(err, bkdomain.ErrTicketNotFound):
		response.Error(c, http.StatusUnprocessableEntity, "validation_failed", err.Error())
	case errors.Is(err, bkdomain.ErrNotFound):
		response.Error(c, http.StatusNotFound, "not_found", "booking not found")
	case errors.Is(err, bkdomain.ErrInsufficientStock):
		response.Error(c, http.StatusConflict, "insufficient_stock", "not enough tickets available")
	case errors.Is(err, bkdomain.ErrEventNotOnSale), errors.Is(err, bkdomain.ErrTicketNotOnSale):
		response.Error(c, http.StatusConflict, "not_on_sale", err.Error())
	case errors.Is(err, bkdomain.ErrInvalidTransition):
		response.Error(c, http.StatusConflict, "invalid_state", err.Error())
		// payments and tickets
	case errors.Is(err, paymentapp.ErrValidation), errors.Is(err, ticketapp.ErrValidation):
		response.Error(c, http.StatusUnprocessableEntity, "validation_failed", err.Error())
	case errors.Is(err, pmdomain.ErrNotFound):
		response.Error(c, http.StatusNotFound, "not_found", "payment not found")
	case errors.Is(err, pmdomain.ErrBookingNotPayable):
		response.Error(c, http.StatusConflict, "booking_not_payable", "this booking can no longer be paid")
	case errors.Is(err, pmdomain.ErrAlreadyFinal):
		response.Error(c, http.StatusConflict, "payment_already_completed", "payment was already completed with a different result")
	case errors.Is(err, pmdomain.ErrDuplicateRequest):
		response.Error(c, http.StatusConflict, "duplicate_request", "a payment for this booking is already in progress")
		// staff
	case errors.Is(err, checkinapp.ErrValidation):
		response.Error(c, http.StatusUnprocessableEntity, "validation_failed", err.Error())
	case errors.Is(err, checkinapp.ErrNotAuthorized):
		response.Error(c, http.StatusForbidden, "forbidden", err.Error())
	case errors.Is(err, ckdomain.ErrNotScanner):
		response.Error(c, http.StatusForbidden, "forbidden", "only scanner staff can validate tickets")
	case errors.Is(err, posapp.ErrValidation):
		response.Error(c, http.StatusUnprocessableEntity, "validation_failed", err.Error())
	case errors.Is(err, posapp.ErrNotAuthorized):
		response.Error(c, http.StatusForbidden, "forbidden", err.Error())
	case errors.Is(err, sfdomain.ErrWrongStaffType):
		response.Error(c, http.StatusForbidden, "forbidden", "only POS staff can record sales")
	case errors.Is(err, bkdomain.ErrDuplicateRequest):
		response.Error(c, http.StatusConflict, "duplicate_request", "this request is already being processed")
	case errors.Is(err, staffapp.ErrValidation):
		response.Error(c, http.StatusUnprocessableEntity, "validation_failed", err.Error())
	case errors.Is(err, sfdomain.ErrNotFound):
		response.Error(c, http.StatusNotFound, "not_found", "staff member not found")
	case errors.Is(err, sfdomain.ErrNotAssigned):
		response.Error(c, http.StatusNotFound, "not_found", "staff member is not assigned to this event")
	case errors.Is(err, sfdomain.ErrNoOrganizerProfile):
		response.Error(c, http.StatusForbidden, "organizer_profile_required", "create your organizer profile first")
	case errors.Is(err, sfdomain.ErrOrganizerNotApproved):
		response.Error(c, http.StatusForbidden, "organizer_not_approved", "your organizer account must be approved before you can manage staff")
	case errors.Is(err, sfdomain.ErrStaffInactive), errors.Is(err, sfdomain.ErrEventCancelled):
		response.Error(c, http.StatusConflict, "invalid_state", err.Error())
	// finance and payouts
	case errors.Is(err, financeapp.ErrValidation):
		response.Error(c, http.StatusUnprocessableEntity, "validation_failed", err.Error())
	case errors.Is(err, financeapp.ErrNotAuthorized):
		response.Error(c, http.StatusForbidden, "forbidden", err.Error())
	case errors.Is(err, financeapp.ErrOrganizerNotApproved):
		response.Error(c, http.StatusForbidden, "organizer_not_approved", err.Error())
	case errors.Is(err, fndomain.ErrAccountNotFound):
		response.Error(c, http.StatusNotFound, "not_found", "payout account not found")
	case errors.Is(err, fndomain.ErrPayoutNotFound):
		response.Error(c, http.StatusNotFound, "not_found", "payout request not found")
	case errors.Is(err, fndomain.ErrInsufficientFunds):
		response.Error(c, http.StatusConflict, "insufficient_funds", "not enough available balance")
	case errors.Is(err, fndomain.ErrNotPending):
		response.Error(c, http.StatusConflict, "invalid_state", "payout request is no longer pending")
	case errors.Is(err, fndomain.ErrDuplicateRequest):
		response.Error(c, http.StatusConflict, "duplicate_request", "this payout request is already being processed")
	case errors.Is(err, fndomain.ErrKeyReused):
		response.Error(c, http.StatusUnprocessableEntity, "idempotency_key_reused", "this Idempotency-Key was used with a different request")
	case errors.Is(err, dashapp.ErrNoProfile):
		response.Error(c, http.StatusForbidden, "profile_required", "no organizer or staff profile exists for this account")
	default:
		log.Printf("internal error: %v", err)
		response.Error(c, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}

// parseIDParam reads the :id path parameter, replying 400 if it is not a UUID.
func parseIDParam(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "invalid_id", "id must be a valid UUID")
		return uuid.Nil, false
	}
	return id, true
}

// currentUserID reads the authenticated user's id, replying 401 if missing.
func currentUserID(c *gin.Context) (uuid.UUID, bool) {
	id, ok := middleware.UserIDFrom(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "unauthorized", "authentication required")

		return uuid.Nil, false
	}
	return id, true
}
