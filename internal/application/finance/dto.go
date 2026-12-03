package finance

import (
	"github.com/google/uuid"

	"ticket-booking-system/internal/domain/user"
)

type Actor struct {
	UserID uuid.UUID
	Role   user.Role
}

type AccountInput struct {
	AccountName   string
	BankName      string
	AccountNumber string
	IsDefault     bool
}

type PayoutInput struct {
	AccountID      uuid.UUID
	Amount         string
	IdempotencyKey string
}

type PageQuery struct {
	Page     int
	PageSize int
}

func (q PageQuery) normalize() PageQuery {
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize < 1 {
		q.PageSize = 20
	}
	if q.PageSize > 100 {
		q.PageSize = 100
	}
	return q
}

func (q PageQuery) offset() int { return (q.Page - 1) * q.PageSize }

type PayoutQuery struct {
	PageQuery
	Status string // optional
}

type Page[T any] struct {
	Items    []T
	Page     int
	PageSize int
	Total    int64
}
