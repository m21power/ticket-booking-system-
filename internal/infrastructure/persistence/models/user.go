package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type UserRole string

const (
	RoleAdmin     UserRole = "ADMIN"
	RoleOrganizer UserRole = "ORGANIZER"
	RoleAttendee  UserRole = "ATTENDEE"
	RolePOS       UserRole = "POS"
	RoleScanner   UserRole = "SCANNER"
)

type User struct {
	ID              uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	FullName        string    `gorm:"size:150;not null"`
	Email           *string   `gorm:"size:255;uniqueIndex"`
	Phone           *string   `gorm:"size:30;uniqueIndex"`
	PasswordHash    string    `gorm:"not null"`
	Role            UserRole  `gorm:"type:varchar(20);not null;default:ATTENDEE"`
	Active          bool      `gorm:"not null;default:true"`
	EmailVerifiedAt *time.Time
	PhoneVerifiedAt *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
	DeletedAt       gorm.DeletedAt `gorm:"index"`
}

type RefreshToken struct {
	ID         uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	UserID     uuid.UUID `gorm:"type:uuid;not null;index"`
	TokenHash  string    `gorm:"not null;uniqueIndex"`
	ExpiresAt  time.Time `gorm:"not null"`
	RevokedAt  *time.Time
	DeviceInfo *string `gorm:"type:text"`
	IPAddress  *string `gorm:"size:45"`
	CreatedAt  time.Time

	User User `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
}

func (User) TableName() string {
	return "users"
}

func (RefreshToken) TableName() string {
	return "refresh_tokens"
}
