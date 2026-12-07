package experiences

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"virungapay-be/internal/audit"
	"virungapay-be/internal/auth"
	"virungapay-be/internal/company"
	"virungapay-be/internal/middleware"
	"virungapay-be/internal/money"
)

// Tx runs work inside one database transaction.
type Tx func(ctx context.Context, fn func(tx *gorm.DB) error) error

// ReceiptSink derives impact receipts from booking fulfilment (optional).
type ReceiptSink interface {
	EmitBookingCompleted(ctx context.Context, tx *gorm.DB, bookingID, userID, supplierID, experienceTitle string, operatorMinor, feeMinor int64, currency string) error
}

// Config holds experience policy env overrides.
type Config struct {
	// FXRiskBearer gates who carries FX exposure between wallet charge and USD payable.
	// TODO(fx-risk): product decision — default supplier_usd_fixed for the simulation.
	FXRiskBearer string
	SimFXRate    string // PLACEHOLDER USD/UGX for SimulatedFX
}

// Service is curated tours and events booking.
type Service struct {
	store    *Repository
	ledger   company.BookingLedger
	orgs     OrgResolver
	fx       FXRateProvider
	audit    *audit.Writer
	receipts ReceiptSink
	tx       Tx
	cfg      Config
	now      func() time.Time
}

// NewService wires experience dependencies.
func NewService(store *Repository, ledger company.BookingLedger, fx FXRateProvider, audits *audit.Writer, run Tx, cfg Config) *Service {
	if strings.TrimSpace(cfg.FXRiskBearer) == "" {
		cfg.FXRiskBearer = FXRiskSupplierUSDFixed
	}
	if fx == nil {
		fx = NewSimulatedFX(cfg.SimFXRate, "simulated")
	}
	return &Service{
		store: store, ledger: ledger, fx: fx, audit: audits, tx: run, cfg: cfg,
		now: func() time.Time { return time.Now().UTC() },
	}
}

// SetOrgResolver attaches organisation membership lookups for business listings.
func (s *Service) SetOrgResolver(orgs OrgResolver) {
	s.orgs = orgs
}

// SetReceiptSink attaches impact receipt generation.
func (s *Service) SetReceiptSink(sink ReceiptSink) {
	s.receipts = sink
}

func staff(role string) bool {
	switch role {
	case auth.RoleVAOps, auth.RoleVAFinance, auth.RoleVASuperadmin:
		return true
	default:
		return false
	}
}

// ListPublished is GET /v1/experiences.
func (s *Service) ListPublished(ctx context.Context, f ListFilter) (ExperienceList, error) {
	f.PublishedOnly = true
	items, total, err := s.store.ListExperiences(ctx, f)
	if err != nil {
		return ExperienceList{}, middleware.Internal("internal_error", "internal server error")
	}
	page, size := f.Page, f.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 20
	}
	return ExperienceList{Items: items, Total: total, Page: page, PageSize: size}, nil
}

// GetBySlug is GET /v1/experiences/:slug.
func (s *Service) GetBySlug(ctx context.Context, slug string) (Experience, error) {
	exp, err := s.store.ExperienceBySlug(ctx, strings.TrimSpace(slug))
	if errors.Is(err, errNotFound) {
		return Experience{}, middleware.NotFound("not_found", "tour was not found")
	}
	if err != nil {
		return Experience{}, middleware.Internal("internal_error", "internal server error")
	}
	if exp.Status != StatusPublished {
		return Experience{}, middleware.NotFound("not_found", "tour was not found")
	}
	slots, err := s.store.NextSlots(ctx, exp.ID, s.now(), 12)
	if err != nil {
		return Experience{}, middleware.Internal("internal_error", "internal server error")
	}
	exp.NextSlots = slots
	sup, err := s.store.SupplierByID(ctx, exp.SupplierID)
	if err == nil {
		exp.Supplier = &sup
	}
	return exp, nil
}

