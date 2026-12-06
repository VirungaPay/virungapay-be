package impact

import "time"

const (
	SourceTip      = "tip"
	SourceBooking  = "booking"
	SourceDonation = "donation"

	StatusIssued = "issued"
	StatusVoid   = "void"

	RecipientIndividual       = "individual"
	RecipientOperator         = "operator"
	RecipientCommunityProject = "community_project"
	RecipientPlatformFee      = "platform_fee"
	RecipientPartnerFee       = "partner_fee"

	CategoryLivelihoods  = "livelihoods"
	CategoryConservation = "conservation"
	CategoryCommunity    = "community"
	CategoryOperations   = "operations"

	ProjectDraft  = "draft"
	ProjectActive = "active"
	ProjectClosed = "closed"

	DonationCompleted = "completed"
	DonationFailed    = "failed"
	DonationRefunded  = "refunded"

	ShareScopeSummary = "summary"

	EventTipCompleted      = "tip.completed"
	EventTipRefunded       = "tip.refunded"
	EventDonationCompleted = "donation.completed"
	EventBookingCompleted  = "booking.completed"

	// TaxNoteDonation is the MVP disclaimer on donation receipts.
	// TODO(legal): partner registration + tax treatment of collecting donations.
	TaxNoteDonation = "not a tax receipt"
)

// Receipt is one issued impact receipt.
type Receipt struct {
	ID         string        `json:"id"`
	UserID     string        `json:"user_id"`
	SourceType string        `json:"source_type"`
	SourceID   string        `json:"source_id"`
	Reference  string        `json:"reference"`
	Currency   string        `json:"currency"`
	TotalMinor int64         `json:"total_minor"`
	IssuedAt   time.Time     `json:"issued_at"`
	Status     string        `json:"status"`
	VoidReason string        `json:"void_reason,omitempty"`
	TaxNote    string        `json:"tax_note,omitempty"`
	Lines      []ReceiptLine `json:"lines,omitempty"`
	CreatedAt  time.Time     `json:"created_at"`
}

// ReceiptLine is one allocation on a receipt.
type ReceiptLine struct {
	ID            string `json:"id"`
	ReceiptID     string `json:"receipt_id,omitempty"`
	RecipientType string `json:"recipient_type"`
	RecipientRef  string `json:"recipient_ref,omitempty"`
	Label         string `json:"label"`
	Category      string `json:"category"`
	AmountMinor   int64  `json:"amount_minor"`
	Currency      string `json:"currency"`
	SortOrder     int    `json:"sort_order"`
}

// Project is a fundable community/conservation project.
type Project struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	PartnerOrg  string          `json:"partner_org"`
	Region      string          `json:"region"`
	Status      string          `json:"status"`
	ImageURL    string          `json:"image_url"`
	Updates     []ProjectUpdate `json:"updates,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

// ProjectUpdate is a published project update.
type ProjectUpdate struct {
	ID          string    `json:"id"`
	ProjectID   string    `json:"project_id"`
	Title       string    `json:"title"`
	Body        string    `json:"body"`
	ImageURL    string    `json:"image_url"`
	PublishedAt time.Time `json:"published_at"`
	CreatedAt   time.Time `json:"created_at"`
}

const (
	PayoutPending = "pending"
	PayoutSent    = "sent"
	PayoutFailed  = "failed"
)

// Donation is a wallet-funded gift to an active project.
type Donation struct {
	ID             string    `json:"id"`
	UserID         string    `json:"user_id"`
	ProjectID      string    `json:"project_id"`
	AmountMinor    int64     `json:"amount_minor"`
	Currency       string    `json:"currency"`
	IsRoundup      bool      `json:"is_roundup"`
	Status         string    `json:"status"`
	PayoutStatus   string    `json:"payout_status"`
	IdempotencyKey string    `json:"-"`
	LedgerGroupID  string    `json:"-"`
	CreatedAt      time.Time `json:"created_at"`
	Receipt        *Receipt  `json:"receipt,omitempty"`
}

// ShareLink is a revocable public summary token.
type ShareLink struct {
	ID        string     `json:"id"`
	UserID    string     `json:"user_id"`
	Token     string     `json:"token"`
	Scope     string     `json:"scope"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	URLPath   string     `json:"url_path,omitempty"`
}

