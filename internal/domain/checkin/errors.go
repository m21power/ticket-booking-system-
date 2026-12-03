package checkin

import "errors"

var (
	ErrTicketNotFound = errors.New("ticket not found")
	ErrNotScanner     = errors.New("only scanner staff can validate tickets")
)
