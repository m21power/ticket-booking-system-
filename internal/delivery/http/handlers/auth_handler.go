package handlers

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"ticket-booking-system/internal/application/auth"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/delivery/http/response"
	"ticket-booking-system/internal/domain/user"
)

// ---------- request DTOs ----------
// No "binding:required" tags: missing fields are caught by the service
// and reported as 422. Only malformed JSON is a 400.

type registerRequest struct {
	FullName string `json:"full_name"`
	Phone    string `json:"phone"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

type loginRequest struct {
	Phone    string `json:"phone"`
	Password string `json:"password"`
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

type userResponse struct {
	ID        string    `json:"id"`
	FullName  string    `json:"full_name"`
	Phone     *string   `json:"phone"`
	Email     *string   `json:"email"`
	Role      string    `json:"role"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"created_at"`
}

type tokenResponse struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	TokenType    string    `json:"token_type"`
	ExpiresAt    time.Time `json:"expires_at"`
}

type authResponse struct {
	User   userResponse  `json:"user"`
	Tokens tokenResponse `json:"tokens"`
}

func toUserResponse(u *user.User) userResponse {
	return userResponse{
		ID: u.ID.String(), FullName: u.FullName, Phone: u.Phone, Email: u.Email,
		Role: string(u.Role), Active: u.Active, CreatedAt: u.CreatedAt,
	}
}

func toAuthResponse(r *auth.AuthResult) authResponse {
	return authResponse{
		User: toUserResponse(r.User),
		Tokens: tokenResponse{
			AccessToken:  r.Tokens.AccessToken,
			RefreshToken: r.Tokens.RefreshToken,
			TokenType:    "Bearer",
			ExpiresAt:    r.Tokens.ExpiresAt,
		},
	}
}

// ---------- handler ----------

type AuthHandler struct {
	svc *auth.Service
}

func NewAuthHandler(svc *auth.Service) *AuthHandler {
	return &AuthHandler{svc: svc}
}

func (h *AuthHandler) Register(c *gin.Context) {
	var req registerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
		return
	}
	res, err := h.svc.Register(c.Request.Context(), auth.RegisterInput{
		FullName:   req.FullName,
		Phone:      req.Phone,
		Password:   req.Password,
		Role:       user.Role(req.Role),
		DeviceInfo: c.Request.UserAgent(),
		IPAddress:  c.ClientIP(),
	})
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusCreated, toAuthResponse(res))
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
		return
	}
	res, err := h.svc.Login(c.Request.Context(), auth.LoginInput{
		Phone:      req.Phone,
		Password:   req.Password,
		DeviceInfo: c.Request.UserAgent(),
		IPAddress:  c.ClientIP(),
	})
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, toAuthResponse(res))
}

func (h *AuthHandler) Refresh(c *gin.Context) {
	var req refreshRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
		return
	}
	res, err := h.svc.Refresh(c.Request.Context(), req.RefreshToken, c.Request.UserAgent(), c.ClientIP())
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, toAuthResponse(res))
}

func (h *AuthHandler) Logout(c *gin.Context) {
	var req refreshRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
		return
	}
	if err := h.svc.Logout(c.Request.Context(), req.RefreshToken); err != nil {
		respondError(c, err)
		return
	}
	response.NoContent(c)
}

func (h *AuthHandler) Me(c *gin.Context) {
	id, ok := middleware.UserIDFrom(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	u, err := h.svc.Me(c.Request.Context(), id)
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, toUserResponse(u))
}
