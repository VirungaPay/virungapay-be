package impact

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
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
	"virungapay-be/internal/middleware"
	"virungapay-be/internal/money"
)

// Tx runs work inside one database transaction.
type Tx func(ctx context.Context, fn func(tx *gorm.DB) error) error

// Config holds impact policy knobs.
type Config struct {
	RoundupMaxMinor   int64  // PLACEHOLDER default cap for round-up donations
	DisplayUSDRate    string // PLACEHOLDER USD/UGX for display tests
	ShareRatePerMin   int
	ShareDefaultHours int
}

// Service is impact receipts, donations, and share links.
type Service struct {
	store  *Repository
	ledger company.DonationLedger
	audit  *audit.Writer
	tx     Tx
	cfg    Config
	now    func() time.Time
	share  sync.Map // ip -> []time.Time
}

// NewService wires impact dependencies.
func NewService(store *Repository, ledger company.DonationLedger, audits *audit.Writer, run Tx, cfg Config) *Service {
	if cfg.RoundupMaxMinor <= 0 {
		cfg.RoundupMaxMinor = 2000 // PLACEHOLDER: 2000 UGX
	}
	if strings.TrimSpace(cfg.DisplayUSDRate) == "" {
		cfg.DisplayUSDRate = "3700" // PLACEHOLDER
	}
	if cfg.ShareRatePerMin <= 0 {
		cfg.ShareRatePerMin = 30 // PLACEHOLDER
	}
	if cfg.ShareDefaultHours <= 0 {
		cfg.ShareDefaultHours = 24 * 30
	}
	return &Service{
		store: store, ledger: ledger, audit: audits, tx: run, cfg: cfg,
		now: func() time.Time { return time.Now().UTC() },
	}
}

// EmitTipCompleted enqueues and drains tip.completed in the same transaction.
func (s *Service) EmitTipCompleted(ctx context.Context, tx *gorm.DB, tipID, userID, payeeID, payeeRole string, amountMinor, feeMinor int64, currency string) error {
	payload, err := json.Marshal(TipCompletedPayload{
		TipID: tipID, UserID: userID, PayeeID: payeeID, PayeeRole: payeeRole,
		AmountMinor: amountMinor, FeeMinor: feeMinor, Currency: currency,
	})
	if err != nil {
		return err
	}
	return s.enqueueAndProcess(ctx, tx, EventTipCompleted, SourceTip, tipID, payload)
}

// EmitTipRefunded voids any issued tip receipt.
func (s *Service) EmitTipRefunded(ctx context.Context, tx *gorm.DB, tipID string) error {
	payload, _ := json.Marshal(map[string]string{"tip_id": tipID})
	return s.enqueueAndProcess(ctx, tx, EventTipRefunded, SourceTip, tipID+":refund", payload)
}

// EmitBookingCompleted enqueues and drains booking.completed in the same transaction.
func (s *Service) EmitBookingCompleted(ctx context.Context, tx *gorm.DB, bookingID, userID, supplierID, experienceTitle string, operatorMinor, feeMinor int64, currency string) error {
	payload, err := json.Marshal(BookingCompletedPayload{
		BookingID: bookingID, UserID: userID, SupplierID: supplierID, ExperienceTitle: experienceTitle,
		OperatorMinor: operatorMinor, FeeMinor: feeMinor, Currency: currency,
	})
	if err != nil {
		return err
	}
	return s.enqueueAndProcess(ctx, tx, EventBookingCompleted, SourceBooking, bookingID, payload)
}

func (s *Service) enqueueAndProcess(ctx context.Context, tx *gorm.DB, eventType, aggregateType, aggregateID string, payload json.RawMessage) error {
	row := outboxRow{
		ID: uuid.NewString(), EventType: eventType, AggregateType: aggregateType,
		AggregateID: aggregateID, Payload: payload, CreatedAt: s.now(),
	}
	if err := s.store.InsertOutbox(ctx, tx, row); err != nil {
		return err
	}
	// Reload so OnConflict DoNothing still drains the canonical row.
	existing, err := s.store.PendingOutbox(ctx, tx, eventType, aggregateID)
	if err != nil {
		return err
	}
	return s.processOutbox(ctx, tx, existing)
}

