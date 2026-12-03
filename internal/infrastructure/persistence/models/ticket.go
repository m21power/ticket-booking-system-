package models

import (
	"time"

	"github.com/google/uuid"
)

type TicketStatus string

const (
	TicketActive    TicketStatus = "ACTIVE"
	TicketUsed      TicketStatus = "USED"
	TicketCancelled TicketStatus = "CANCELLED"
)

type CheckinStatus string

const (
	CheckinSuccess  CheckinStatus = "SUCCESS"
	CheckinRejected CheckinStatus = "REJECTED"
)

type Ticket struct {
	ID            uuid.UUID    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	BookingItemID uuid.UUID    `gorm:"type:uuid;not null;index"`
	TicketNumber  string       `gorm:"size:60;not null;uniqueIndex"`
	QRTokenHash   string       `gorm:"size:255;not null;uniqueIndex"`
	Status        TicketStatus `gorm:"type:varchar(20);not null;default:ACTIVE"`
	IssuedAt      time.Time    `gorm:"not null"`
	UsedAt        *time.Time
	CancelledAt   *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time

	BookingItem BookingItem       `gorm:"foreignKey:BookingItemID;constraint:OnDelete:RESTRICT"`
	Redemption  *TicketRedemption `gorm:"foreignKey:TicketID"`
}

type TicketCheckinAttempt struct {
	ID               uuid.UUID     `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	TicketID         *uuid.UUID    `gorm:"type:uuid;index"`
	ScannerStaffID   uuid.UUID     `gorm:"type:uuid;not null;index"`
	Status           CheckinStatus `gorm:"type:varchar(20);not null"`
	ScannedTokenHash *string       `gorm:"size:255"`
	RejectionReason  *string       `gorm:"type:text"`
	ScannedAt        time.Time     `gorm:"not null;index"`

	Ticket  *Ticket        `gorm:"foreignKey:TicketID;constraint:OnDelete:SET NULL"`
	Scanner OrganizerStaff `gorm:"foreignKey:ScannerStaffID;constraint:OnDelete:RESTRICT"`
}

type TicketRedemption struct {
	ID             uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	TicketID       uuid.UUID `gorm:"type:uuid;not null;uniqueIndex"`
	ScannerStaffID uuid.UUID `gorm:"type:uuid;not null"`
	RedeemedAt     time.Time `gorm:"not null"`

	Ticket  Ticket         `gorm:"foreignKey:TicketID;constraint:OnDelete:RESTRICT"`
	Scanner OrganizerStaff `gorm:"foreignKey:ScannerStaffID;constraint:OnDelete:RESTRICT"`
}

func (Ticket) TableName() string               { return "tickets" }
func (TicketCheckinAttempt) TableName() string { return "ticket_checkin_attempts" }
func (TicketRedemption) TableName() string     { return "ticket_redemptions" }
