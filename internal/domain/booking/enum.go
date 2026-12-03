package booking

type Status string

const (
	StatusPending   Status = "PENDING"
	StatusConfirmed Status = "CONFIRMED"
	StatusFailed    Status = "FAILED"
	StatusCancelled Status = "CANCELLED"
	StatusExpired   Status = "EXPIRED"
	StatusRefunded  Status = "REFUNDED"
)

// CanTransitionTo is the booking state machine.
//
//	PENDING   -> CONFIRMED | FAILED | CANCELLED | EXPIRED
//	CONFIRMED -> REFUNDED
//	others    -> final
func (s Status) CanTransitionTo(next Status) bool {
	switch s {
	case StatusPending:
		switch next {
		case StatusConfirmed, StatusFailed, StatusCancelled, StatusExpired:
			return true
		}
	case StatusConfirmed:
		return next == StatusRefunded
	}
	return false
}

type Channel string

const (
	ChannelOnline Channel = "ONLINE"
	ChannelPOS    Channel = "POS"
)
