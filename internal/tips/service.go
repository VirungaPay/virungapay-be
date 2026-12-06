package tips

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"virungapay-be/internal/audit"
	"virungapay-be/internal/auth"
	"virungapay-be/internal/company"
	"virungapay-be/internal/crypto"
	"virungapay-be/internal/middleware"
	"virungapay-be/internal/money"
	"virungapay-be/internal/payout"
	"virungapay-be/internal/sms"
)

// Tx runs work inside one database transaction.
type Tx func(ctx context.Context, fn func(tx *gorm.DB) error) error

// ReceiptSink derives impact receipts from tip lifecycle events (optional).
type ReceiptSink interface {
	EmitTipCompleted(ctx context.Context, tx *gorm.DB, tipID, userID, payeeID, payeeRole string, amountMinor, feeMinor int64, currency string) error
	EmitTipRefunded(ctx context.Context, tx *gorm.DB, tipID string) error
}

// Config holds tip policy env overrides and provider knobs.
type Config struct {
	PIIKey            string
	WebhookSecret     string
	DisplayUSDRate    string // PLACEHOLDER USD/UGX rate for guide display conversion
	ResolveRatePerMin int
}

// Service is fair-price tipping.
type Service struct {
	store    *Repository
	ledger   company.TipLedger
	payout   payout.Provider
	sms      sms.Notifier
	audit    *audit.Writer
	receipts ReceiptSink
	cipher   *crypto.MSISDN
	tx       Tx
	cfg      Config
	now      func() time.Time
	resolve  sync.Map // ip -> []time.Time
}

// NewService wires tip dependencies.
func NewService(store *Repository, ledger company.TipLedger, provider payout.Provider, notifier sms.Notifier, audits *audit.Writer, run Tx, cipher *crypto.MSISDN, cfg Config) *Service {
	if cfg.ResolveRatePerMin <= 0 {
		cfg.ResolveRatePerMin = 30 // PLACEHOLDER
	}
	if strings.TrimSpace(cfg.DisplayUSDRate) == "" {
		cfg.DisplayUSDRate = "3700" // PLACEHOLDER fictional USD/UGX
	}
	return &Service{
		store: store, ledger: ledger, payout: provider, sms: notifier, audit: audits,
		cipher: cipher, tx: run, cfg: cfg, now: func() time.Time { return time.Now().UTC() },
	}
}

// SetReceiptSink attaches impact receipt generation (called after construction to avoid import cycles).
func (s *Service) SetReceiptSink(sink ReceiptSink) {
	s.receipts = sink
}

var validRoles = map[string]bool{
	"guide": true, "tracker": true, "porter": true, "driver": true,
	"cook": true, "artisan": true, "community_group": true, "other": true,
}

func (s *Service) Guide(ctx context.Context, region, kind string) ([]GuideEntry, string, error) {
	entries, err := s.store.CurrentGuide(ctx, region, kind)
	if err != nil {
		return nil, "", middleware.Internal("internal_error", "internal server error")
	}
	for i := range entries {
		if entries[i].Currency == "UGX" {
			usd, convErr := money.ConvertMinor(entries[i].SuggestedMinor, "UGX", "USD", s.cfg.DisplayUSDRate)
			if convErr == nil {
				entries[i].SuggestedUSDMinor = usd
			}
		}
	}
	etag := guideETag(entries)
	return entries, etag, nil
}

func guideETag(entries []GuideEntry) string {
	h := sha256.New()
	for _, e := range entries {
		fmt.Fprintf(h, "%s:%d:%v;", e.ID, e.Version, e.SuggestedMinor)
	}
	return `"` + hex.EncodeToString(h.Sum(nil)) + `"`
}