// CreateBooking is POST /v1/bookings (Idempotency-Key required).
func (s *Service) CreateBooking(ctx context.Context, userID, role, idemKey string, req CreateBookingRequest) (Booking, error) {
	if role != auth.RoleTourist {
		return Booking{}, middleware.Forbidden("forbidden", "only a tourist can book a tour")
	}
	idemKey = strings.TrimSpace(idemKey)
	if idemKey == "" {
		return Booking{}, middleware.Invalid("invalid_request", "Idempotency-Key header is required")
	}
	if existing, err := s.store.BookingByIdempotency(ctx, idemKey); err == nil {
		return existing, nil
	} else if !errors.Is(err, errNotFound) {
		return Booking{}, middleware.Internal("internal_error", "internal server error")
	}
	if req.PartySize <= 0 {
		return Booking{}, middleware.Invalid("invalid_request", "party_size must be at least 1")
	}
	walletCurrency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if walletCurrency == "" {
		walletCurrency = "UGX"
	}
	if !money.Valid(walletCurrency) {
		return Booking{}, middleware.Invalid("invalid_request", "unsupported currency")
	}

	exp, err := s.store.ExperienceByID(ctx, req.ExperienceID)
	if errors.Is(err, errNotFound) {
		return Booking{}, middleware.NotFound("not_found", "tour was not found")
	}
	if err != nil {
		return Booking{}, middleware.Internal("internal_error", "internal server error")
	}
	if exp.Status != StatusPublished {
		return Booking{}, middleware.Unprocessable("experience_not_bookable", "that tour is not available to book")
	}
	if req.PartySize > exp.MaxPartySize {
		return Booking{}, middleware.Unprocessable("party_too_large", "party exceeds the maximum size for this tour")
	}

	priceTotal := exp.PriceMinor * int64(req.PartySize)
	if err := s.ledger.EnsureTouristWallet(ctx, userID); err != nil {
		return Booking{}, err
	}

	var created Booking
	err = s.tx(ctx, func(tx *gorm.DB) error {
		if existing, findErr := s.store.BookingByIdempotency(ctx, idemKey); findErr == nil {
			created = existing
			return nil
		} else if !errors.Is(findErr, errNotFound) {
			return findErr
		}

		slot, lockErr := s.store.LockSlot(ctx, tx, req.SlotID)
		if errors.Is(lockErr, errNotFound) {
			return middleware.NotFound("not_found", "slot was not found")
		}
		if lockErr != nil {
			return lockErr
		}
		if slot.ExperienceID != exp.ID {
			return middleware.Invalid("invalid_request", "slot does not belong to that tour")
		}
		if slot.StartsAt.Before(s.now()) {
			return middleware.Unprocessable("slot_in_past", "that slot has already started")
		}
		if slot.BookedCount+req.PartySize > slot.Capacity {
			return middleware.Unprocessable("slot_full", "not enough remaining seats on that slot")
		}

		rate, source, lockedAt, rateErr := s.fx.Rate(ctx, exp.PriceCurrency, walletCurrency)
		if rateErr != nil {
			return middleware.Unprocessable("fx_unavailable", "could not lock an FX rate for this booking")
		}
		charged, convErr := money.ConvertMinor(priceTotal, exp.PriceCurrency, walletCurrency, rate)
		if convErr != nil {
			return middleware.Unprocessable("fx_unavailable", "could not convert the tour price")
		}
		if charged <= 0 {
			return middleware.Unprocessable("amount_too_small", "converted charge is too small")
		}

		available, availErr := s.ledger.TouristAvailableMinor(ctx, userID, walletCurrency)
		if availErr != nil {
			return availErr
		}
		if available < charged {
			return middleware.Unprocessable("insufficient_balance", "This wallet does not have enough for that amount.")
		}

		holdID, holdErr := s.ledger.HoldBooking(ctx, tx, userID, charged, walletCurrency, exp.Title)
		if holdErr != nil {
			return holdErr
		}
		if incErr := s.store.IncrementBooked(ctx, tx, slot.ID, req.PartySize); incErr != nil {
			if errors.Is(incErr, errInsufficientCapacity) {
				return middleware.Unprocessable("slot_full", "not enough remaining seats on that slot")
			}
			return incErr
		}

		ref, refErr := shortReference()
		if refErr != nil {
			return refErr
		}
		locked := lockedAt.UTC()
		risk := s.cfg.FXRiskBearer
		if strings.EqualFold(exp.PriceCurrency, walletCurrency) {
			risk = FXRiskSameCurrency
		}
		created = Booking{
			ID: uuid.NewString(), UserID: userID, ExperienceID: exp.ID, SlotID: slot.ID,
			PartySize: req.PartySize, Status: BookingConfirmed, Reference: ref,
			PriceTotalMinor: priceTotal, PriceCurrency: exp.PriceCurrency,
			ChargedMinor: charged, ChargedCurrency: walletCurrency,
			FXRate: rate, FXRateSource: source, FXLockedAt: &locked,
			HoldGroupID: holdID, IdempotencyKey: idemKey,
			FXRiskBearer: risk,
			CreatedAt: s.now(), UpdatedAt: s.now(),
		}
		if insertErr := s.store.InsertBooking(ctx, tx, created); insertErr != nil {
			if isUniqueViolation(insertErr) {
				existing, findErr := s.store.BookingByIdempotency(ctx, idemKey)
				if findErr == nil {
					created = existing
					return nil
				}
			}
			return insertErr
		}
		if s.audit != nil {
			_ = s.audit.Write(ctx, tx, audit.Entry{
				ActorUserID: userID, Action: "booking.created",
				EntityType: "experience_booking", EntityID: created.ID, After: created,
			})
		}
		return nil
	})
	if err != nil {
		return Booking{}, err
	}
	return created, nil
}

