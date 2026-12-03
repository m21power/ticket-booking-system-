package auth

import (
	"time"

	"ticket-booking-system/internal/domain/user"
)

type RegisterInput struct {
	FullName   string
	Phone      string
	Password   string
	Role       user.Role // empty means ATTENDEE
	DeviceInfo string
	IPAddress  string
}

type LoginInput struct {
	Phone      string
	Password   string
	DeviceInfo string
	IPAddress  string
}

type TokenPair struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time // access token expiry
}

type AuthResult struct {
	User   *user.User
	Tokens TokenPair
}
