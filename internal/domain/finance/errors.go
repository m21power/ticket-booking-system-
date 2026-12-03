package finance

import "errors"

var (
	ErrPayoutNotFound    = errors.New("payout request not found")
	ErrAccountNotFound   = errors.New("payout account not found")
	ErrFeeNotSet         = errors.New("no active platform fee setting")
	ErrInsufficientFunds = errors.New("insufficient available balance")
	ErrNotPending        = errors.New("payout request is not pending")
	ErrDuplicateSale     = errors.New("sale already recorded")
	ErrDuplicateEntry    = errors.New("ledger entry already recorded")
	ErrDuplicateRequest  = errors.New("duplicate payout request")
	ErrKeyReused         = errors.New("idempotency key was used with a different request")
)
