package postgres

import (
	"fmt"

	"ticket-booking-system/internal/infrastructure/persistence/models"

	"gorm.io/gorm"
)

func Migrate(db *gorm.DB) error {
	err := db.AutoMigrate(
		// Identity and access
		&models.User{},
		&models.RefreshToken{},
		&models.Organizer{},
		&models.OrganizerStaff{},

		// Events and ticket inventory
		&models.Event{},
		&models.EventPOSAssignment{},
		&models.EventScannerAssignment{},
		&models.TicketType{},

		// Bookings and payments
		&models.Booking{},
		&models.BookingItem{},
		&models.Payment{},

		// Tickets and check-in
		&models.Ticket{},
		&models.TicketCheckinAttempt{},
		&models.TicketRedemption{},

		// Financial records and payouts
		&models.PayoutAccount{},
		&models.PlatformFeeSetting{},
		&models.SaleFinancial{},
		&models.PayoutRequest{},
		&models.PayoutTransaction{},
		&models.FinancialTransaction{},

		// Audit trail
		&models.AuditLog{},
	)

	if err != nil {
		return fmt.Errorf("failed to migrate database: %w", err)
	}

	return ApplyConstraints(db)
}
