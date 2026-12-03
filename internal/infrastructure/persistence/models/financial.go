package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type PayoutStatus string

const (
	PayoutPending   PayoutStatus = "PENDING"
	PayoutApproved  PayoutStatus = "APPROVED"
	PayoutRejected  PayoutStatus = "REJECTED"
	PayoutCancelled PayoutStatus = "CANCELLED"
)

type FinancialEntryType string

const (
	EntrySaleCredit       FinancialEntryType = "SALE_CREDIT"
	EntryPayoutDebit      FinancialEntryType = "PAYOUT_DEBIT"
	EntryRefundDebit      FinancialEntryType = "REFUND_DEBIT"
	EntryAdjustmentCredit FinancialEntryType = "ADJUSTMENT_CREDIT"
	EntryAdjustmentDebit  FinancialEntryType = "ADJUSTMENT_DEBIT"
)

type PayoutTransactionStatus string

const (
	PayoutTransactionPending   PayoutTransactionStatus = "PENDING"
	PayoutTransactionCompleted PayoutTransactionStatus = "COMPLETED"
	PayoutTransactionFailed    PayoutTransactionStatus = "FAILED"
)

type PayoutAccount struct {
	ID                     uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	OrganizerID            uuid.UUID `gorm:"type:uuid;not null;index"`
	AccountName            string    `gorm:"size:150;not null"`
	BankName               string    `gorm:"size:150;not null"`
	AccountNumberEncrypted string    `gorm:"type:text;not null"`
	Last4                  string    `gorm:"size:4;not null"`
	IsDefault              bool      `gorm:"not null;default:false"`
	IsActive               bool      `gorm:"not null;default:true"`
	CreatedAt              time.Time
	UpdatedAt              time.Time

	Organizer Organizer `gorm:"foreignKey:OrganizerID;constraint:OnDelete:CASCADE"`
}

type PlatformFeeSetting struct {
	ID             uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	FeePercentage  decimal.Decimal `gorm:"type:numeric(5,2);not null"`
	IsActive       bool            `gorm:"not null;default:true;index"`
	EffectiveFrom  time.Time       `gorm:"not null"`
	EffectiveUntil *time.Time
	CreatedBy      uuid.UUID `gorm:"type:uuid;not null"`
	CreatedAt      time.Time

	Creator User `gorm:"foreignKey:CreatedBy;constraint:OnDelete:RESTRICT"`
}

type SaleFinancial struct {
	ID                    uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	BookingID             uuid.UUID       `gorm:"type:uuid;not null;uniqueIndex"`
	OrganizerID           uuid.UUID       `gorm:"type:uuid;not null;index"`
	GrossAmount           decimal.Decimal `gorm:"type:numeric(12,2);not null"`
	PlatformFeePercentage decimal.Decimal `gorm:"type:numeric(5,2);not null"`
	PlatformFeeAmount     decimal.Decimal `gorm:"type:numeric(12,2);not null"`
	OrganizerNetAmount    decimal.Decimal `gorm:"type:numeric(12,2);not null"`
	Currency              string          `gorm:"size:3;not null;default:ETB"`
	CreatedAt             time.Time

	Booking   Booking   `gorm:"foreignKey:BookingID;constraint:OnDelete:RESTRICT"`
	Organizer Organizer `gorm:"foreignKey:OrganizerID;constraint:OnDelete:RESTRICT"`
}

type FinancialTransaction struct {
	ID              uuid.UUID          `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	OrganizerID     uuid.UUID          `gorm:"type:uuid;not null;index"`
	BookingID       *uuid.UUID         `gorm:"type:uuid;index"`
	PayoutRequestID *uuid.UUID         `gorm:"type:uuid;index"`
	EntryType       FinancialEntryType `gorm:"type:varchar(30);not null"`
	Amount          decimal.Decimal    `gorm:"type:numeric(12,2);not null"`
	Currency        string             `gorm:"size:3;not null;default:ETB"`
	Description     *string            `gorm:"type:text"`
	IdempotencyKey  string             `gorm:"size:120;not null;uniqueIndex"`
	CreatedAt       time.Time

	Organizer     Organizer      `gorm:"foreignKey:OrganizerID;constraint:OnDelete:RESTRICT"`
	Booking       *Booking       `gorm:"foreignKey:BookingID;constraint:OnDelete:RESTRICT"`
	PayoutRequest *PayoutRequest `gorm:"foreignKey:PayoutRequestID;constraint:OnDelete:RESTRICT"`
}

type PayoutRequest struct {
	IdempotencyKey  *string         `gorm:"size:120"`
	ID              uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	OrganizerID     uuid.UUID       `gorm:"type:uuid;not null;index"`
	PayoutAccountID uuid.UUID       `gorm:"type:uuid;not null"`
	RequestedAmount decimal.Decimal `gorm:"type:numeric(12,2);not null"`
	Currency        string          `gorm:"size:3;not null;default:ETB"`
	Status          PayoutStatus    `gorm:"type:varchar(20);not null;default:PENDING;index"`
	RequestedAt     time.Time       `gorm:"not null"`
	ReviewedBy      *uuid.UUID      `gorm:"type:uuid"`
	ReviewedAt      *time.Time
	AdminNotes      *string `gorm:"type:text"`
	CreatedAt       time.Time
	UpdatedAt       time.Time

	Organizer     Organizer           `gorm:"foreignKey:OrganizerID;constraint:OnDelete:RESTRICT"`
	PayoutAccount PayoutAccount       `gorm:"foreignKey:PayoutAccountID;constraint:OnDelete:RESTRICT"`
	Reviewer      *User               `gorm:"foreignKey:ReviewedBy;constraint:OnDelete:SET NULL"`
	Transactions  []PayoutTransaction `gorm:"foreignKey:PayoutRequestID"`
}

type PayoutTransaction struct {
	ID                   uuid.UUID               `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	PayoutRequestID      uuid.UUID               `gorm:"type:uuid;not null;uniqueIndex"`
	TransactionReference string                  `gorm:"size:100;not null;uniqueIndex"`
	Amount               decimal.Decimal         `gorm:"type:numeric(12,2);not null"`
	Status               PayoutTransactionStatus `gorm:"type:varchar(20);not null;default:PENDING"`
	ProcessedAt          *time.Time
	FailureReason        *string `gorm:"type:text"`
	CreatedAt            time.Time

	PayoutRequest PayoutRequest `gorm:"foreignKey:PayoutRequestID;constraint:OnDelete:RESTRICT"`
}

func (PayoutAccount) TableName() string        { return "payout_accounts" }
func (PlatformFeeSetting) TableName() string   { return "platform_fee_settings" }
func (SaleFinancial) TableName() string        { return "sale_financials" }
func (FinancialTransaction) TableName() string { return "financial_transactions" }
func (PayoutRequest) TableName() string        { return "payout_requests" }
func (PayoutTransaction) TableName() string    { return "payout_transactions" }
