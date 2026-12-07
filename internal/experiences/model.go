package experiences

import "time"

const (
	SupplierPending   = "pending"
	SupplierActive    = "active"
	SupplierSuspended = "suspended"

	StatusDraft         = "draft"
	StatusPendingReview = "pending_review"
	StatusPublished     = "published"
	StatusArchived      = "archived"

	PolicyFlexible = "flexible"
	PolicyModerate = "moderate"
	PolicyStrict   = "strict"

	KindTour  = "tour"
	KindEvent = "event"

	ScheduleSlotBased = "slot_based"
	ScheduleOneTime   = "one_time"
	ScheduleAnnual    = "annual"

	BookingConfirmed = "confirmed"
	BookingCancelled = "cancelled"
	BookingFulfilled = "fulfilled"

	PayableAccrued = "accrued"
	PayableReady   = "ready"
	PayablePaid    = "paid"

	// FXRiskSupplierUSDFixed is the simulation default: supplier payable fixed in USD;
	// FX exposure between wallet charge and USD payable is recorded on the booking.
	// TODO(fx-risk): decide who carries FX risk between booking and paying the operator in USD.
	FXRiskSupplierUSDFixed = "supplier_usd_fixed"
)

// Supplier is an experience operator (legacy/admin-curated path).
type Supplier struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	LicenceNumber  string    `json:"licence_number"`
	ContactName    string    `json:"contact_name"`
	ContactEmail   string    `json:"contact_email"`
	PayoutCurrency string    `json:"payout_currency"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// Experience is a curated tour or event listing.
// Ownership is exactly one of supplier_id, guide_user_id, or organisation_id.
type Experience struct {
	ID                 string     `json:"id"`
	SupplierID         string     `json:"supplier_id,omitempty"`
	GuideUserID        string     `json:"guide_user_id,omitempty"`
	OrganisationID     string     `json:"organisation_id,omitempty"`
	Kind               string     `json:"kind"`
	ScheduleType       string     `json:"schedule_type"`
	AnnualMonth        *int       `json:"annual_month,omitempty"`
	AnnualDay          *int       `json:"annual_day,omitempty"`
	Title              string     `json:"title"`
	Slug               string     `json:"slug"`
	Summary            string     `json:"summary"`
	Description        string     `json:"description"`
	Region             string     `json:"region"`
	Category           string     `json:"category"`
	DurationMinutes    int        `json:"duration_minutes"`
	PriceMinor         int64      `json:"price_minor"`
	PriceCurrency      string     `json:"price_currency"`
	MaxPartySize       int        `json:"max_party_size"`
	Includes           []string   `json:"includes"`
	CancellationPolicy string     `json:"cancellation_policy"`
	Status             string     `json:"status"`
	CommissionBps      int        `json:"commission_bps"`
	Media              []string   `json:"media"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	NextSlots          []Slot     `json:"next_slots,omitempty"`
	Supplier           *Supplier  `json:"supplier,omitempty"`
	GuideName          string     `json:"guide_name,omitempty"`
}

// Slot is one capacity window for an experience.
type Slot struct {
	ID           string    `json:"id"`
	ExperienceID string    `json:"experience_id"`
	StartsAt     time.Time `json:"starts_at"`
	Capacity     int       `json:"capacity"`
	BookedCount  int       `json:"booked_count"`
	Remaining    int       `json:"remaining"`
	CreatedAt    time.Time `json:"created_at,omitempty"`
}

// Booking is a confirmed/cancelled/fulfilled reservation.
type Booking struct {
	ID                   string     `json:"id"`
	UserID               string     `json:"user_id"`
	ExperienceID         string     `json:"experience_id"`
	SlotID               string     `json:"slot_id"`
	PartySize            int        `json:"party_size"`
	Status               string     `json:"status"`
	Reference            string     `json:"reference"`
	PriceTotalMinor      int64      `json:"price_total_minor"`
	PriceCurrency        string     `json:"price_currency"`
	ChargedMinor         int64      `json:"charged_minor"`
	ChargedCurrency      string     `json:"charged_currency"`
	FXRate               string     `json:"fx_rate"`
	FXRateSource         string     `json:"fx_rate_source"`
	FXLockedAt           *time.Time `json:"fx_locked_at,omitempty"`
	CommissionMinor      int64      `json:"commission_minor"`
	SupplierPayableMinor int64      `json:"supplier_payable_minor"`
	HoldGroupID          string     `json:"-"`
	CaptureGroupID       string     `json:"-"`
	RefundGroupID        string     `json:"-"`
	RefundedMinor        int64      `json:"refunded_minor"`
	IdempotencyKey       string     `json:"-"`
	FXRiskBearer         string     `json:"fx_risk_bearer"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
	Experience           *Experience `json:"experience,omitempty"`
	Slot                 *Slot       `json:"slot,omitempty"`
}

// Payable is money owed after fulfilment (supplier and/or guide payee).
type Payable struct {
	ID          string    `json:"id"`
	BookingID   string    `json:"booking_id"`
	SupplierID  string    `json:"supplier_id,omitempty"`
	PayeeUserID string    `json:"payee_user_id,omitempty"`
	AmountMinor int64     `json:"amount_minor"`
	Currency    string    `json:"currency"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Reference   string    `json:"reference,omitempty"`
}

// CreateBookingRequest is POST /v1/bookings.
type CreateBookingRequest struct {
	ExperienceID string `json:"experience_id" binding:"required"`
	SlotID       string `json:"slot_id" binding:"required"`
	PartySize    int    `json:"party_size" binding:"required"`
	Currency     string `json:"currency"` // wallet charge currency; default UGX
}