// Summary is anonymised impact totals for a user (or public share).
type Summary struct {
	Currency              string           `json:"currency"`
	From                  *time.Time       `json:"from,omitempty"`
	To                    *time.Time       `json:"to,omitempty"`
	TotalMinor            int64            `json:"total_minor"`
	ByCategory            map[string]int64 `json:"by_category"`
	ByRecipientType       map[string]int64 `json:"by_recipient_type"`
	LocalPeoplePaid       int              `json:"local_people_paid"`
	ShareToIndividualsBps int              `json:"share_to_individuals_bps"`
	ProjectNames          []string         `json:"project_names,omitempty"`
}

// PublicShare is the anonymised GET /v1/share/:token payload.
type PublicShare struct {
	Scope                 string           `json:"scope"`
	Currency              string           `json:"currency"`
	TotalMinor            int64            `json:"total_minor"`
	ByCategory            map[string]int64 `json:"by_category"`
	ByRecipientType       map[string]int64 `json:"by_recipient_type"`
	LocalPeoplePaid       int              `json:"local_people_paid"`
	ShareToIndividualsBps int              `json:"share_to_individuals_bps"`
	ProjectNames          []string         `json:"project_names"`
	GeneratedAt           time.Time        `json:"generated_at"`
}

// Page is a cursor page of receipts.
type Page struct {
	Items      []Receipt `json:"items"`
	NextCursor string    `json:"next_cursor,omitempty"`
}

// CreateDonationRequest is POST /v1/donations.
type CreateDonationRequest struct {
	ProjectID   string `json:"project_id" binding:"required"`
	AmountMinor int64  `json:"amount_minor" binding:"required"`
	Currency    string `json:"currency"`
	IsRoundup   bool   `json:"is_roundup"`
}

// CreateShareRequest is POST /v1/impact/share.
type CreateShareRequest struct {
	Scope          string `json:"scope"`
	ExpiresInHours int    `json:"expires_in_hours"`
}

// ProjectWriteRequest is admin create/update.
type ProjectWriteRequest struct {
	Name        string `json:"name" binding:"required"`
	Description string `json:"description"`
	PartnerOrg  string `json:"partner_org"`
	Region      string `json:"region"`
	Status      string `json:"status"`
	ImageURL    string `json:"image_url"`
}

// ProjectUpdateRequest is POST project updates.
type ProjectUpdateRequest struct {
	Title    string `json:"title" binding:"required"`
	Body     string `json:"body"`
	ImageURL string `json:"image_url"`
}

// SetDonationPayoutRequest is admin partner payout status.
type SetDonationPayoutRequest struct {
	PayoutStatus string `json:"payout_status" binding:"required"`
}

// VoidReceiptRequest is admin void.
type VoidReceiptRequest struct {
	Reason string `json:"reason" binding:"required"`
}

// TipCompletedPayload is outbox JSON for tip.completed.
type TipCompletedPayload struct {
	TipID       string `json:"tip_id"`
	UserID      string `json:"user_id"`
	PayeeID     string `json:"payee_id"`
	PayeeRole   string `json:"payee_role"`
	AmountMinor int64  `json:"amount_minor"`
	FeeMinor    int64  `json:"fee_minor"`
	Currency    string `json:"currency"`
}

// DonationCompletedPayload is outbox JSON for donation.completed.
type DonationCompletedPayload struct {
	DonationID  string `json:"donation_id"`
	UserID      string `json:"user_id"`
	ProjectID   string `json:"project_id"`
	ProjectName string `json:"project_name"`
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
	IsRoundup   bool   `json:"is_roundup"`
}

// BookingCompletedPayload is outbox JSON for booking.completed (Prompt 3a).
type BookingCompletedPayload struct {
	BookingID       string `json:"booking_id"`
	UserID          string `json:"user_id"`
	SupplierID      string `json:"supplier_id"`
	ExperienceTitle string `json:"experience_title"`
	OperatorMinor   int64  `json:"operator_minor"`
	FeeMinor        int64  `json:"fee_minor"`
	Currency        string `json:"currency"`
}
