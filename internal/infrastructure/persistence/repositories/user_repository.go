package repositories

import (
	"context"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"ticket-booking-system/internal/domain/user"
	"ticket-booking-system/internal/infrastructure/persistence/models"
	"ticket-booking-system/internal/infrastructure/persistence/postgres"
)

var _ user.Repository = (*UserRepository)(nil)

type UserRepository struct {
	db *gorm.DB
}

func NewUserRepository(db *gorm.DB) *UserRepository {
	return &UserRepository{db: db}
}

func (r *UserRepository) Create(ctx context.Context, u *user.User) error {
	if u.ID == uuid.Nil {
		u.ID = uuid.New()
	}
	m := userToModel(u)

	if err := postgres.DBFromContext(ctx, r.db).Create(m).Error; err != nil {
		if isUniqueViolation(err) {
			return user.ErrAlreadyExists
		}
		return err
	}

	u.CreatedAt = m.CreatedAt
	u.UpdatedAt = m.UpdatedAt
	return nil
}

func (r *UserRepository) GetByID(ctx context.Context, id uuid.UUID) (*user.User, error) {
	var m models.User
	if err := postgres.DBFromContext(ctx, r.db).First(&m, "id = ?", id).Error; err != nil {
		if isNotFound(err) {
			return nil, user.ErrNotFound
		}
		return nil, err
	}
	return userToDomain(&m), nil
}

func (r *UserRepository) GetByPhone(ctx context.Context, phone string) (*user.User, error) {
	var m models.User
	if err := postgres.DBFromContext(ctx, r.db).First(&m, "phone = ?", phone).Error; err != nil {
		if isNotFound(err) {
			return nil, user.ErrNotFound
		}
		return nil, err
	}
	return userToDomain(&m), nil
}

// --- mapping between domain and GORM models ---

func userToModel(u *user.User) *models.User {
	return &models.User{
		ID:              u.ID,
		FullName:        u.FullName,
		Email:           u.Email,
		Phone:           u.Phone,
		PasswordHash:    u.PasswordHash,
		Role:            models.UserRole(u.Role),
		Active:          u.Active,
		EmailVerifiedAt: u.EmailVerifiedAt,
		PhoneVerifiedAt: u.PhoneVerifiedAt,
	}
}

func userToDomain(m *models.User) *user.User {
	return &user.User{
		ID:              m.ID,
		FullName:        m.FullName,
		Email:           m.Email,
		Phone:           m.Phone,
		PasswordHash:    m.PasswordHash,
		Role:            user.Role(m.Role),
		Active:          m.Active,
		EmailVerifiedAt: m.EmailVerifiedAt,
		PhoneVerifiedAt: m.PhoneVerifiedAt,
		CreatedAt:       m.CreatedAt,
		UpdatedAt:       m.UpdatedAt,
	}
}
