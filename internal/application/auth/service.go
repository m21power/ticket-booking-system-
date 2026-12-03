package auth

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"ticket-booking-system/internal/domain/user"
)

// Errors the HTTP layer will map to status codes.
var (
	ErrValidation          = errors.New("validation failed")
	ErrInvalidCredentials  = errors.New("invalid phone or password")
	ErrAccountDisabled     = errors.New("account is disabled")
	ErrInvalidRefreshToken = errors.New("invalid or expired refresh token")
)

// Small interfaces describing what this service needs.
type PasswordHasher interface {
	Hash(plain string) (string, error)
	Compare(hash, plain string) bool
}

type AccessTokenIssuer interface {
	Generate(userID uuid.UUID, role user.Role) (string, time.Time, error)
}

type TokenGenerator interface {
	Generate() (string, error)
	Hash(raw string) string
}

type TxManager interface {
	WithinTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}

type Service struct {
	users      user.Repository
	tokens     user.RefreshTokenRepository
	hasher     PasswordHasher
	access     AccessTokenIssuer
	gen        TokenGenerator
	tx         TxManager
	refreshTTL time.Duration
	now        func() time.Time
}

func NewService(
	users user.Repository,
	tokens user.RefreshTokenRepository,
	hasher PasswordHasher,
	access AccessTokenIssuer,
	gen TokenGenerator,
	tx TxManager,
	refreshTTL time.Duration,
) *Service {
	return &Service{
		users: users, tokens: tokens, hasher: hasher, access: access,
		gen: gen, tx: tx, refreshTTL: refreshTTL, now: time.Now,
	}
}

var phoneRe = regexp.MustCompile(`^\+?[0-9]{9,15}$`)

func (s *Service) Register(ctx context.Context, in RegisterInput) (*AuthResult, error) {
	if err := validateRegister(&in); err != nil {
		return nil, err
	}

	hash, err := s.hasher.Hash(in.Password)
	if err != nil {
		return nil, err
	}

	phone := in.Phone
	u := &user.User{
		FullName:     in.FullName,
		Phone:        &phone,
		PasswordHash: hash,
		Role:         in.Role,
		Active:       true,
	}

	var result *AuthResult
	err = s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		// A duplicate phone surfaces as user.ErrAlreadyExists from the unique index.
		if err := s.users.Create(ctx, u); err != nil {
			return err
		}
		tokens, err := s.issueTokens(ctx, u, in.DeviceInfo, in.IPAddress)
		if err != nil {
			return err
		}
		result = &AuthResult{User: u, Tokens: tokens}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Service) Login(ctx context.Context, in LoginInput) (*AuthResult, error) {
	phone := normalizePhone(in.Phone)

	u, err := s.users.GetByPhone(ctx, phone)
	if err != nil {
		if errors.Is(err, user.ErrNotFound) {
			return nil, ErrInvalidCredentials // same error as a wrong password
		}
		return nil, err
	}
	if !s.hasher.Compare(u.PasswordHash, in.Password) {
		return nil, ErrInvalidCredentials
	}
	if !u.Active {
		return nil, ErrAccountDisabled
	}

	tokens, err := s.issueTokens(ctx, u, in.DeviceInfo, in.IPAddress)
	if err != nil {
		return nil, err
	}
	return &AuthResult{User: u, Tokens: tokens}, nil
}

// Refresh rotates the refresh token: the old one is revoked, a new pair is issued.
func (s *Service) Refresh(ctx context.Context, rawToken, deviceInfo, ip string) (*AuthResult, error) {
	old, err := s.tokens.GetByHash(ctx, s.gen.Hash(rawToken))
	if err != nil {
		if errors.Is(err, user.ErrRefreshTokenNotFound) {
			return nil, ErrInvalidRefreshToken
		}
		return nil, err
	}

	// A revoked token being used again suggests theft: end all of this user's sessions.
	// This happens outside the transaction below so it is not rolled back.
	if old.RevokedAt != nil {
		_ = s.tokens.RevokeAllForUser(ctx, old.UserID)
		return nil, ErrInvalidRefreshToken
	}
	if !old.ExpiresAt.After(s.now()) {
		return nil, ErrInvalidRefreshToken
	}

	var result *AuthResult
	err = s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.tokens.Revoke(ctx, old.ID); err != nil {
			if errors.Is(err, user.ErrRefreshTokenAlreadyRevoked) {
				return ErrInvalidRefreshToken // lost a race with a parallel request
			}
			return err
		}
		u, err := s.users.GetByID(ctx, old.UserID)
		if err != nil {
			if errors.Is(err, user.ErrNotFound) {
				return ErrInvalidRefreshToken
			}
			return err
		}
		if !u.Active {
			return ErrAccountDisabled
		}
		tokens, err := s.issueTokens(ctx, u, deviceInfo, ip)
		if err != nil {
			return err
		}
		result = &AuthResult{User: u, Tokens: tokens}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// Logout revokes one refresh token. It is idempotent: unknown or already-revoked tokens are not errors.
func (s *Service) Logout(ctx context.Context, rawToken string) error {
	t, err := s.tokens.GetByHash(ctx, s.gen.Hash(rawToken))
	if err != nil {
		if errors.Is(err, user.ErrRefreshTokenNotFound) {
			return nil
		}
		return err
	}
	if err := s.tokens.Revoke(ctx, t.ID); err != nil && !errors.Is(err, user.ErrRefreshTokenAlreadyRevoked) {
		return err
	}
	return nil
}

func (s *Service) Me(ctx context.Context, userID uuid.UUID) (*user.User, error) {
	return s.users.GetByID(ctx, userID)
}

// issueTokens creates an access token and stores a new refresh token (hash only).
func (s *Service) issueTokens(ctx context.Context, u *user.User, device, ip string) (TokenPair, error) {
	accessToken, expiresAt, err := s.access.Generate(u.ID, u.Role)
	if err != nil {
		return TokenPair{}, err
	}

	raw, err := s.gen.Generate()
	if err != nil {
		return TokenPair{}, err
	}

	rt := &user.RefreshToken{
		UserID:     u.ID,
		TokenHash:  s.gen.Hash(raw),
		ExpiresAt:  s.now().Add(s.refreshTTL),
		DeviceInfo: strPtr(device),
		IPAddress:  strPtr(ip),
	}
	if err := s.tokens.Create(ctx, rt); err != nil {
		return TokenPair{}, err
	}
	return TokenPair{AccessToken: accessToken, RefreshToken: raw, ExpiresAt: expiresAt}, nil
}

func validateRegister(in *RegisterInput) error {
	in.FullName = strings.TrimSpace(in.FullName)
	in.Phone = normalizePhone(in.Phone)

	if in.FullName == "" || len(in.FullName) > 150 {
		return fmt.Errorf("%w: full name is required (max 150 characters)", ErrValidation)
	}
	if !phoneRe.MatchString(in.Phone) {
		return fmt.Errorf("%w: phone must be 9-15 digits, optionally starting with +", ErrValidation)
	}
	if len(in.Password) < 8 || len(in.Password) > 72 {
		return fmt.Errorf("%w: password must be 8-72 characters", ErrValidation)
	}

	switch in.Role {
	case "":
		in.Role = user.RoleAttendee
	case user.RoleAttendee, user.RoleOrganizer:
	default:
		return fmt.Errorf("%w: role must be ATTENDEE or ORGANIZER", ErrValidation)
	}
	return nil
}

func normalizePhone(p string) string {
	return strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(p))
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