// ListBookings is GET /v1/bookings.
func (s *Service) ListBookings(ctx context.Context, userID, role string) (BookingList, error) {
	if role != auth.RoleTourist {
		return BookingList{}, middleware.Forbidden("forbidden", "only a tourist can list their bookings")
	}
	items, err := s.store.ListBookingsByUser(ctx, userID)
	if err != nil {
		return BookingList{}, middleware.Internal("internal_error", "internal server error")
	}
	return BookingList{Items: items}, nil
}

// GetBooking is GET /v1/bookings/:id.
func (s *Service) GetBooking(ctx context.Context, userID, role, id string) (Booking, error) {
	b, err := s.store.BookingByID(ctx, id)
	if errors.Is(err, errNotFound) {
		return Booking{}, middleware.NotFound("not_found", "booking was not found")
	}
	if err != nil {
		return Booking{}, middleware.Internal("internal_error", "internal server error")
	}
	if role != auth.RoleTourist || b.UserID != userID {
		if !staff(role) {
			return Booking{}, middleware.Forbidden("forbidden", "you cannot view that booking")
		}
	}
	exp, _ := s.store.ExperienceByID(ctx, b.ExperienceID)
	slot, _ := s.store.SlotByID(ctx, b.SlotID)
	b.Experience = &exp
	b.Slot = &slot
	return b, nil
}

// CancelPreview is GET /v1/bookings/:id/cancel-preview.
func (s *Service) CancelPreview(ctx context.Context, userID, role, id string) (CancelPreview, error) {
	b, err := s.GetBooking(ctx, userID, role, id)
	if err != nil {
		return CancelPreview{}, err
	}
	if b.UserID != userID && !staff(role) {
		return CancelPreview{}, middleware.Forbidden("forbidden", "you cannot cancel that booking")
	}
	return s.previewCancel(ctx, b)
}

func (s *Service) previewCancel(ctx context.Context, b Booking) (CancelPreview, error) {
	preview := CancelPreview{
		BookingID: b.ID, RefundCurrency: b.ChargedCurrency,
	}
	if b.Status == BookingFulfilled {
		preview.CanCancel = false
		preview.Reason = "fulfilled bookings cannot be cancelled"
		return preview, nil
	}
	if b.Status == BookingCancelled {
		preview.CanCancel = false
		preview.Reason = "booking is already cancelled"
		return preview, nil
	}
	exp, err := s.store.ExperienceByID(ctx, b.ExperienceID)
	if err != nil {
		return CancelPreview{}, middleware.Internal("internal_error", "internal server error")
	}
	slot, err := s.store.SlotByID(ctx, b.SlotID)
	if err != nil {
		return CancelPreview{}, middleware.Internal("internal_error", "internal server error")
	}
	hours := HoursUntil(s.now(), slot.StartsAt)
	frac := RefundFractionBps(exp.CancellationPolicy, hours)
	refundable := (b.ChargedMinor * int64(frac)) / 10000
	preview.Policy = exp.CancellationPolicy
	preview.HoursUntilStart = hours
	preview.RefundFractionBps = frac
	preview.RefundableMinor = refundable
	preview.CanCancel = true
	return preview, nil
}

