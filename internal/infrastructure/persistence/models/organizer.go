package models

import (
	"time"

	"github.com/google/uuid"
)

type OrganizerStatus string

const (
	OrganizerPending   OrganizerStatus = "PENDING"
	OrganizerApproved  OrganizerStatus = "APPROVED"
	OrganizerRejected  OrganizerStatus = "REJECTED"
	OrganizerSuspended OrganizerStatus = "SUSPENDED"
)

type StaffType string

const (
	StaffPOS     StaffType = "POS"
	StaffScanner StaffType = "SCANNER"
)

type Organizer struct {
	ID              uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	OwnerUserID     uuid.UUID       `gorm:"type:uuid;not null;uniqueIndex"`
	Name            string          `gorm:"size:200;not null"`
	Description     *string         `gorm:"type:text"`
	ContactEmail    *string         `gorm:"size:255"`
	ContactPhone    *string         `gorm:"size:30"`
	Status          OrganizerStatus `gorm:"type:varchar(20);not null;default:PENDING"`
	ApprovedBy      *uuid.UUID      `gorm:"type:uuid"`
	ApprovedAt      *time.Time
	RejectionReason *string `gorm:"type:text"`
	CreatedAt       time.Time
	UpdatedAt       time.Time

	Owner    User  `gorm:"foreignKey:OwnerUserID;constraint:OnDelete:RESTRICT"`
	Approver *User `gorm:"foreignKey:ApprovedBy;constraint:OnDelete:SET NULL"`
}

type OrganizerStaff struct {
	ID          uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	OrganizerID uuid.UUID `gorm:"type:uuid;not null;index"`
	UserID      uuid.UUID `gorm:"type:uuid;not null;uniqueIndex"`
	StaffType   StaffType `gorm:"type:varchar(20);not null"`
	CreatedBy   uuid.UUID `gorm:"type:uuid;not null"`
	Active      bool      `gorm:"not null;default:true"`
	CreatedAt   time.Time
	UpdatedAt   time.Time

	Organizer Organizer `gorm:"foreignKey:OrganizerID;constraint:OnDelete:CASCADE"`
	User      User      `gorm:"foreignKey:UserID;constraint:OnDelete:RESTRICT"`
	Creator   User      `gorm:"foreignKey:CreatedBy;constraint:OnDelete:RESTRICT"`
}

func (Organizer) TableName() string {
	return "organizers"
}

func (OrganizerStaff) TableName() string {
	return "organizer_staff"
}
