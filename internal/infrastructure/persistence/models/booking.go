package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type SalesChannel string

const (
	SalesChannelOnline SalesChannel = "ONLINE"
	SalesChannelPOS    SalesChannel = "POS"
)

type BookingStatus string

const (
	BookingPending   BookingStatus = "PENDING"
	BookingConfirmed BookingStatus = "CONFIRMED"
	BookingFailed    BookingStatus = "FAILED"
	BookingCancelled BookingStatus = "CANCELLED"
	BookingExpired   BookingStatus = "EXPIRED"
	BookingRefunded  BookingStatus = "REFUNDED"
)

type Booking struct {
	ID                   uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	BookingReference     string          `gorm:"size:50;not null;uniqueIndex"`
	AttendeeUserID       *uuid.UUID      `gorm:"type:uuid;index"`
	EventID              uuid.UUID       `gorm:"type:uuid;not null;index"`
	SalesChannel         SalesChannel    `gorm:"type:varchar(20);not null"`
	SoldByStaffID        *uuid.UUID      `gorm:"type:uuid;index"`
	CustomerName         string          `gorm:"size:150;not null"`
	CustomerPhone        *string         `gorm:"size:30"`
	CustomerEmail        *string         `gorm:"size:255"`
	Status               BookingStatus   `gorm:"type:varchar(20);not null;default:PENDING"`
	Subtotal             decimal.Decimal `gorm:"type:numeric(12,2);not null"`
	TotalAmount          decimal.Decimal `gorm:"type:numeric(12,2);not null"`
	Currency             string          `gorm:"size:3;not null;default:ETB"`
	ReservationExpiresAt *time.Time
	IdempotencyKey       *string `gorm:"size:100;uniqueIndex"`
	ConfirmedAt          *time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time

	Attendee *User           `gorm:"foreignKey:AttendeeUserID;constraint:OnDelete:SET NULL"`
	Event    Event           `gorm:"foreignKey:EventID;constraint:OnDelete:RESTRICT"`
	SoldBy   *OrganizerStaff `gorm:"foreignKey:SoldByStaffID;constraint:OnDelete:SET NULL"`
	Items    []BookingItem   `gorm:"foreignKey:BookingID"`
	Payments []Payment       `gorm:"foreignKey:BookingID"`
}

type BookingItem struct {
	ID           uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	BookingID    uuid.UUID       `gorm:"type:uuid;not null;uniqueIndex:idx_booking_ticket_type,priority:1"`
	TicketTypeID uuid.UUID       `gorm:"type:uuid;not null;uniqueIndex:idx_booking_ticket_type,priority:2"`
	Quantity     int             `gorm:"not null"`
	UnitPrice    decimal.Decimal `gorm:"type:numeric(12,2);not null"`
	Subtotal     decimal.Decimal `gorm:"type:numeric(12,2);not null"`
	CreatedAt    time.Time

	Booking    Booking    `gorm:"foreignKey:BookingID;constraint:OnDelete:CASCADE"`
	TicketType TicketType `gorm:"foreignKey:TicketTypeID;constraint:OnDelete:RESTRICT"`
	Tickets    []Ticket   `gorm:"foreignKey:BookingItemID"`
}

func (Booking) TableName() string     { return "bookings" }
func (BookingItem) TableName() string { return "booking_items" }
