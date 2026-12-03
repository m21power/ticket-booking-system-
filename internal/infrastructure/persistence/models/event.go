package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type EventStatus string

const (
	EventDraft     EventStatus = "DRAFT"
	EventPublished EventStatus = "PUBLISHED"
	EventCancelled EventStatus = "CANCELLED"
)

type Event struct {
	ID          uuid.UUID   `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	OrganizerID uuid.UUID   `gorm:"type:uuid;not null;index"`
	Title       string      `gorm:"size:200;not null"`
	Description *string     `gorm:"type:text"`
	Category    *string     `gorm:"size:100"`
	Venue       string      `gorm:"size:255;not null"`
	Address     *string     `gorm:"type:text"`
	StartsAt    time.Time   `gorm:"not null"`
	EndsAt      time.Time   `gorm:"not null"`
	ImageURL    *string     `gorm:"size:2048"`
	Status      EventStatus `gorm:"type:varchar(20);not null;default:DRAFT"`
	PublishedAt *time.Time
	CancelledAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time

	Organizer Organizer `gorm:"foreignKey:OrganizerID;constraint:OnDelete:RESTRICT"`
}

type EventPOSAssignment struct {
	ID               uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	EventID          uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:idx_event_pos_assignment,priority:1"`
	OrganizerStaffID uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:idx_event_pos_assignment,priority:2"`
	CreatedAt        time.Time

	Event          Event          `gorm:"foreignKey:EventID;constraint:OnDelete:CASCADE"`
	OrganizerStaff OrganizerStaff `gorm:"foreignKey:OrganizerStaffID;constraint:OnDelete:CASCADE"`
}

type EventScannerAssignment struct {
	ID               uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	EventID          uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:idx_event_scanner_assignment,priority:1"`
	OrganizerStaffID uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:idx_event_scanner_assignment,priority:2"`
	CreatedAt        time.Time

	Event          Event          `gorm:"foreignKey:EventID;constraint:OnDelete:CASCADE"`
	OrganizerStaff OrganizerStaff `gorm:"foreignKey:OrganizerStaffID;constraint:OnDelete:CASCADE"`
}

type TicketType struct {
	ID               uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	EventID          uuid.UUID       `gorm:"type:uuid;not null;index"`
	Name             string          `gorm:"size:120;not null"`
	Description      *string         `gorm:"type:text"`
	Price            decimal.Decimal `gorm:"type:numeric(12,2);not null"`
	TotalQuantity    int             `gorm:"not null"`
	SoldQuantity     int             `gorm:"not null;default:0"`
	ReservedQuantity int             `gorm:"not null;default:0"`
	SaleStartsAt     *time.Time
	SaleEndsAt       *time.Time
	MaxPerPurchase   int  `gorm:"not null;default:10"`
	IsActive         bool `gorm:"not null;default:true"`
	CreatedAt        time.Time
	UpdatedAt        time.Time

	Event Event `gorm:"foreignKey:EventID;constraint:OnDelete:CASCADE"`
}

func (Event) TableName() string                  { return "events" }
func (EventPOSAssignment) TableName() string     { return "event_pos_assignments" }
func (EventScannerAssignment) TableName() string { return "event_scanner_assignments" }
func (TicketType) TableName() string             { return "ticket_types" }