func (s *Service) processOutbox(ctx context.Context, tx *gorm.DB, row outboxRow) error {
	if row.ProcessedAt != nil {
		return nil
	}
	var err error
	switch row.EventType {
	case EventTipCompleted:
		err = s.materializeTipReceipt(ctx, tx, row.Payload)
	case EventTipRefunded:
		var body map[string]string
		if uerr := json.Unmarshal(row.Payload, &body); uerr != nil {
			return uerr
		}
		err = s.voidBySource(ctx, tx, SourceTip, body["tip_id"], "tip refunded")
	case EventDonationCompleted:
		err = s.materializeDonationReceipt(ctx, tx, row.Payload)
	case EventBookingCompleted:
		err = s.materializeBookingReceipt(ctx, tx, row.Payload)
	default:
		err = fmt.Errorf("unknown outbox event %s", row.EventType)
	}
	if err != nil {
		return err
	}
	return s.store.MarkOutboxProcessed(ctx, tx, row.ID, s.now())
}

func (s *Service) materializeTipReceipt(ctx context.Context, tx *gorm.DB, raw json.RawMessage) error {
	var p TipCompletedPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	if _, err := s.store.ReceiptBySource(ctx, tx, SourceTip, p.TipID); err == nil {
		return nil
	} else if !errors.Is(err, errNotFound) {
		return err
	}
	total := p.AmountMinor + p.FeeMinor
	lines := BuildTipLines(p.AmountMinor, p.FeeMinor, p.Currency, p.PayeeRole)
	for i := range lines {
		lines[i].ID = uuid.NewString()
		if lines[i].RecipientType == RecipientIndividual {
			lines[i].RecipientRef = p.PayeeID
		}
	}
	if err := ReconcileLines(total, lines); err != nil {
		return err
	}
	at := s.now()
	receipt := Receipt{
		ID: uuid.NewString(), UserID: p.UserID, SourceType: SourceTip, SourceID: p.TipID,
		Reference: referenceFor(SourceTip, at), Currency: strings.ToUpper(p.Currency),
		TotalMinor: total, IssuedAt: at, Status: StatusIssued, CreatedAt: at,
	}
	return s.store.InsertReceipt(ctx, tx, receipt, lines)
}

func (s *Service) materializeBookingReceipt(ctx context.Context, tx *gorm.DB, raw json.RawMessage) error {
	var p BookingCompletedPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	if _, err := s.store.ReceiptBySource(ctx, tx, SourceBooking, p.BookingID); err == nil {
		return nil
	} else if !errors.Is(err, errNotFound) {
		return err
	}
	total := p.OperatorMinor + p.FeeMinor
	lines := BuildBookingLines(p.OperatorMinor, p.FeeMinor, p.Currency, p.ExperienceTitle)
	for i := range lines {
		lines[i].ID = uuid.NewString()
		if lines[i].RecipientType == RecipientOperator {
			lines[i].RecipientRef = p.SupplierID
		}
	}
	if err := ReconcileLines(total, lines); err != nil {
		return err
	}
	at := s.now()
	receipt := Receipt{
		ID: uuid.NewString(), UserID: p.UserID, SourceType: SourceBooking, SourceID: p.BookingID,
		Reference: referenceFor(SourceBooking, at), Currency: strings.ToUpper(p.Currency),
		TotalMinor: total, IssuedAt: at, Status: StatusIssued, CreatedAt: at,
	}
	return s.store.InsertReceipt(ctx, tx, receipt, lines)
}

