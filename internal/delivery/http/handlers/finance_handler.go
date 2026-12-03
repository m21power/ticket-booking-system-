package handlers

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	financeapp "ticket-booking-system/internal/application/finance"
	"ticket-booking-system/internal/delivery/http/middleware"
	"ticket-booking-system/internal/delivery/http/response"
	fndomain "ticket-booking-system/internal/domain/finance"
)

// ---------- DTOs ----------

type accountRequest struct {
	AccountName   string `json:"account_name"`
	BankName      string `json:"bank_name"`
	AccountNumber string `json:"account_number"`
	IsDefault     bool   `json:"is_default"`
}

type payoutRequestBody struct {
	PayoutAccountID uuid.UUID `json:"payout_account_id"`
	Amount          string    `json:"amount"`
}

type reviewRequest struct {
	Notes  string `json:"notes"`
	Reason string `json:"reason"`
}

type balanceResponse struct {
	Ledger    string `json:"ledger"`
	Available string `json:"available"`
	Currency  string `json:"currency"`
}

// Only the last 4 digits are ever returned; the encrypted number never leaves the server.
type accountResponse struct {
	ID          string `json:"id"`
	AccountName string `json:"account_name"`
	BankName    string `json:"bank_name"`
	Last4       string `json:"last4"`
	IsDefault   bool   `json:"is_default"`
	Active      bool   `json:"active"`
}

type payoutResponse struct {
	ID                   string           `json:"id"`
	OrganizerID          string           `json:"organizer_id"`
	Amount               string           `json:"amount"`
	Currency             string           `json:"currency"`
	Status               string           `json:"status"`
	RequestedAt          time.Time        `json:"requested_at"`
	ReviewedAt           *time.Time       `json:"reviewed_at,omitempty"`
	AdminNotes           *string          `json:"admin_notes,omitempty"`
	TransactionReference *string          `json:"transaction_reference,omitempty"`
	Account              *accountResponse `json:"account,omitempty"`
}

