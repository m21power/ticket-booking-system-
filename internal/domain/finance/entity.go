package finance

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

const Currency = "ETB"

// DefaultFeePercentage applies when no active platform fee setting exists.
var DefaultFeePercentage = decimal.NewFromInt(5)

// SplitFee returns the platform fee (rounded to 2 decimals) and the organizer net.
func SplitFee(gross, percentage decimal.Decimal) (fee, net decimal.Decimal) {
	fee = gross.Mul(percentage).Div(decimal.NewFromInt(100)).Round(2)
	return fee, gross.Sub(fee)
}

type SaleRecord struct {
	ID            uuid.UUID
	BookingID     uuid.UUID
	OrganizerID   uuid.UUID
	Gross         decimal.Decimal
	FeePercentage decimal.Decimal
	Fee           decimal.Decimal
	Net           decimal.Decimal
	Currency      string
	CreatedAt     time.Time
}

func NewSaleRecord(bookingID, organizerID uuid.UUID, gross, percentage decimal.Decimal, currency string) *SaleRecord {
	fee, net := SplitFee(gross, percentage)
	return &SaleRecord{
		BookingID: bookingID, OrganizerID: organizerID,
		Gross: gross, FeePercentage: percentage, Fee: fee, Net: net, Currency: currency,
	}
}

// LedgerEntry is the organizer ledger effect of this sale, or nil if there is none.
// Platform collected: the platform owes the organizer the net amount.
// Organizer collected (cash): the organizer owes the platform the fee.
func (s *SaleRecord) LedgerEntry(c Collector) *LedgerEntry {
	bookingID := s.BookingID
	e := &LedgerEntry{
		OrganizerID: s.OrganizerID, BookingID: &bookingID, Currency: s.Currency,
	}
	if c == CollectedByOrganizer {
		e.Type, e.Amount = EntryAdjustmentDebit, s.Fee
		e.Description = "Platform fee on cash sale"
		e.IdempotencyKey = "sale-fee:" + bookingID.String()
	} else {
		e.Type, e.Amount = EntrySaleCredit, s.Net
		e.Description = "Net proceeds of online sale"
		e.IdempotencyKey = "sale-credit:" + bookingID.String()
	}
	if !e.Amount.IsPositive() {
		return nil
	}
	return e
}

// LedgerEntry is append-only. Amount is always positive; Type gives the direction.
type LedgerEntry struct {
	ID              uuid.UUID
	OrganizerID     uuid.UUID
	BookingID       *uuid.UUID
	PayoutRequestID *uuid.UUID
	Type            EntryType
	Amount          decimal.Decimal
	Currency        string
	Description     string
	IdempotencyKey  string
	CreatedAt       time.Time
}

type Balance struct {
	Ledger   decimal.Decimal // credits minus debits
	Reserved decimal.Decimal // PENDING payout requests
	Currency string
}

func (b Balance) Available() decimal.Decimal { return b.Ledger.Sub(b.Reserved) }

type PayoutAccount struct {
	ID                     uuid.UUID
	OrganizerID            uuid.UUID
	AccountName            string
	BankName               string
	AccountNumberEncrypted string // never leaves the backend
	Last4                  string
	IsDefault              bool
	Active                 bool
	CreatedAt              time.Time
}

type Payout struct {
	ID             uuid.UUID
	OrganizerID    uuid.UUID
	AccountID      uuid.UUID
	Amount         decimal.Decimal
	Currency       string
	Status         PayoutStatus
	IdempotencyKey *string
	RequestedAt    time.Time
	ReviewedBy     *uuid.UUID
	ReviewedAt     *time.Time
	AdminNotes     *string

	// Read-only, filled by the repository.
	Account              *PayoutAccount
	TransactionReference *string
}

type Review struct {
	To         PayoutStatus
	ReviewerID uuid.UUID
	At         time.Time
	Notes      *string
}

type PayoutTransaction struct {
	ID              uuid.UUID
	PayoutRequestID uuid.UUID
	Reference       string
	Amount          decimal.Decimal
	ProcessedAt     time.Time
}