func (s *Service) materializeDonationReceipt(ctx context.Context, tx *gorm.DB, raw json.RawMessage) error {
	var p DonationCompletedPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	if _, err := s.store.ReceiptBySource(ctx, tx, SourceDonation, p.DonationID); err == nil {
		return nil
	} else if !errors.Is(err, errNotFound) {
		return err
	}
	const feeMinor int64 = 0
	total := p.AmountMinor + feeMinor
	lines := BuildDonationLines(p.AmountMinor, feeMinor, p.Currency, p.ProjectName)
	for i := range lines {
		lines[i].ID = uuid.NewString()
		if lines[i].RecipientType == RecipientCommunityProject {
			lines[i].RecipientRef = p.ProjectID
		}
	}
	if err := ReconcileLines(total, lines); err != nil {
		return err
	}
	at := s.now()
	receipt := Receipt{
		ID: uuid.NewString(), UserID: p.UserID, SourceType: SourceDonation, SourceID: p.DonationID,
		Reference: referenceFor(SourceDonation, at), Currency: strings.ToUpper(p.Currency),
		TotalMinor: total, IssuedAt: at, Status: StatusIssued, TaxNote: TaxNoteDonation, CreatedAt: at,
	}
	return s.store.InsertReceipt(ctx, tx, receipt, lines)
}