type financePage[T any] struct {
	Items    []T   `json:"items"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Total    int64 `json:"total"`
}

func toAccountResponse(a *fndomain.PayoutAccount) accountResponse {
	return accountResponse{
		ID: a.ID.String(), AccountName: a.AccountName, BankName: a.BankName,
		Last4: a.Last4, IsDefault: a.IsDefault, Active: a.Active,
	}
}

func toPayoutResponse(p *fndomain.Payout) payoutResponse {
	r := payoutResponse{
		ID: p.ID.String(), OrganizerID: p.OrganizerID.String(),
		Amount: p.Amount.StringFixed(2), Currency: p.Currency,
		Status: string(p.Status), RequestedAt: p.RequestedAt,
		ReviewedAt: p.ReviewedAt, AdminNotes: p.AdminNotes, TransactionReference: p.TransactionReference,
	}
	if p.Account != nil {
		a := toAccountResponse(p.Account)
		r.Account = &a
	}
	return r
}

func currentFinanceActor(c *gin.Context) (financeapp.Actor, bool) {
	id, ok := currentUserID(c)
	if !ok {
		return financeapp.Actor{}, false
	}
	role, _ := middleware.RoleFrom(c)
	return financeapp.Actor{UserID: id, Role: role}, true
}

func pageQuery(c *gin.Context) financeapp.PageQuery {
	page, _ := strconv.Atoi(c.Query("page"))
	size, _ := strconv.Atoi(c.Query("page_size"))
	return financeapp.PageQuery{Page: page, PageSize: size}
}

// ---------- handler ----------

type FinanceHandler struct {
	svc *financeapp.Service
}

func NewFinanceHandler(svc *financeapp.Service) *FinanceHandler {
	return &FinanceHandler{svc: svc}
}

func (h *FinanceHandler) Balance(c *gin.Context) {
	actor, ok := currentFinanceActor(c)
	if !ok {
		return
	}
	b, err := h.svc.Balance(c.Request.Context(), actor)
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, balanceResponse{
		Ledger: b.Ledger.StringFixed(2), Available: b.Available().StringFixed(2), Currency: fndomain.Currency,
	})
}

func (h *FinanceHandler) CreateAccount(c *gin.Context) {
	actor, ok := currentFinanceActor(c)
	if !ok {
		return
	}
	var req accountRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
		return
	}
	a, err := h.svc.CreateAccount(c.Request.Context(), actor, financeapp.AccountInput{
		AccountName: req.AccountName, BankName: req.BankName,
		AccountNumber: req.AccountNumber, IsDefault: req.IsDefault,
	})
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusCreated, toAccountResponse(a))
}

func (h *FinanceHandler) ListAccounts(c *gin.Context) {
	actor, ok := currentFinanceActor(c)
	if !ok {
		return
	}
	res, err := h.svc.ListAccounts(c.Request.Context(), actor, pageQuery(c))
	if err != nil {
		respondError(c, err)
		return
	}
	items := make([]accountResponse, 0, len(res.Items))
	for _, a := range res.Items {
		items = append(items, toAccountResponse(a))
	}
	response.JSON(c, http.StatusOK, financePage[accountResponse]{Items: items, Page: res.Page, PageSize: res.PageSize, Total: res.Total})
}

func (h *FinanceHandler) RequestPayout(c *gin.Context) {
	actor, ok := currentFinanceActor(c)
	if !ok {
		return
	}
	var req payoutRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
		return
	}
	p, err := h.svc.RequestPayout(c.Request.Context(), actor, financeapp.PayoutInput{
		AccountID: req.PayoutAccountID, Amount: req.Amount,
		IdempotencyKey: c.GetHeader("Idempotency-Key"),
	})
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusCreated, toPayoutResponse(p))
}

func (h *FinanceHandler) listPayouts(c *gin.Context, all bool) {
	actor, ok := currentFinanceActor(c)
	if !ok {
		return
	}
	q := financeapp.PayoutQuery{PageQuery: pageQuery(c), Status: c.Query("status")}
	var (
		res *financeapp.Page[*fndomain.Payout]
		err error
	)
	if all {
		res, err = h.svc.ListAllPayouts(c.Request.Context(), actor, q)
	} else {
		res, err = h.svc.ListMyPayouts(c.Request.Context(), actor, q)
	}
	if err != nil {
		respondError(c, err)
		return
	}
	items := make([]payoutResponse, 0, len(res.Items))
	for _, p := range res.Items {
		items = append(items, toPayoutResponse(p))
	}
	response.JSON(c, http.StatusOK, financePage[payoutResponse]{Items: items, Page: res.Page, PageSize: res.PageSize, Total: res.Total})
}

func (h *FinanceHandler) ListMyPayouts(c *gin.Context)  { h.listPayouts(c, false) }
func (h *FinanceHandler) ListAllPayouts(c *gin.Context) { h.listPayouts(c, true) }

func (h *FinanceHandler) Approve(c *gin.Context) {
	h.review(c, true)
}

func (h *FinanceHandler) Reject(c *gin.Context) {
	h.review(c, false)
}

func (h *FinanceHandler) review(c *gin.Context, approve bool) {
	actor, ok := currentFinanceActor(c)
	if !ok {
		return
	}
	id, ok := parseIDParam(c)
	if !ok {
		return
	}
	var req reviewRequest
	// the body is optional for approve
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		response.Error(c, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
		return
	}
	var (
		p   *fndomain.Payout
		err error
	)
	if approve {
		p, err = h.svc.Approve(c.Request.Context(), actor, id, req.Notes)
	} else {
		p, err = h.svc.Reject(c.Request.Context(), actor, id, req.Reason)
	}
	if err != nil {
		respondError(c, err)
		return
	}
	response.JSON(c, http.StatusOK, toPayoutResponse(p))
}
