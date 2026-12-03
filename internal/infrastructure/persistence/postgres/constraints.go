package postgres

import "gorm.io/gorm"

// ApplyConstraints adds the invariants AutoMigrate cannot express.
// Every statement is idempotent, so it is safe to run on each start.
// Call it right after AutoMigrate in your migrate function.
func ApplyConstraints(db *gorm.DB) error {
	stmts := []string{
		// Ticket inventory constraints
		`DO $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_ticket_inventory') THEN
				ALTER TABLE ticket_types ADD CONSTRAINT chk_ticket_inventory
				CHECK (sold_quantity >= 0 AND reserved_quantity >= 0
				       AND sold_quantity + reserved_quantity <= total_quantity);
			END IF;
		END $$`,

		// Booking constraints
		`DO $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_booking_item_quantity') THEN
				ALTER TABLE booking_items ADD CONSTRAINT chk_booking_item_quantity CHECK (quantity > 0);
			END IF;
		END $$`,

		`DROP INDEX IF EXISTS idx_bookings_idempotency_key`,

		`CREATE UNIQUE INDEX IF NOT EXISTS uq_bookings_attendee_idempotency
			ON bookings (attendee_user_id, idempotency_key)
			WHERE idempotency_key IS NOT NULL AND attendee_user_id IS NOT NULL`,

		`CREATE UNIQUE INDEX IF NOT EXISTS uq_bookings_staff_idempotency
			ON bookings (sold_by_staff_id, idempotency_key)
			WHERE idempotency_key IS NOT NULL AND sold_by_staff_id IS NOT NULL`,

		`DO $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_booking_pos_staff') THEN
				ALTER TABLE bookings ADD CONSTRAINT chk_booking_pos_staff
				CHECK (sales_channel <> 'POS' OR sold_by_staff_id IS NOT NULL);
			END IF;
		END $$`,

		`CREATE INDEX IF NOT EXISTS idx_bookings_pending_expiry
			ON bookings (reservation_expires_at) WHERE status = 'PENDING'`,

		// Payment constraints
		`DROP INDEX IF EXISTS idx_payments_idempotency_key`,

		`CREATE UNIQUE INDEX IF NOT EXISTS uq_payments_booking_idempotency
			ON payments (booking_id, idempotency_key)
			WHERE idempotency_key IS NOT NULL`,

		`CREATE UNIQUE INDEX IF NOT EXISTS uq_payments_one_pending_per_booking
			ON payments (booking_id) WHERE status = 'PENDING'`,

		`DO $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_payment_amount') THEN
				ALTER TABLE payments ADD CONSTRAINT chk_payment_amount CHECK (amount >= 0);
			END IF;
		END $$`,

		`DO $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_staff_type') THEN
				ALTER TABLE organizer_staff ADD CONSTRAINT chk_staff_type
				CHECK (staff_type IN ('POS','SCANNER'));
			END IF;
		END $$`,
	}

	stmts = append(stmts, financeStatements()...)

	for _, s := range stmts {
		if err := db.Exec(s).Error; err != nil {
			return err
		}
	}

	return nil
}