func (s *Service) ResolvePayee(ctx context.Context, token, clientIP string) (PublicPayee, error) {
	if !s.allowResolve(clientIP) {
		return PublicPayee{}, middleware.Unavailable("rate_limited", "too many lookup attempts, try again shortly")
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return PublicPayee{}, middleware.Invalid("invalid_request", "token is required")
	}
	payee, err := s.store.PayeeByToken(ctx, token)
	if errors.Is(err, errNotFound) {
		return PublicPayee{}, middleware.NotFound("not_found", "payee was not found")
	}
	if err != nil {
		return PublicPayee{}, middleware.Internal("internal_error", "internal server error")
	}
	return PublicPayee{
		ID: payee.ID, DisplayName: payee.DisplayName, Role: payee.Role, PhotoURL: payee.PhotoURL,
		MSISDNLast4: payee.MSISDNLast4, Status: payee.Status,
	}, nil
}

func (s *Service) allowResolve(ip string) bool {
	now := s.now()
	windowStart := now.Add(-time.Minute)
	raw, _ := s.resolve.LoadOrStore(ip, []time.Time{})
	times := raw.([]time.Time)
	kept := times[:0]
	for _, t := range times {
		if t.After(windowStart) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= s.cfg.ResolveRatePerMin {
		s.resolve.Store(ip, kept)
		return false
	}
	kept = append(kept, now)
	s.resolve.Store(ip, kept)
	return true
}

func (s *Service) CreateTip(ctx context.Context, userID, role, idemKey string, req CreateTipRequest) (Tip, error) {
	if role != auth.RoleTourist {
		return Tip{}, middleware.Forbidden("forbidden", "only a tourist can send a tip")
	}
	idemKey = strings.TrimSpace(idemKey)
	if idemKey == "" {
		return Tip{}, middleware.Invalid("invalid_request", "Idempotency-Key header is required")
	}
	if existing, err := s.store.TipByIdempotency(ctx, idemKey); err == nil {
		return existing, nil
	} else if !errors.Is(err, errNotFound) {
		return Tip{}, middleware.Internal("internal_error", "internal server error")
	}

	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency == "" {
		currency = "UGX"
	}
	if !money.Valid(currency) {
		return Tip{}, middleware.Invalid("invalid_request", "unsupported currency")
	}
	message := strings.TrimSpace(req.Message)
	if len(message) > 140 {
		return Tip{}, middleware.Invalid("invalid_request", "message must be 140 characters or fewer")
	}
	if req.AmountMinor <= 0 {
		return Tip{}, middleware.Invalid("invalid_request", "enter a tip amount")
	}

	limits, err := s.store.Limits(ctx)
	if err != nil {
		return Tip{}, middleware.Internal("internal_error", "internal server error")
	}
	if currency != limits.Currency {
		return Tip{}, middleware.Unprocessable("unsupported_currency", "tips use "+limits.Currency)
	}
	if req.AmountMinor > limits.MaxTipMinor {
		return Tip{}, middleware.Unprocessable("tip_too_large", "that tip is above the limit")
	}

	payee, ciphertext, nonce, err := s.store.PayeeByID(ctx, req.PayeeID)
	if errors.Is(err, errNotFound) {
		return Tip{}, middleware.NotFound("not_found", "payee was not found")
	}
	if err != nil {
		return Tip{}, middleware.Internal("internal_error", "internal server error")
	}
	if payee.Status != PayeeVerified {
		return Tip{}, middleware.Unprocessable("payee_not_payable", "only verified payees can be tipped")
	}

	fee := money.FeeMinor(req.AmountMinor, limits.FeeFlatMinor, limits.FeeBps)
	total := req.AmountMinor + fee
	if err := s.ledger.EnsureTouristWallet(ctx, userID); err != nil {
		return Tip{}, err
	}

	var tip Tip
	err = s.tx(ctx, func(tx *gorm.DB) error {
		dayStart := time.Date(s.now().Year(), s.now().Month(), s.now().Day(), 0, 0, 0, 0, time.UTC)
		spent, err := s.store.DailyTipTotal(ctx, tx, userID, currency, dayStart)
		if err != nil {
			return err
		}
		if spent+total > limits.MaxDailyTipsMinor {
			return middleware.Unprocessable("daily_tip_limit", "daily tip limit reached")
		}
		available, err := s.ledger.TouristAvailableMinor(ctx, userID, currency)
		if err != nil {
			return err
		}
		if available < total {
			return middleware.Unprocessable("insufficient_balance", "This wallet does not have enough for that amount.")
		}
		ledgerID, err := s.ledger.DebitFairTip(ctx, tx, userID, req.AmountMinor, fee, currency, payee.DisplayName)
		if err != nil {
			return err
		}
		at := s.now()
		tip = Tip{
			ID: uuid.NewString(), PayerUserID: userID, PayeeID: payee.ID,
			AmountMinor: req.AmountMinor, Currency: currency, FeeMinor: fee, Message: message,
			Status: StatusPending, IdempotencyKey: idemKey, LedgerGroupID: ledgerID,
			CreatedAt: at, UpdatedAt: at,
		}
		if err := s.store.InsertTip(ctx, tx, tip); err != nil {
			if isUniqueViolation(err) {
				existing, findErr := s.store.TipByIdempotency(ctx, idemKey)
				if findErr == nil {
					tip = existing
					return nil
				}
			}
			return err
		}
		return s.audit.Write(ctx, tx, audit.Entry{
			ActorUserID: userID, Action: "tip.create", EntityType: "tip", EntityID: tip.ID, After: tip,
		})
	})
	if err != nil {
		return Tip{}, mapErr(err)
	}

	msisdn, err := s.cipher.Decrypt(ciphertext, nonce)
	if err != nil {
		return tip, nil
	}
	s.queuePayout(ctx, tip, payee, msisdn)
	return tip, nil
}

func (s *Service) SplitTips(ctx context.Context, userID, role, idemKey string, req SplitTipRequest) ([]Tip, error) {
	if role != auth.RoleTourist {
		return nil, middleware.Forbidden("forbidden", "only a tourist can send a tip")
	}
	idemKey = strings.TrimSpace(idemKey)
	if idemKey == "" {
		return nil, middleware.Invalid("invalid_request", "Idempotency-Key header is required")
	}
	if existing, err := s.store.TipByIdempotency(ctx, idemKey+"#0"); err == nil {
		groupID := existing.GroupID
		tips, listErr := s.tipsInGroup(ctx, userID, groupID)
		if listErr == nil && len(tips) > 0 {
			return tips, nil
		}
	} else if !errors.Is(err, errNotFound) {
		return nil, middleware.Internal("internal_error", "internal server error")
	}
	message := strings.TrimSpace(req.Message)
	if len(message) > 140 {
		return nil, middleware.Invalid("invalid_request", "message must be 140 characters or fewer")
	}
	limits, err := s.store.Limits(ctx)
	if err != nil {
		return nil, middleware.Internal("internal_error", "internal server error")
	}
	currency := limits.Currency
	type line struct {
		payee      Payee
		amount     int64
		fee        int64
		ciphertext []byte
		nonce      []byte
		msisdn     string
	}
	lines := make([]line, 0, len(req.Items))
	var total int64
	for _, item := range req.Items {
		if item.AmountMinor <= 0 {
			return nil, middleware.Invalid("invalid_request", "enter a tip amount")
		}
		if item.AmountMinor > limits.MaxTipMinor {
			return nil, middleware.Unprocessable("tip_too_large", "that tip is above the limit")
		}
		payee, ciphertext, nonce, err := s.store.PayeeByID(ctx, item.PayeeID)
		if errors.Is(err, errNotFound) {
			return nil, middleware.NotFound("not_found", "payee was not found")
		}
		if err != nil {
			return nil, middleware.Internal("internal_error", "internal server error")
		}
		if payee.Status != PayeeVerified {
			return nil, middleware.Unprocessable("payee_not_payable", "only verified payees can be tipped")
		}
		msisdn, err := s.cipher.Decrypt(ciphertext, nonce)
		if err != nil {
			return nil, middleware.Internal("internal_error", "internal server error")
		}
		fee := money.FeeMinor(item.AmountMinor, limits.FeeFlatMinor, limits.FeeBps)
		total += item.AmountMinor + fee
		lines = append(lines, line{payee: payee, amount: item.AmountMinor, fee: fee, ciphertext: ciphertext, nonce: nonce, msisdn: msisdn})
	}
	if err := s.ledger.EnsureTouristWallet(ctx, userID); err != nil {
		return nil, err
	}

	groupID := uuid.NewString()
	out := make([]Tip, 0, len(lines))
	err = s.tx(ctx, func(tx *gorm.DB) error {
		dayStart := time.Date(s.now().Year(), s.now().Month(), s.now().Day(), 0, 0, 0, 0, time.UTC)
		spent, err := s.store.DailyTipTotal(ctx, tx, userID, currency, dayStart)
		if err != nil {
			return err
		}
		if spent+total > limits.MaxDailyTipsMinor {
			return middleware.Unprocessable("daily_tip_limit", "daily tip limit reached")
		}
		available, err := s.ledger.TouristAvailableMinor(ctx, userID, currency)
		if err != nil {
			return err
		}
		if available < total {
			return middleware.Unprocessable("insufficient_balance", "This wallet does not have enough for that amount.")
		}
		at := s.now()
		if err := s.store.InsertTipGroup(ctx, tx, groupID, userID, message, at); err != nil {
			return err
		}
		for i, line := range lines {
			ledgerID, err := s.ledger.DebitFairTip(ctx, tx, userID, line.amount, line.fee, currency, line.payee.DisplayName)
			if err != nil {
				return err
			}
			tip := Tip{
				ID: uuid.NewString(), GroupID: groupID, PayerUserID: userID, PayeeID: line.payee.ID,
				AmountMinor: line.amount, Currency: currency, FeeMinor: line.fee, Message: message,
				Status: StatusPending, IdempotencyKey: fmt.Sprintf("%s#%d", idemKey, i),
				LedgerGroupID: ledgerID, CreatedAt: at, UpdatedAt: at,
			}
			if err := s.store.InsertTip(ctx, tx, tip); err != nil {
				return err
			}
			if err := s.audit.Write(ctx, tx, audit.Entry{
				ActorUserID: userID, Action: "tip.create", EntityType: "tip", EntityID: tip.ID, After: tip,
			}); err != nil {
				return err
			}
			out = append(out, tip)
		}
		return nil
	})
	if err != nil {
		return nil, mapErr(err)
	}
	for i, tip := range out {
		s.queuePayout(ctx, tip, lines[i].payee, lines[i].msisdn)
	}
	return out, nil
}

func (s *Service) tipsInGroup(ctx context.Context, userID, groupID string) ([]Tip, error) {
	if groupID == "" {
		return nil, errNotFound
	}
	page, err := s.store.ListTips(ctx, userID, 100, time.Time{}, "")
	if err != nil {
		return nil, err
	}
	var out []Tip
	for _, tip := range page {
		if tip.GroupID == groupID {
			out = append(out, tip)
		}
	}
	return out, nil
}

func (s *Service) ListTips(ctx context.Context, userID, role, cursor string, limit int) (Page, error) {
	if role != auth.RoleTourist {
		return Page{}, middleware.Forbidden("forbidden", "only a tourist can list tips")
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	var cursorTime time.Time
	var cursorID string
	if cursor != "" {
		parts := strings.SplitN(cursor, "|", 2)
		if len(parts) == 2 {
			if t, err := time.Parse(time.RFC3339Nano, parts[0]); err == nil {
				cursorTime, cursorID = t, parts[1]
			}
		}
	}
	items, err := s.store.ListTips(ctx, userID, limit+1, cursorTime, cursorID)
	if err != nil {
		return Page{}, middleware.Internal("internal_error", "internal server error")
	}
	page := Page{Items: items}
	if len(items) > limit {
		last := items[limit-1]
		page.Items = items[:limit]
		page.NextCursor = last.CreatedAt.Format(time.RFC3339Nano) + "|" + last.ID
	}
	if page.Items == nil {
		page.Items = []Tip{}
	}
	return page, nil
}

func (s *Service) queuePayout(ctx context.Context, tip Tip, payee Payee, msisdn string) {
	go func() {
		ref, err := s.payout.Send(context.Background(), payout.Request{
			TipID: tip.ID, AmountMinor: tip.AmountMinor, Currency: tip.Currency,
			Network: payee.Network, MSISDN: msisdn,
		})
		at := s.now()
		status := StatusPending
		bg := context.Background()
		if err != nil {
			status = StatusFailed
			_ = s.tx(bg, func(tx *gorm.DB) error {
				_ = s.store.UpdateTipPayout(bg, tx, tip.ID, ref, status, at)
				return s.refundOnce(bg, tx, tip, payee.DisplayName)
			})
			return
		}
		_ = s.store.UpdateTipPayout(bg, nil, tip.ID, ref, status, at)
		_ = s.sms.Notify(bg, msisdn, fmt.Sprintf("VirungaPay tip of %d %s is on the way.", tip.AmountMinor, tip.Currency))
	}()
}

func (s *Service) HandlePayoutWebhook(ctx context.Context, signature string, body []byte, payload PayoutWebhook) error {
	if err := s.verifyWebhook(signature, body); err != nil {
		return middleware.Unauthorized("invalid_signature", "webhook signature is invalid")
	}
	status := strings.ToLower(strings.TrimSpace(payload.Status))
	if status != "sent" && status != "failed" {
		return middleware.Invalid("invalid_request", "status must be sent or failed")
	}
	return s.tx(ctx, func(tx *gorm.DB) error {
		tip, err := s.store.TipByProviderRef(ctx, tx, payload.Ref)
		if errors.Is(err, errNotFound) && payload.TipID != "" {
			tip, err = s.store.TipByIDForUpdate(ctx, tx, payload.TipID)
		}
		if errors.Is(err, errNotFound) {
			return middleware.NotFound("not_found", "tip was not found")
		}
		if err != nil {
			return err
		}
		payee, _, _, err := s.store.PayeeByID(ctx, tip.PayeeID)
		if err != nil {
			return err
		}
		before := tip
		at := s.now()
		switch status {
		case "sent":
			if tip.Status == StatusSent || tip.Status == StatusRefunded {
				return nil
			}
			if err := s.store.MarkTipSent(ctx, tx, tip.ID, at); err != nil {
				return err
			}
			tip.Status = StatusSent
			if err := s.emitTipCompleted(ctx, tx, tip, payee); err != nil {
				return err
			}
		case "failed":
			if tip.Status == StatusRefunded {
				return nil
			}
			if err := s.store.MarkTipFailed(ctx, tx, tip.ID, at); err != nil {
				return err
			}
			tip.Status = StatusFailed
			if err := s.refundOnce(ctx, tx, tip, payee.DisplayName); err != nil {
				return err
			}
			tip.Status = StatusRefunded
		}
		return s.audit.Write(ctx, tx, audit.Entry{
			Action: "tip.payout_webhook", EntityType: "tip", EntityID: tip.ID, Before: before, After: tip,
		})
	})
}

func (s *Service) emitTipCompleted(ctx context.Context, tx *gorm.DB, tip Tip, payee Payee) error {
	if s.receipts == nil {
		return nil
	}
	return s.receipts.EmitTipCompleted(ctx, tx, tip.ID, tip.PayerUserID, tip.PayeeID, payee.Role, tip.AmountMinor, tip.FeeMinor, tip.Currency)
}

func (s *Service) emitTipRefunded(ctx context.Context, tx *gorm.DB, tipID string) error {
	if s.receipts == nil {
		return nil
	}
	return s.receipts.EmitTipRefunded(ctx, tx, tipID)
}

func (s *Service) refundOnce(ctx context.Context, tx *gorm.DB, tip Tip, payeeName string) error {
	locked, err := s.store.TipByIDForUpdate(ctx, tx, tip.ID)
	if err != nil {
		return err
	}
	if locked.RefundGroupID != "" || locked.Status == StatusRefunded {
		return nil
	}
	refundID, err := s.ledger.RefundFairTip(ctx, tx, locked.PayerUserID, locked.AmountMinor, locked.FeeMinor, locked.Currency, payeeName)
	if err != nil {
		return err
	}
	ok, err := s.store.MarkTipRefunded(ctx, tx, locked.ID, refundID, s.now())
	if err != nil {
		return err
	}
	if !ok {
		return middleware.Conflict("refund_race", "tip was already refunded")
	}
	return s.emitTipRefunded(ctx, tx, locked.ID)
}

func (s *Service) verifyWebhook(signature string, body []byte) error {
	secret := strings.TrimSpace(s.cfg.WebhookSecret)
	if secret == "" {
		secret = "placeholder-payout-webhook-secret"
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	sum := mac.Sum(nil)
	expected := hex.EncodeToString(sum)
	sig := strings.TrimSpace(signature)
	candidates := []string{expected, "sha256=" + expected, base64.StdEncoding.EncodeToString(sum)}
	for _, want := range candidates {
		if hmac.Equal([]byte(strings.ToLower(sig)), []byte(strings.ToLower(want))) || sig == want {
			return nil
		}
	}
	return errors.New("bad signature")
}

func (s *Service) RetryPayout(ctx context.Context, actorID, role, tipID string) (Tip, error) {
	if !staff(role) {
		return Tip{}, middleware.Forbidden("forbidden", "you cannot use this route")
	}
	tip, err := s.store.TipByID(ctx, nil, tipID)
	if errors.Is(err, errNotFound) {
		return Tip{}, middleware.NotFound("not_found", "tip was not found")
	}
	if err != nil {
		return Tip{}, middleware.Internal("internal_error", "internal server error")
	}
	if tip.Status != StatusFailed && tip.Status != StatusRefunded {
		return Tip{}, middleware.Unprocessable("not_retryable", "only failed tips can be retried")
	}
	payee, ciphertext, nonce, err := s.store.PayeeByID(ctx, tip.PayeeID)
	if err != nil {
		return Tip{}, middleware.Internal("internal_error", "internal server error")
	}
	if payee.Status != PayeeVerified {
		return Tip{}, middleware.Unprocessable("payee_not_payable", "only verified payees can be tipped")
	}
	msisdn, err := s.cipher.Decrypt(ciphertext, nonce)
	if err != nil {
		return Tip{}, middleware.Internal("internal_error", "internal server error")
	}
	// Re-debit if previously refunded.
	err = s.tx(ctx, func(tx *gorm.DB) error {
		if tip.Status == StatusRefunded || tip.RefundGroupID != "" {
			ledgerID, err := s.ledger.DebitFairTip(ctx, tx, tip.PayerUserID, tip.AmountMinor, tip.FeeMinor, tip.Currency, payee.DisplayName)
			if err != nil {
				return err
			}
			return s.store.DB().WithContext(ctx).Exec(`
UPDATE tips SET status = ?, refund_group_id = '', ledger_group_id = ?, provider_ref = '', updated_at = ?
WHERE id = ?
`, StatusPending, ledgerID, s.now(), tip.ID).Error
		}
		return s.store.UpdateTipPayout(ctx, tx, tip.ID, "", StatusPending, s.now())
	})
	if err != nil {
		return Tip{}, mapErr(err)
	}
	tip.Status = StatusPending
	tip.RefundGroupID = ""
	s.queuePayout(ctx, tip, payee, msisdn)
	_ = actorID
	return tip, nil
}

func (s *Service) FailedPayouts(ctx context.Context, role string) ([]Tip, error) {
	if !staff(role) {
		return nil, middleware.Forbidden("forbidden", "you cannot use this route")
	}
	tips, err := s.store.FailedTips(ctx)
	if err != nil {
		return nil, middleware.Internal("internal_error", "internal server error")
	}
	return tips, nil
}

func staff(role string) bool {
	switch role {
	case auth.RoleVAOps, auth.RoleVAFinance, auth.RoleVASuperadmin:
		return true
	default:
		return false
	}
}

func mapErr(err error) error {
	var app *middleware.AppError
	if errors.As(err, &app) {
		return err
	}
	return middleware.Internal("internal_error", "internal server error")
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "duplicate")
}

func randomToken() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