func (s *Service) voidBySource(ctx context.Context, tx *gorm.DB, sourceType, sourceID, reason string) error {
	receipt, err := s.store.ReceiptBySource(ctx, tx, sourceType, sourceID)
	if errors.Is(err, errNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if receipt.Status == StatusVoid {
		return nil
	}
	return s.store.VoidReceipt(ctx, tx, receipt.ID, reason, s.now())
}

func (s *Service) ListReceipts(ctx context.Context, userID, role, cursor string, limit int) (Page, error) {
	if role != auth.RoleTourist {
		return Page{}, middleware.Forbidden("forbidden", "only a tourist can list receipts")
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
	items, err := s.store.ListReceipts(ctx, userID, limit+1, cursorTime, cursorID)
	if err != nil {
		return Page{}, middleware.Internal("internal_error", "internal server error")
	}
	page := Page{Items: items}
	if len(items) > limit {
		last := items[limit-1]
		page.Items = items[:limit]
		page.NextCursor = last.IssuedAt.Format(time.RFC3339Nano) + "|" + last.ID
	}
	if page.Items == nil {
		page.Items = []Receipt{}
	}
	return page, nil
}

func (s *Service) GetReceipt(ctx context.Context, userID, role, id string) (Receipt, error) {
	if role != auth.RoleTourist && !staff(role) {
		return Receipt{}, middleware.Forbidden("forbidden", "you cannot view this receipt")
	}
	receipt, err := s.store.ReceiptByID(ctx, nil, id)
	if errors.Is(err, errNotFound) {
		return Receipt{}, middleware.NotFound("not_found", "receipt was not found")
	}
	if err != nil {
		return Receipt{}, middleware.Internal("internal_error", "internal server error")
	}
	if role == auth.RoleTourist && receipt.UserID != userID {
		return Receipt{}, middleware.NotFound("not_found", "receipt was not found")
	}
	return receipt, nil
}

func (s *Service) GetReceiptByReference(ctx context.Context, role, reference string) (Receipt, error) {
	if !staff(role) {
		return Receipt{}, middleware.Forbidden("forbidden", "you cannot use this route")
	}
	receipt, err := s.store.ReceiptByReference(ctx, nil, reference)
	if errors.Is(err, errNotFound) {
		return Receipt{}, middleware.NotFound("not_found", "receipt was not found")
	}
	if err != nil {
		return Receipt{}, middleware.Internal("internal_error", "internal server error")
	}
	return receipt, nil
}

func (s *Service) VoidReceipt(ctx context.Context, actorID, role, id string, reason string) (Receipt, error) {
	if !staff(role) {
		return Receipt{}, middleware.Forbidden("forbidden", "you cannot use this route")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return Receipt{}, middleware.Invalid("invalid_request", "void reason is required")
	}
	var out Receipt
	err := s.tx(ctx, func(tx *gorm.DB) error {
		before, err := s.store.ReceiptByID(ctx, tx, id)
		if errors.Is(err, errNotFound) {
			return middleware.NotFound("not_found", "receipt was not found")
		}
		if err != nil {
			return err
		}
		if before.Status == StatusVoid {
			out = before
			return nil
		}
		if err := s.store.VoidReceipt(ctx, tx, id, reason, s.now()); err != nil {
			return err
		}
		after, err := s.store.ReceiptByID(ctx, tx, id)
		if err != nil {
			return err
		}
		out = after
		return s.audit.Write(ctx, tx, audit.Entry{
			ActorUserID: actorID, Action: "receipt.void", EntityType: "receipt", EntityID: id,
			Before: before, After: after,
		})
	})
	if err != nil {
		return Receipt{}, mapErr(err)
	}
	return out, nil
}

func (s *Service) Summary(ctx context.Context, userID, role string, from, to time.Time) (Summary, error) {
	if role != auth.RoleTourist {
		return Summary{}, middleware.Forbidden("forbidden", "only a tourist can view impact summary")
	}
	return s.buildSummary(ctx, userID, from, to)
}

func (s *Service) buildSummary(ctx context.Context, userID string, from, to time.Time) (Summary, error) {
	lines, err := s.store.SummaryLines(ctx, userID, from, to)
	if err != nil {
		return Summary{}, middleware.Internal("internal_error", "internal server error")
	}
	byCat := map[string]int64{}
	byType := map[string]int64{}
	var total, individuals int64
	currency := "UGX"
	for _, line := range lines {
		if line.Currency != "" {
			currency = line.Currency
		}
		byCat[line.Category] += line.AmountMinor
		byType[line.RecipientType] += line.AmountMinor
		total += line.AmountMinor
		if line.RecipientType == RecipientIndividual {
			individuals += line.AmountMinor
		}
	}
	people, err := s.store.DistinctIndividuals(ctx, userID, from, to)
	if err != nil {
		return Summary{}, middleware.Internal("internal_error", "internal server error")
	}
	names, err := s.store.DonatedProjectNames(ctx, userID, from, to)
	if err != nil {
		return Summary{}, middleware.Internal("internal_error", "internal server error")
	}
	sum := Summary{
		Currency: currency, TotalMinor: total, ByCategory: byCat, ByRecipientType: byType,
		LocalPeoplePaid: people, ShareToIndividualsBps: ShareToIndividualsBps(individuals, total),
		ProjectNames: names,
	}
	if !from.IsZero() {
		sum.From = &from
	}
	if !to.IsZero() {
		sum.To = &to
	}
	if sum.ByCategory == nil {
		sum.ByCategory = map[string]int64{}
	}
	if sum.ByRecipientType == nil {
		sum.ByRecipientType = map[string]int64{}
	}
	if sum.ProjectNames == nil {
		sum.ProjectNames = []string{}
	}
	return sum, nil
}

func (s *Service) ListProjects(ctx context.Context) ([]Project, error) {
	projects, err := s.store.ListProjects(ctx, true)
	if err != nil {
		return nil, middleware.Internal("internal_error", "internal server error")
	}
	if projects == nil {
		projects = []Project{}
	}
	return projects, nil
}

func (s *Service) AdminListProjects(ctx context.Context, role string) ([]Project, error) {
	if !staff(role) {
		return nil, middleware.Forbidden("forbidden", "you cannot use this route")
	}
	projects, err := s.store.ListProjects(ctx, false)
	if err != nil {
		return nil, middleware.Internal("internal_error", "internal server error")
	}
	if projects == nil {
		projects = []Project{}
	}
	return projects, nil
}

func (s *Service) CreateProject(ctx context.Context, actorID, role string, req ProjectWriteRequest) (Project, error) {
	if !staff(role) {
		return Project{}, middleware.Forbidden("forbidden", "you cannot use this route")
	}
	status := strings.TrimSpace(req.Status)
	if status == "" {
		status = ProjectDraft
	}
	if !validProjectStatus(status) {
		return Project{}, middleware.Invalid("invalid_request", "invalid project status")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return Project{}, middleware.Invalid("invalid_request", "name is required")
	}
	at := s.now()
	p := Project{
		ID: uuid.NewString(), Name: name, Description: strings.TrimSpace(req.Description),
		PartnerOrg: strings.TrimSpace(req.PartnerOrg), Region: strings.TrimSpace(req.Region),
		Status: status, ImageURL: strings.TrimSpace(req.ImageURL), CreatedAt: at, UpdatedAt: at,
	}
	err := s.tx(ctx, func(tx *gorm.DB) error {
		if err := s.store.InsertProject(ctx, tx, p); err != nil {
			return err
		}
		return s.audit.Write(ctx, tx, audit.Entry{
			ActorUserID: actorID, Action: "impact_project.create", EntityType: "impact_project", EntityID: p.ID, After: p,
		})
	})
	if err != nil {
		return Project{}, mapErr(err)
	}
	return p, nil
}

func (s *Service) UpdateProject(ctx context.Context, actorID, role, id string, req ProjectWriteRequest) (Project, error) {
	if !staff(role) {
		return Project{}, middleware.Forbidden("forbidden", "you cannot use this route")
	}
	status := strings.TrimSpace(req.Status)
	if status == "" {
		status = ProjectDraft
	}
	if !validProjectStatus(status) {
		return Project{}, middleware.Invalid("invalid_request", "invalid project status")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return Project{}, middleware.Invalid("invalid_request", "name is required")
	}
	var out Project
	err := s.tx(ctx, func(tx *gorm.DB) error {
		before, err := s.store.ProjectByID(ctx, tx, id)
		if errors.Is(err, errNotFound) {
			return middleware.NotFound("not_found", "project was not found")
		}
		if err != nil {
			return err
		}
		out = Project{
			ID: id, Name: name, Description: strings.TrimSpace(req.Description),
			PartnerOrg: strings.TrimSpace(req.PartnerOrg), Region: strings.TrimSpace(req.Region),
			Status: status, ImageURL: strings.TrimSpace(req.ImageURL),
			CreatedAt: before.CreatedAt, UpdatedAt: s.now(),
		}
		if err := s.store.UpdateProject(ctx, tx, out); err != nil {
			return err
		}
		return s.audit.Write(ctx, tx, audit.Entry{
			ActorUserID: actorID, Action: "impact_project.update", EntityType: "impact_project", EntityID: id,
			Before: before, After: out,
		})
	})
	if err != nil {
		return Project{}, mapErr(err)
	}
	return out, nil
}

func (s *Service) DeleteProject(ctx context.Context, actorID, role, id string) error {
	if !staff(role) {
		return middleware.Forbidden("forbidden", "you cannot use this route")
	}
	return mapErr(s.tx(ctx, func(tx *gorm.DB) error {
		before, err := s.store.ProjectByID(ctx, tx, id)
		if errors.Is(err, errNotFound) {
			return middleware.NotFound("not_found", "project was not found")
		}
		if err != nil {
			return err
		}
		if err := s.store.DeleteProject(ctx, tx, id); err != nil {
			return err
		}
		return s.audit.Write(ctx, tx, audit.Entry{
			ActorUserID: actorID, Action: "impact_project.delete", EntityType: "impact_project", EntityID: id, Before: before,
		})
	}))
}

func (s *Service) AddProjectUpdate(ctx context.Context, actorID, role, projectID string, req ProjectUpdateRequest) (ProjectUpdate, error) {
	if !staff(role) {
		return ProjectUpdate{}, middleware.Forbidden("forbidden", "you cannot use this route")
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return ProjectUpdate{}, middleware.Invalid("invalid_request", "title is required")
	}
	var out ProjectUpdate
	err := s.tx(ctx, func(tx *gorm.DB) error {
		if _, err := s.store.ProjectByID(ctx, tx, projectID); errors.Is(err, errNotFound) {
			return middleware.NotFound("not_found", "project was not found")
		} else if err != nil {
			return err
		}
		at := s.now()
		out = ProjectUpdate{
			ID: uuid.NewString(), ProjectID: projectID, Title: title,
			Body: strings.TrimSpace(req.Body), ImageURL: strings.TrimSpace(req.ImageURL),
			PublishedAt: at, CreatedAt: at,
		}
		if err := s.store.InsertProjectUpdate(ctx, tx, out); err != nil {
			return err
		}
		return s.audit.Write(ctx, tx, audit.Entry{
			ActorUserID: actorID, Action: "impact_project.update_post", EntityType: "impact_project", EntityID: projectID, After: out,
		})
	})
	if err != nil {
		return ProjectUpdate{}, mapErr(err)
	}
	return out, nil
}

func (s *Service) CreateDonation(ctx context.Context, userID, role, idemKey string, req CreateDonationRequest) (Donation, error) {
	if role != auth.RoleTourist {
		return Donation{}, middleware.Forbidden("forbidden", "only a tourist can donate")
	}
	idemKey = strings.TrimSpace(idemKey)
	if idemKey == "" {
		return Donation{}, middleware.Invalid("invalid_request", "Idempotency-Key header is required")
	}
	if existing, err := s.store.DonationByIdempotency(ctx, idemKey); err == nil {
		receipt, _ := s.store.ReceiptBySource(ctx, nil, SourceDonation, existing.ID)
		if receipt.ID != "" {
			existing.Receipt = &receipt
		}
		return existing, nil
	} else if !errors.Is(err, errNotFound) {
		return Donation{}, middleware.Internal("internal_error", "internal server error")
	}

	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency == "" {
		currency = "UGX"
	}
	if !money.Valid(currency) {
		return Donation{}, middleware.Invalid("invalid_request", "unsupported currency")
	}
	if req.AmountMinor <= 0 {
		return Donation{}, middleware.Invalid("invalid_request", "enter a donation amount")
	}
	if req.IsRoundup && req.AmountMinor > s.cfg.RoundupMaxMinor {
		return Donation{}, middleware.Unprocessable("roundup_too_large", "round-up amount is above the configured cap")
	}

	project, err := s.store.ProjectByID(ctx, nil, req.ProjectID)
	if errors.Is(err, errNotFound) {
		return Donation{}, middleware.NotFound("not_found", "project was not found")
	}
	if err != nil {
		return Donation{}, middleware.Internal("internal_error", "internal server error")
	}
	if project.Status != ProjectActive {
		return Donation{}, middleware.Unprocessable("project_not_active", "donations are only allowed to active projects")
	}
	if err := s.ledger.EnsureTouristWallet(ctx, userID); err != nil {
		return Donation{}, err
	}

	var out Donation
	err = s.tx(ctx, func(tx *gorm.DB) error {
		available, err := s.ledger.TouristAvailableMinor(ctx, userID, currency)
		if err != nil {
			return err
		}
		if available < req.AmountMinor {
			return middleware.Unprocessable("insufficient_balance", "This wallet does not have enough for that amount.")
		}
		ledgerID, err := s.ledger.DebitDonation(ctx, tx, userID, req.AmountMinor, currency, project.Name)
		if err != nil {
			return err
		}
		at := s.now()
		out = Donation{
			ID: uuid.NewString(), UserID: userID, ProjectID: project.ID,
			AmountMinor: req.AmountMinor, Currency: currency, IsRoundup: req.IsRoundup,
			Status: DonationCompleted, PayoutStatus: PayoutPending,
			IdempotencyKey: idemKey, LedgerGroupID: ledgerID, CreatedAt: at,
		}
		if err := s.store.InsertDonation(ctx, tx, out); err != nil {
			if isUniqueViolation(err) {
				existing, findErr := s.store.DonationByIdempotency(ctx, idemKey)
				if findErr == nil {
					out = existing
					return nil
				}
			}
			return err
		}
		payload, err := json.Marshal(DonationCompletedPayload{
			DonationID: out.ID, UserID: userID, ProjectID: project.ID, ProjectName: project.Name,
			AmountMinor: out.AmountMinor, Currency: currency, IsRoundup: out.IsRoundup,
		})
		if err != nil {
			return err
		}
		if err := s.enqueueAndProcess(ctx, tx, EventDonationCompleted, SourceDonation, out.ID, payload); err != nil {
			return err
		}
		if err := s.audit.Write(ctx, tx, audit.Entry{
			ActorUserID: userID, Action: "donation.create", EntityType: "donation", EntityID: out.ID, After: out,
		}); err != nil {
			return err
		}
		receipt, err := s.store.ReceiptBySource(ctx, tx, SourceDonation, out.ID)
		if err == nil {
			out.Receipt = &receipt
		}
		return nil
	})
	if err != nil {
		return Donation{}, mapErr(err)
	}
	return out, nil
}

func (s *Service) DonationsReport(ctx context.Context, role, projectID string, from, to time.Time) ([]Donation, error) {
	if !staff(role) {
		return nil, middleware.Forbidden("forbidden", "you cannot use this route")
	}
	rows, err := s.store.ListDonationsReport(ctx, projectID, from, to)
	if err != nil {
		return nil, middleware.Internal("internal_error", "internal server error")
	}
	if rows == nil {
		rows = []Donation{}
	}
	return rows, nil
}

func (s *Service) SetDonationPayout(ctx context.Context, actorID, role, id, status string) (Donation, error) {
	if !staff(role) {
		return Donation{}, middleware.Forbidden("forbidden", "you cannot use this route")
	}
	status = strings.ToLower(strings.TrimSpace(status))
	switch status {
	case PayoutPending, PayoutSent, PayoutFailed:
	default:
		return Donation{}, middleware.Invalid("invalid_request", "payout_status must be pending, sent, or failed")
	}
	var out Donation
	err := s.tx(ctx, func(tx *gorm.DB) error {
		before, err := s.store.DonationByID(ctx, tx, id)
		if errors.Is(err, errNotFound) {
			return middleware.NotFound("not_found", "donation was not found")
		}
		if err != nil {
			return err
		}
		if err := s.store.SetDonationPayoutStatus(ctx, tx, id, status); err != nil {
			return err
		}
		after, err := s.store.DonationByID(ctx, tx, id)
		if err != nil {
			return err
		}
		out = after
		return s.audit.Write(ctx, tx, audit.Entry{
			ActorUserID: actorID, Action: "donation.payout_status", EntityType: "donation", EntityID: id,
			Before: before, After: after,
		})
	})
	if err != nil {
		return Donation{}, mapErr(err)
	}
	return out, nil
}

func (s *Service) ListAudit(ctx context.Context, role, entityType, entityID string) ([]audit.PublicEntry, error) {
	if !staff(role) {
		return nil, middleware.Forbidden("forbidden", "you cannot use this route")
	}
	entityType = strings.TrimSpace(entityType)
	entityID = strings.TrimSpace(entityID)
	if entityType == "" || entityID == "" {
		return nil, middleware.Invalid("invalid_request", "entity_type and entity_id are required")
	}
	rows, err := s.audit.ListByEntity(ctx, entityType, entityID, 50)
	if err != nil {
		return nil, middleware.Internal("internal_error", "internal server error")
	}
	if rows == nil {
		rows = []audit.PublicEntry{}
	}
	return rows, nil
}

func (s *Service) CreateShare(ctx context.Context, userID, role string, req CreateShareRequest) (ShareLink, error) {
	if role != auth.RoleTourist {
		return ShareLink{}, middleware.Forbidden("forbidden", "only a tourist can create a share link")
	}
	scope := strings.TrimSpace(req.Scope)
	if scope == "" {
		scope = ShareScopeSummary
	}
	if scope != ShareScopeSummary {
		return ShareLink{}, middleware.Invalid("invalid_request", "unsupported share scope")
	}
	hours := req.ExpiresInHours
	if hours <= 0 {
		hours = s.cfg.ShareDefaultHours
	}
	token, err := randomToken()
	if err != nil {
		return ShareLink{}, middleware.Internal("internal_error", "internal server error")
	}
	at := s.now()
	link := ShareLink{
		ID: uuid.NewString(), UserID: userID, Token: token, Scope: scope,
		ExpiresAt: at.Add(time.Duration(hours) * time.Hour), CreatedAt: at,
		URLPath: "/v1/share/" + token,
	}
	if err := s.store.InsertShare(ctx, nil, link); err != nil {
		return ShareLink{}, middleware.Internal("internal_error", "internal server error")
	}
	return link, nil
}

func (s *Service) RevokeShare(ctx context.Context, userID, role, id string) error {
	if role != auth.RoleTourist {
		return middleware.Forbidden("forbidden", "only a tourist can revoke a share link")
	}
	if err := s.store.RevokeShare(ctx, nil, id, userID, s.now()); errors.Is(err, errNotFound) {
		return middleware.NotFound("not_found", "share link was not found")
	} else if err != nil {
		return middleware.Internal("internal_error", "internal server error")
	}
	return nil
}

func (s *Service) PublicShare(ctx context.Context, token, clientIP string) (PublicShare, error) {
	if !s.allowShare(clientIP) {
		return PublicShare{}, middleware.Unavailable("rate_limited", "too many share lookups, try again shortly")
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return PublicShare{}, middleware.NotFound("not_found", "share link was not found")
	}
	link, err := s.store.ShareByToken(ctx, token)
	if errors.Is(err, errNotFound) {
		return PublicShare{}, middleware.NotFound("not_found", "share link was not found")
	}
	if err != nil {
		return PublicShare{}, middleware.Internal("internal_error", "internal server error")
	}
	at := s.now()
	if link.RevokedAt != nil || !link.ExpiresAt.After(at) {
		return PublicShare{}, middleware.NotFound("not_found", "share link was not found")
	}
	sum, err := s.buildSummary(ctx, link.UserID, time.Time{}, time.Time{})
	if err != nil {
		return PublicShare{}, err
	}
	// Anonymised: no user, payee, or phone fields — totals and project names only.
	return PublicShare{
		Scope: link.Scope, Currency: sum.Currency, TotalMinor: sum.TotalMinor,
		ByCategory: sum.ByCategory, ByRecipientType: sum.ByRecipientType,
		LocalPeoplePaid: sum.LocalPeoplePaid, ShareToIndividualsBps: sum.ShareToIndividualsBps,
		ProjectNames: sum.ProjectNames, GeneratedAt: at,
	}, nil
}

func (s *Service) allowShare(ip string) bool {
	now := s.now()
	windowStart := now.Add(-time.Minute)
	raw, _ := s.share.LoadOrStore(ip, []time.Time{})
	times := raw.([]time.Time)
	kept := times[:0]
	for _, t := range times {
		if t.After(windowStart) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= s.cfg.ShareRatePerMin {
		s.share.Store(ip, kept)
		return false
	}
	kept = append(kept, now)
	s.share.Store(ip, kept)
	return true
}

func referenceFor(source string, at time.Time) string {
	prefix := "RCP"
	switch source {
	case SourceTip:
		prefix = "TIP"
	case SourceDonation:
		prefix = "DON"
	case SourceBooking:
		prefix = "BKG"
	}
	return fmt.Sprintf("%s-%s-%s", prefix, at.Format("20060102"), strings.ToUpper(uuid.NewString()[:8]))
}

func randomToken() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func validProjectStatus(status string) bool {
	switch status {
	case ProjectDraft, ProjectActive, ProjectClosed:
		return true
	default:
		return false
	}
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
