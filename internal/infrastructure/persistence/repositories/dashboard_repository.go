package repositories

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	dbdomain "ticket-booking-system/internal/domain/dashboard"
)

type DashboardRepository struct{ db *gorm.DB }

func NewDashboardRepository(db *gorm.DB) *DashboardRepository { return &DashboardRepository{db: db} }

func (r *DashboardRepository) counts(ctx context.Context, q string, args ...any) (dbdomain.Counts, error) {
	rows, err := r.db.WithContext(ctx).Raw(q, args...).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := dbdomain.Counts{}
	for rows.Next() {
		var k string
		var n int64
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		out[k] = n
	}
	return out, rows.Err()
}

func (r *DashboardRepository) scan(ctx context.Context, q string, args []any, dest ...any) error {
	return r.db.WithContext(ctx).Raw(q, args...).Row().Scan(dest...)
}

func (r *DashboardRepository) AdminStats(ctx context.Context) (*dbdomain.Admin, error) {
	var (
		s   dbdomain.Admin
		err error
	)
	if s.UsersByRole, err = r.counts(ctx, `SELECT role, COUNT(*) FROM users GROUP BY role`); err != nil {
		return nil, err
	}
	if s.OrganizersByStatus, err = r.counts(ctx, `SELECT status, COUNT(*) FROM organizers GROUP BY status`); err != nil {
		return nil, err
	}
	if s.EventsByStatus, err = r.counts(ctx, `SELECT status, COUNT(*) FROM events GROUP BY status`); err != nil {
		return nil, err
	}
	if err = r.scan(ctx, `SELECT COUNT(*), COALESCE(SUM(total_amount),0) FROM bookings WHERE status = 'CONFIRMED'`,
		nil, &s.ConfirmedBookings, &s.GrossRevenue); err != nil {
		return nil, err
	}
	if err = r.scan(ctx, `SELECT COALESCE(SUM(platform_fee_amount),0) FROM sale_financials`,
		nil, &s.PlatformFees); err != nil {
		return nil, err
	}
	if err = r.scan(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE status = 'USED') FROM tickets WHERE status <> 'CANCELLED'`,
		nil, &s.TicketsIssued, &s.TicketsCheckedIn); err != nil {
		return nil, err
	}
	if err = r.scan(ctx, `SELECT COUNT(*), COALESCE(SUM(requested_amount),0) FROM payout_requests WHERE status = 'PENDING'`,
		nil, &s.PendingPayouts, &s.PendingPayoutAmount); err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *DashboardRepository) OrganizerStats(ctx context.Context, organizerID uuid.UUID) (*dbdomain.Organizer, error) {
	var (
		s   dbdomain.Organizer
		err error
	)
	if s.EventsByStatus, err = r.counts(ctx,
		`SELECT status, COUNT(*) FROM events WHERE organizer_id = ? GROUP BY status`, organizerID); err != nil {
		return nil, err
	}
	if err = r.scan(ctx, `SELECT
		COALESCE(SUM(bi.quantity) FILTER (WHERE b.sales_channel = 'ONLINE'), 0),
		COALESCE(SUM(bi.quantity) FILTER (WHERE b.sales_channel = 'POS'), 0)
		FROM bookings b
		JOIN booking_items bi ON bi.booking_id = b.id
		JOIN events e ON e.id = b.event_id
		WHERE e.organizer_id = ? AND b.status = 'CONFIRMED'`,
		[]any{organizerID}, &s.TicketsSoldOnline, &s.TicketsSoldPOS); err != nil {
		return nil, err
	}
	if err = r.scan(ctx, `SELECT COALESCE(SUM(gross_amount),0), COALESCE(SUM(platform_fee_amount),0),
		COALESCE(SUM(organizer_net_amount),0) FROM sale_financials WHERE organizer_id = ?`,
		[]any{organizerID}, &s.GrossRevenue, &s.PlatformFees, &s.NetRevenue); err != nil {
		return nil, err
	}
	if err = r.scan(ctx, `SELECT COUNT(*) FROM payout_requests WHERE organizer_id = ? AND status = 'PENDING'`,
		[]any{organizerID}, &s.PendingPayouts); err != nil {
		return nil, err
	}
	if err = r.scan(ctx, `SELECT COUNT(*) FROM ticket_redemptions r
		JOIN tickets t ON t.id = r.ticket_id
		JOIN booking_items bi ON bi.id = t.booking_item_id
		JOIN bookings b ON b.id = bi.booking_id
		JOIN events e ON e.id = b.event_id
		WHERE e.organizer_id = ?`,
		[]any{organizerID}, &s.TicketsCheckedIn); err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *DashboardRepository) AttendeeStats(ctx context.Context, userID uuid.UUID) (*dbdomain.Attendee, error) {
	var (
		s   dbdomain.Attendee
		err error
	)
	if s.BookingsByStatus, err = r.counts(ctx,
		`SELECT status, COUNT(*) FROM bookings WHERE attendee_user_id = ? GROUP BY status`, userID); err != nil {
		return nil, err
	}
	if s.TicketsByStatus, err = r.counts(ctx, `SELECT t.status, COUNT(*) FROM tickets t
		JOIN booking_items bi ON bi.id = t.booking_item_id
		JOIN bookings b ON b.id = bi.booking_id
		WHERE b.attendee_user_id = ? GROUP BY t.status`, userID); err != nil {
		return nil, err
	}
	if err = r.scan(ctx, `SELECT COALESCE(SUM(total_amount),0) FROM bookings
		WHERE attendee_user_id = ? AND status = 'CONFIRMED'`,
		[]any{userID}, &s.TotalSpent); err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *DashboardRepository) POSStats(ctx context.Context, staffID uuid.UUID, dayStart time.Time) (*dbdomain.POS, error) {
	s := dbdomain.POS{Revenue: decimal.Zero, TodayRevenue: decimal.Zero}
	err := r.scan(ctx, `SELECT
		COUNT(*), COALESCE(SUM(total_amount),0),
		COUNT(*) FILTER (WHERE created_at >= ?),
		COALESCE(SUM(total_amount) FILTER (WHERE created_at >= ?),0)
		FROM bookings
		WHERE sold_by_staff_id = ? AND sales_channel = 'POS' AND status = 'CONFIRMED'`,
		[]any{dayStart, dayStart, staffID},
		&s.SalesCount, &s.Revenue, &s.TodaySalesCount, &s.TodayRevenue)
	if err != nil {
		return nil, err
	}
	err = r.scan(ctx, `SELECT
		COALESCE(SUM(bi.quantity),0),
		COALESCE(SUM(bi.quantity) FILTER (WHERE b.created_at >= ?),0)
		FROM bookings b JOIN booking_items bi ON bi.booking_id = b.id
		WHERE b.sold_by_staff_id = ? AND b.sales_channel = 'POS' AND b.status = 'CONFIRMED'`,
		[]any{dayStart, staffID}, &s.TicketsSold, &s.TodayTicketsSold)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *DashboardRepository) ScannerStats(ctx context.Context, staffID uuid.UUID, dayStart time.Time) (*dbdomain.Scanner, error) {
	var s dbdomain.Scanner
	err := r.scan(ctx, `SELECT
		COUNT(*) FILTER (WHERE status = 'SUCCESS'),
		COUNT(*) FILTER (WHERE status = 'REJECTED'),
		COUNT(*) FILTER (WHERE status = 'SUCCESS' AND scanned_at >= ?),
		COUNT(*) FILTER (WHERE status = 'REJECTED' AND scanned_at >= ?)
		FROM ticket_checkin_attempts WHERE scanner_staff_id = ?`,
		[]any{dayStart, dayStart, staffID},
		&s.SuccessfulScans, &s.RejectedScans, &s.TodaySuccessfulScans, &s.TodayRejectedScans)
	if err != nil {
		return nil, err
	}
	return &s, nil
}
