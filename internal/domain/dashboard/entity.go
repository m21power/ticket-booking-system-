package dashboard

import (
	"github.com/shopspring/decimal"
)

type Counts map[string]int64

type Admin struct {
	UsersByRole         Counts          `json:"users_by_role"`
	OrganizersByStatus  Counts          `json:"organizers_by_status"`
	EventsByStatus      Counts          `json:"events_by_status"`
	ConfirmedBookings   int64           `json:"confirmed_bookings"`
	GrossRevenue        decimal.Decimal `json:"gross_revenue"`
	PlatformFees        decimal.Decimal `json:"platform_fees"`
	TicketsIssued       int64           `json:"tickets_issued"`
	TicketsCheckedIn    int64           `json:"tickets_checked_in"`
	PendingPayouts      int64           `json:"pending_payouts"`
	PendingPayoutAmount decimal.Decimal `json:"pending_payout_amount"`
}

type Organizer struct {
	EventsByStatus     Counts          `json:"events_by_status"`
	TicketsSoldOnline  int64           `json:"tickets_sold_online"`
	TicketsSoldPOS     int64           `json:"tickets_sold_pos"`
	GrossRevenue       decimal.Decimal `json:"gross_revenue"`
	PlatformFees       decimal.Decimal `json:"platform_fees"`
	NetRevenue         decimal.Decimal `json:"net_revenue"`
	LedgerBalance      decimal.Decimal `json:"ledger_balance"`
	ReservedForPayouts decimal.Decimal `json:"reserved_for_payouts"`
	AvailableBalance   decimal.Decimal `json:"available_balance"`
	PendingPayouts     int64           `json:"pending_payouts"`
	TicketsCheckedIn   int64           `json:"tickets_checked_in"`
}

type Attendee struct {
	BookingsByStatus Counts          `json:"bookings_by_status"`
	TicketsByStatus  Counts          `json:"tickets_by_status"`
	TotalSpent       decimal.Decimal `json:"total_spent"`
}

type POS struct {
	SalesCount       int64           `json:"sales_count"`
	TicketsSold      int64           `json:"tickets_sold"`
	Revenue          decimal.Decimal `json:"revenue"`
	TodaySalesCount  int64           `json:"today_sales_count"`
	TodayTicketsSold int64           `json:"today_tickets_sold"`
	TodayRevenue     decimal.Decimal `json:"today_revenue"`
}

type Scanner struct {
	SuccessfulScans      int64 `json:"successful_scans"`
	RejectedScans        int64 `json:"rejected_scans"`
	TodaySuccessfulScans int64 `json:"today_successful_scans"`
	TodayRejectedScans   int64 `json:"today_rejected_scans"`
}

// Dashboard carries exactly one section, chosen by the caller's role.
type Dashboard struct {
	Role      string     `json:"role"`
	Admin     *Admin     `json:"admin,omitempty"`
	Organizer *Organizer `json:"organizer,omitempty"`
	Attendee  *Attendee  `json:"attendee,omitempty"`
	POS       *POS       `json:"pos,omitempty"`
	Scanner   *Scanner   `json:"scanner,omitempty"`
}