// CancelBooking is POST /v1/bookings/:id/cancel.
func (s *Service) CancelBooking(ctx context.Context, userID, role, id string) (Booking, error) {
	if role != auth.RoleTourist && !staff(role) {
		return Booking{}, middleware.Forbidden("forbidden", "you cannot cancel that booking")
	}
	var out Booking
	err := s.tx(ctx, func(tx *gorm.DB) error {
		b, err := s.store.LockBooking(ctx, tx, id)
		if errors.Is(err, errNotFound) {
			return middleware.NotFound("not_found", "booking was not found")
		}
		if err != nil {
			return err
		}
		if b.UserID != userID && !staff(role) {
			return middleware.Forbidden("forbidden", "you cannot cancel that booking")
		}
		if b.Status == BookingFulfilled {
			return middleware.Unprocessable("not_cancellable", "fulfilled bookings cannot be cancelled")
		}
		if b.Status == BookingCancelled {
			out = b
			return nil
		}
		exp, err := s.store.ExperienceByID(ctx, b.ExperienceID)
		if err != nil {
			return err
		}
		slot, err := s.store.LockSlot(ctx, tx, b.SlotID)
		if err != nil {
			return err
		}
		hours := HoursUntil(s.now(), slot.StartsAt)
		frac := RefundFractionBps(exp.CancellationPolicy, hours)
		refundable := (b.ChargedMinor * int64(frac)) / 10000

		if refundable > 0 {
			refundID, refundErr := s.ledger.RefundBooking(ctx, tx, b.UserID, refundable, b.ChargedCurrency, exp.Title)
			if refundErr != nil {
				return refundErr
			}
			b.RefundGroupID = refundID
			b.RefundedMinor = refundable
		} else if b.ChargedMinor > 0 {
			// Non-refundable: release is a capture of the full hold as platform retention.
			// Leave funds in ova; no tourist credit. Record zero refund.
			b.RefundedMinor = 0
		}

		if decErr := s.store.DecrementBooked(ctx, tx, b.SlotID, b.PartySize); decErr != nil {
			return decErr
		}
		b.Status = BookingCancelled
		b.UpdatedAt = s.now()
		if updErr := s.store.UpdateBooking(ctx, tx, b); updErr != nil {
			return updErr
		}
		if s.audit != nil {
			_ = s.audit.Write(ctx, tx, audit.Entry{
				ActorUserID: userID, Action: "booking.cancelled",
				EntityType: "experience_booking", EntityID: b.ID, After: b,
			})
		}
		out = b
		return nil
	})
	if err != nil {
		return Booking{}, err
	}
	return out, nil
}

