package finance

type PayoutStatus string

const (
	PayoutPending   PayoutStatus = "PENDING"
	PayoutApproved  PayoutStatus = "APPROVED"
	PayoutRejected  PayoutStatus = "REJECTED"
	PayoutCancelled PayoutStatus = "CANCELLED"
)

func (s PayoutStatus) Valid() bool {
	switch s {
	case PayoutPending, PayoutApproved, PayoutRejected, PayoutCancelled:
		return true
	}
	return false
}

type EntryType string

const (
	EntrySaleCredit       EntryType = "SALE_CREDIT"
	EntryPayoutDebit      EntryType = "PAYOUT_DEBIT"
	EntryRefundDebit      EntryType = "REFUND_DEBIT"
	EntryAdjustmentCredit EntryType = "ADJUSTMENT_CREDIT"
	EntryAdjustmentDebit  EntryType = "ADJUSTMENT_DEBIT"
)

// Collector says who physically received the buyer's money.
type Collector string

const (
	CollectedByPlatform  Collector = "PLATFORM"  // online payment
	CollectedByOrganizer Collector = "ORGANIZER" // POS cash
)