// CancelPreview is GET /v1/bookings/:id/cancel-preview.
type CancelPreview struct {
	BookingID          string `json:"booking_id"`
	Policy             string `json:"cancellation_policy"`
	RefundableMinor    int64  `json:"refundable_minor"`
	RefundCurrency     string `json:"refund_currency"`
	RefundFractionBps  int    `json:"refund_fraction_bps"`
	HoursUntilStart    float64 `json:"hours_until_start"`
	CanCancel          bool   `json:"can_cancel"`
	Reason             string `json:"reason,omitempty"`
}

// ExperienceList is a paginated catalogue page.
type ExperienceList struct {
	Items      []Experience `json:"items"`
	Total      int64        `json:"total"`
	Page       int          `json:"page"`
	PageSize   int          `json:"page_size"`
}

// BookingList is the tourist booking history.
type BookingList struct {
	Items []Booking `json:"items"`
}

// BulkSlotsRequest creates slots across a date range.
type BulkSlotsRequest struct {
	StartsAt    time.Time `json:"starts_at" binding:"required"`
	EndsAt      time.Time `json:"ends_at" binding:"required"`
	IntervalHrs int       `json:"interval_hours"`
	Capacity    int       `json:"capacity" binding:"required"`
	DailyTimes  []string  `json:"daily_times"` // HH:MM in UTC; if set, one slot per day per time
	// Weekdays restricts daily_times generation: 0=Sunday … 6=Saturday. Empty = all days.
	Weekdays []int `json:"weekdays"`
}

// RejectExperienceRequest sends a pending_review listing back to draft with a note.
type RejectExperienceRequest struct {
	Note string `json:"note" binding:"required"`
}

// SupplierRequest is create/update body for suppliers.
type SupplierRequest struct {
	Name           string `json:"name" binding:"required"`
	LicenceNumber  string `json:"licence_number"`
	ContactName    string `json:"contact_name"`
	ContactEmail   string `json:"contact_email"`
	PayoutCurrency string `json:"payout_currency"`
	Status         string `json:"status"`
}

// ExperienceRequest is create/update body for staff-curated experiences.
// supplier_id is required on create; optional on update of guide/org-owned listings.
type ExperienceRequest struct {
	SupplierID         string   `json:"supplier_id"`
	Kind               string   `json:"kind"`
	ScheduleType       string   `json:"schedule_type"`
	AnnualMonth        *int     `json:"annual_month"`
	AnnualDay          *int     `json:"annual_day"`
	Title              string   `json:"title" binding:"required"`
	Slug               string   `json:"slug"`
	Summary            string   `json:"summary"`
	Description        string   `json:"description"`
	Region             string   `json:"region"`
	Category           string   `json:"category"`
	DurationMinutes    int      `json:"duration_minutes"`
	PriceMinor         int64    `json:"price_minor" binding:"required"`
	PriceCurrency      string   `json:"price_currency"`
	MaxPartySize       int      `json:"max_party_size"`
	Includes           []string `json:"includes"`
	CancellationPolicy string   `json:"cancellation_policy"`
	CommissionBps      *int     `json:"commission_bps"`
	Media              []string `json:"media"`
	// StartsAt seeds the first slot for one_time events (and optional first occurrence for annual).
	StartsAt *time.Time `json:"starts_at"`
	Capacity int        `json:"capacity"`
}

// GuideExperienceRequest is create/update body for guide-owned listings.
type GuideExperienceRequest struct {
	Kind               string   `json:"kind"`
	ScheduleType       string   `json:"schedule_type"`
	AnnualMonth        *int     `json:"annual_month"`
	AnnualDay          *int     `json:"annual_day"`
	Title              string   `json:"title" binding:"required"`
	Slug               string   `json:"slug"`
	Summary            string   `json:"summary"`
	Description        string   `json:"description"`
	Region             string   `json:"region"`
	Category           string   `json:"category"`
	DurationMinutes    int      `json:"duration_minutes"`
	PriceMinor         int64    `json:"price_minor" binding:"required"`
	PriceCurrency      string   `json:"price_currency"` // defaults to guide local currency (UGX)
	MaxPartySize       int      `json:"max_party_size"`
	Includes           []string `json:"includes"`
	CancellationPolicy string   `json:"cancellation_policy"`
	Media              []string `json:"media"`
	StartsAt           *time.Time `json:"starts_at"`
	Capacity           int        `json:"capacity"`
}

// OperatorListingRequest is create/update body for business-owned tours and events.
type OperatorListingRequest struct {
	Kind               string     `json:"kind"`
	ScheduleType       string     `json:"schedule_type"`
	AnnualMonth        *int       `json:"annual_month"`
	AnnualDay          *int       `json:"annual_day"`
	Title              string     `json:"title" binding:"required"`
	Slug               string     `json:"slug"`
	Summary            string     `json:"summary"`
	Description        string     `json:"description"`
	Region             string     `json:"region"`
	Category           string     `json:"category"`
	DurationMinutes    int        `json:"duration_minutes"`
	PriceMinor         int64      `json:"price_minor" binding:"required"`
	PriceCurrency      string     `json:"price_currency"`
	MaxPartySize       int        `json:"max_party_size"`
	Includes           []string   `json:"includes"`
	CancellationPolicy string     `json:"cancellation_policy"`
	Media              []string   `json:"media"`
	StartsAt           *time.Time `json:"starts_at"`
	Capacity           int        `json:"capacity"`
}

// SlotRequest is a single slot create.
type SlotRequest struct {
	StartsAt time.Time `json:"starts_at" binding:"required"`
	Capacity int       `json:"capacity" binding:"required"`
}
