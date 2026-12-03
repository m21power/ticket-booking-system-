package models

import (
	"time"

	"github.com/google/uuid"
)

type AuditLog struct {
	ID          uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	ActorUserID *uuid.UUID `gorm:"type:uuid;index"`
	Action      string     `gorm:"size:120;not null"`
	EntityType  string     `gorm:"size:100;not null"`
	EntityID    *uuid.UUID `gorm:"type:uuid;index"`
	OldValues   []byte     `gorm:"type:jsonb"`
	NewValues   []byte     `gorm:"type:jsonb"`
	IPAddress   *string    `gorm:"size:45"`
	CreatedAt   time.Time  `gorm:"not null;index"`

	Actor *User `gorm:"foreignKey:ActorUserID;constraint:OnDelete:SET NULL"`
}

func (AuditLog) TableName() string { return "audit_logs" }