// FulfilBooking is POST /admin/v1/bookings/:id/fulfil.
func (s *Service) FulfilBooking(ctx context.Context, actorID, role, id string) (Booking, error) {
	if !staff(role) {
		return Booking{}, middleware.Forbidden("forbidden", "staff only")
	}
	var out Booking
	err := s.tx(ctx, func(tx *gorm.DB) error {
		b, err := s.store.LockBooking(ctx, tx, id)
		if errors.Is(err, errNotFound) {
			return middleware.NotFound("not_found", "booking was not found")
		}
		if err != nil {
			return err
		}
		if b.Status == BookingFulfilled {
			out = b
			return nil
		}
		if b.Status != BookingConfirmed {
			return middleware.Unprocessable("not_fulfillable", "only confirmed bookings can be fulfilled")
		}
		exp, err := s.store.ExperienceByID(ctx, b.ExperienceID)
		if err != nil {
			return err
		}
		// Commission and payable are in the experience price currency (UGX for guide listings).
		commissionPrice := money.FeeMinor(b.PriceTotalMinor, 0, exp.CommissionBps)
		payeeAmount := b.PriceTotalMinor - commissionPrice
		if payeeAmount < 0 {
			payeeAmount = 0
		}
		// Capture moves commission into fee wallet in the charged (hold) currency.
		commissionCharged, convErr := money.ConvertMinor(commissionPrice, b.PriceCurrency, b.ChargedCurrency, b.FXRate)
		if convErr != nil {
			return middleware.Unprocessable("fx_unavailable", "could not convert commission with locked rate")
		}
		captureID, capErr := s.ledger.CaptureBooking(ctx, tx, commissionCharged, b.ChargedCurrency, exp.Title)
		if capErr != nil {
			return capErr
		}
		b.CommissionMinor = commissionPrice
		b.SupplierPayableMinor = payeeAmount
		b.CaptureGroupID = captureID
		b.Status = BookingFulfilled
		b.UpdatedAt = s.now()
		if updErr := s.store.UpdateBooking(ctx, tx, b); updErr != nil {
			return updErr
		}
		payeeUserID := exp.GuideUserID
		if payeeUserID == "" && exp.OrganisationID != "" && s.orgs != nil {
			if ownerID, ownErr := s.orgs.OwnerUserID(ctx, exp.OrganisationID); ownErr == nil {
				payeeUserID = ownerID
			}
		}
		payable := Payable{
			ID: uuid.NewString(), BookingID: b.ID, SupplierID: exp.SupplierID,
			PayeeUserID: payeeUserID, AmountMinor: payeeAmount, Currency: b.PriceCurrency,
			Status: PayableAccrued, CreatedAt: s.now(), UpdatedAt: s.now(),
		}
		if payErr := s.store.InsertPayable(ctx, tx, payable); payErr != nil {
			return payErr
		}
		if s.receipts != nil {
			recipient := exp.SupplierID
			if recipient == "" {
				recipient = payeeUserID
			}
			if emitErr := s.receipts.EmitBookingCompleted(ctx, tx, b.ID, b.UserID, recipient, exp.Title, payeeAmount, commissionPrice, b.PriceCurrency); emitErr != nil {
				return emitErr
			}
		}
		if s.audit != nil {
			_ = s.audit.Write(ctx, tx, audit.Entry{
				ActorUserID: actorID, Action: "booking.fulfilled",
				EntityType: "experience_booking", EntityID: b.ID, After: b,
			})
		}
		out = b
		return nil
	})
	if err != nil {
		return Booking{}, err
	}
	return out, nil
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(title string) string {
	s := strings.ToLower(strings.TrimSpace(title))
	s = slugRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		s = "experience"
	}
	if len(s) > 60 {
		s = s[:60]
		s = strings.Trim(s, "-")
	}
	return s
}

func shortReference() (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	buf := make([]byte, 6)
	for i := range buf {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return "", err
		}
		buf[i] = alphabet[n.Int64()]
	}
	return "VX-" + string(buf), nil
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "duplicate") || strings.Contains(msg, "unique")
}

func validPolicy(p string) bool {
	switch p {
	case PolicyFlexible, PolicyModerate, PolicyStrict:
		return true
	default:
		return false
	}
}

func validSupplierStatus(s string) bool {
	switch s {
	case SupplierPending, SupplierActive, SupplierSuspended:
		return true
	default:
		return false
	}
}

func printableName(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

func (s *Service) ensureUniqueSlug(ctx context.Context, base, excludeID string) (string, error) {
	candidate := base
	for i := 0; i < 50; i++ {
		existing, err := s.store.ExperienceBySlug(ctx, candidate)
		if errors.Is(err, errNotFound) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
		if existing.ID == excludeID {
			return candidate, nil
		}
		candidate = fmt.Sprintf("%s-%d", base, i+2)
	}
	return "", middleware.Conflict("slug_taken", "could not allocate a unique slug")
}
