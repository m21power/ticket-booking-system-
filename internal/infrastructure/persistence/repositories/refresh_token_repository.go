package repositories

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"ticket-booking-system/internal/domain/user"
	"ticket-booking-system/internal/infrastructure/persistence/models"
	"ticket-booking-system/internal/infrastructure/persistence/postgres"
)

var _ user.RefreshTokenRepository = (*RefreshTokenRepository)(nil)

type RefreshTokenRepository struct {
	db *gorm.DB
}

func NewRefreshTokenRepository(db *gorm.DB) *RefreshTokenRepository {
	return &RefreshTokenRepository{db: db}
}

func (r *RefreshTokenRepository) Create(ctx context.Context, t *user.RefreshToken) error {
	if t.ID == uuid.Nil {
		t.ID = uuid.New()
	}
	m := &models.RefreshToken{
		ID:         t.ID,
		UserID:     t.UserID,
		TokenHash:  t.TokenHash,
		ExpiresAt:  t.ExpiresAt,
		RevokedAt:  t.RevokedAt,
		DeviceInfo: t.DeviceInfo,
		IPAddress:  t.IPAddress,
	}
	// Omit associations so GORM never tries to insert the empty User struct.
	if err := postgres.DBFromContext(ctx, r.db).Omit(clause.Associations).Create(m).Error; err != nil {
		return err
	}
	t.CreatedAt = m.CreatedAt
	return nil
}

func (r *RefreshTokenRepository) GetByHash(ctx context.Context, hash string) (*user.RefreshToken, error) {
	var m models.RefreshToken
	if err := postgres.DBFromContext(ctx, r.db).First(&m, "token_hash = ?", hash).Error; err != nil {
		if isNotFound(err) {
			return nil, user.ErrRefreshTokenNotFound
		}
		return nil, err
	}
	return &user.RefreshToken{
		ID:         m.ID,
		UserID:     m.UserID,
		TokenHash:  m.TokenHash,
		ExpiresAt:  m.ExpiresAt,
		RevokedAt:  m.RevokedAt,
		DeviceInfo: m.DeviceInfo,
		IPAddress:  m.IPAddress,
		CreatedAt:  m.CreatedAt,
	}, nil
}

func (r *RefreshTokenRepository) Revoke(ctx context.Context, id uuid.UUID) error {
	// The "revoked_at IS NULL" condition makes this atomic: only one caller can win.
	res := postgres.DBFromContext(ctx, r.db).
		Model(&models.RefreshToken{}).
		Where("id = ? AND revoked_at IS NULL", id).
		Update("revoked_at", time.Now())
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return user.ErrRefreshTokenAlreadyRevoked
	}
	return nil
}

func (r *RefreshTokenRepository) RevokeAllForUser(ctx context.Context, userID uuid.UUID) error {
	return postgres.DBFromContext(ctx, r.db).
		Model(&models.RefreshToken{}).
		Where("user_id = ? AND revoked_at IS NULL", userID).
		Update("revoked_at", time.Now()).Error
}
