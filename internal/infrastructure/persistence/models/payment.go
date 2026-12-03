package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type PaymentMethod string

const (
	PaymentSimulatedOnline PaymentMethod = "SIMULATED_ONLINE"
	PaymentCash            PaymentMethod = "CASH"
)

type PaymentStatus string

const (
	PaymentPending  PaymentStatus = "PENDING"
	PaymentSuccess  PaymentStatus = "SUCCESS"
	PaymentFailed   PaymentStatus = "FAILED"
	PaymentRefunded PaymentStatus = "REFUNDED"
)

type Payment struct {
	ID                   uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	BookingID            uuid.UUID       `gorm:"type:uuid;not null;index"`
	PaymentReference     string          `gorm:"size:60;not null;uniqueIndex"`
	Method               PaymentMethod   `gorm:"type:varchar(30);not null"`
	Status               PaymentStatus   `gorm:"type:varchar(20);not null;default:PENDING"`
	Amount               decimal.Decimal `gorm:"type:numeric(12,2);not null"`
	Currency             string          `gorm:"size:3;not null;default:ETB"`
	IdempotencyKey       *string         `gorm:"size:100;uniqueIndex"`
	TransactionReference *string         `gorm:"size:100;uniqueIndex"`
	FailureReason        *string         `gorm:"type:text"`
	PaidAt               *time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time

	Booking Booking `gorm:"foreignKey:BookingID;constraint:OnDelete:RESTRICT"`
}

func (Payment) TableName() string { return "payments" }
