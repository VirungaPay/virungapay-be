package tips

import "time"

const (
	StatusPending   = "pending"
	StatusSent      = "sent"
	StatusFailed    = "failed"
	StatusRefunded  = "refunded"
	PayeePending    = "pending"
	PayeeVerified   = "verified"
	PayeeSuspended  = "suspended"
)

// Payee is someone who can receive a fair-price tip.
type Payee struct {
	ID          string    `json:"id"`
	DisplayName string    `json:"display_name"`
	Role        string    `json:"role"`
	SupplierID  string    `json:"supplier_id,omitempty"`
	Region      string    `json:"region"`
	Network     string    `json:"network"`
	MSISDNLast4 string    `json:"msisdn_last4"`
	PhotoURL    string    `json:"photo_url"`
	Status      string    `json:"status"`
	QRToken     string    `json:"qr_token,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// PublicPayee is the QR resolve payload (no full MSISDN).
type PublicPayee struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
	PhotoURL    string `json:"photo_url"`
	MSISDNLast4 string `json:"msisdn_last4"`
	Status      string `json:"status"`
}

// GuideEntry is one current price-guide row.
type GuideEntry struct {
	ID              string     `json:"id"`
	Kind            string     `json:"kind"`
	Code            string     `json:"code"`
	Label           string     `json:"label"`
	Region          string     `json:"region"`
	Currency        string     `json:"currency"`
	MinMinor        int64      `json:"min_minor"`
	SuggestedMinor  int64      `json:"suggested_minor"`
	MaxMinor        int64      `json:"max_minor"`
	Unit            string     `json:"unit"`
	Notes           string     `json:"notes"`
	Source          string     `json:"source"`
	ReviewedAt      *time.Time `json:"reviewed_at,omitempty"`
	Version         int        `json:"version"`
	IsCurrent       bool       `json:"is_current"`
	SuggestedUSDMinor int64    `json:"suggested_usd_minor,omitempty"`
}

// Tip is one tip payment.
type Tip struct {
	ID             string    `json:"id"`
	GroupID        string    `json:"group_id,omitempty"`
	PayerUserID    string    `json:"payer_user_id"`
	PayeeID        string    `json:"payee_id"`
	AmountMinor    int64     `json:"amount_minor"`
	Currency       string    `json:"currency"`
	FeeMinor       int64     `json:"fee_minor"`
	Message        string    `json:"message"`
	Status         string    `json:"status"`
	ProviderRef    string    `json:"provider_ref,omitempty"`
	IdempotencyKey string    `json:"-"`
	LedgerGroupID  string    `json:"-"`
	RefundGroupID  string    `json:"-"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// Limits is the single-row tip policy.
type Limits struct {
	MaxTipMinor       int64     `json:"max_tip_minor"`
	MaxDailyTipsMinor int64     `json:"max_daily_tips_minor"`
	FeeFlatMinor      int64     `json:"fee_flat_minor"`
	FeeBps            int       `json:"fee_bps"`
	Currency          string    `json:"currency"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// CreateTipRequest is POST /v1/tips.
type CreateTipRequest struct {
	PayeeID     string `json:"payee_id" binding:"required"`
	AmountMinor int64  `json:"amount_minor" binding:"required"`
	Currency    string `json:"currency"`
	Message     string `json:"message"`
}

// SplitItem is one line in a split tip.
type SplitItem struct {
	PayeeID     string `json:"payee_id" binding:"required"`
	AmountMinor int64  `json:"amount_minor" binding:"required"`
}

// SplitTipRequest is POST /v1/tips/split.
type SplitTipRequest struct {
	Items   []SplitItem `json:"items" binding:"required,min=1"`
	Message string      `json:"message"`
}

// Page is a paginated tip list.
type Page struct {
	Items      []Tip `json:"items"`
	NextCursor string `json:"next_cursor,omitempty"`
}

// CreatePayeeRequest is admin create.
type CreatePayeeRequest struct {
	DisplayName string `json:"display_name" binding:"required"`
	Role        string `json:"role" binding:"required"`
	SupplierID  string `json:"supplier_id"`
	Region      string `json:"region"`
	Network     string `json:"network" binding:"required"`
	MSISDN      string `json:"msisdn" binding:"required"`
	PhotoURL    string `json:"photo_url"`
}

// UpdatePayeeRequest is admin update.
type UpdatePayeeRequest struct {
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
	SupplierID  string `json:"supplier_id"`
	Region      string `json:"region"`
	Network     string `json:"network"`
	MSISDN      string `json:"msisdn"`
	PhotoURL    string `json:"photo_url"`
}

// GuideWriteRequest creates a new current guide version.
type GuideWriteRequest struct {
	Kind           string `json:"kind" binding:"required"`
	Code           string `json:"code" binding:"required"`
	Label          string `json:"label" binding:"required"`
	Region         string `json:"region"`
	Currency       string `json:"currency"`
	MinMinor       int64  `json:"min_minor"`
	SuggestedMinor int64  `json:"suggested_minor" binding:"required"`
	MaxMinor       int64  `json:"max_minor"`
	Unit           string `json:"unit" binding:"required"`
	Notes          string `json:"notes"`
	Source         string `json:"source"`
}

// ImportReport summarises a CSV payee import.
type ImportReport struct {
	Accepted int      `json:"accepted"`
	Rejected int      `json:"rejected"`
	Errors   []string `json:"errors"`
}

// PayoutWebhook is the simulated provider callback body.
type PayoutWebhook struct {
	Ref    string `json:"ref" binding:"required"`
	Status string `json:"status" binding:"required"`
	TipID  string `json:"tip_id"`
}
