package user

import "errors"

var (
	ErrNotFound      = errors.New("user not found")
	ErrAlreadyExists = errors.New("user already exists")

	ErrRefreshTokenNotFound       = errors.New("refresh token not found")
	ErrRefreshTokenAlreadyRevoked = errors.New("refresh token already revoked")
)
