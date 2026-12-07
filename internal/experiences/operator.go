package experiences

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"virungapay-be/internal/audit"
	"virungapay-be/internal/auth"
	"virungapay-be/internal/media"
	"virungapay-be/internal/middleware"
)

// OrgResolver looks up the caller's business organisation.
type OrgResolver interface {
	OrganisationID(ctx context.Context, userID string) (string, error)
	OwnerUserID(ctx context.Context, organisationID string) (string, error)
}

func operatorRole(role string) bool {
	return role == auth.RoleOperatorOwner || role == auth.RoleOperatorStaff
}

func (s *Service) requireOperatorOrg(ctx context.Context, userID, role string) (string, error) {
	if !operatorRole(role) {
		return "", middleware.Forbidden("forbidden", "only a business account can manage listings")
	}
	if s.orgs == nil {
		return "", middleware.Internal("internal_error", "organisation lookup is not configured")
	}
	orgID, err := s.orgs.OrganisationID(ctx, userID)
	if err != nil {
		return "", middleware.Internal("internal_error", "internal server error")
	}
	if strings.TrimSpace(orgID) == "" {
		return "", middleware.Forbidden("forbidden", "join or create a business before managing tours and events")
	}
	return orgID, nil
}

// ListOperatorListings is GET /v1/operator/experiences.
func (s *Service) ListOperatorListings(ctx context.Context, userID, role string) ([]Experience, error) {
	orgID, err := s.requireOperatorOrg(ctx, userID, role)
	if err != nil {
		return nil, err
	}
	items, err := s.store.ListExperiencesByOrganisation(ctx, orgID)
	if err != nil {
		return nil, middleware.Internal("internal_error", "internal server error")
	}
	return items, nil
}

// CreateOperatorListing is POST /v1/operator/experiences.
func (s *Service) CreateOperatorListing(ctx context.Context, userID, role string, req OperatorListingRequest) (Experience, error) {
	orgID, err := s.requireOperatorOrg(ctx, userID, role)
	if err != nil {
		return Experience{}, err
	}
	return s.upsertOperatorListing(ctx, userID, orgID, "", req)
}

// UpdateOperatorListing is PUT /v1/operator/experiences/:id.
func (s *Service) UpdateOperatorListing(ctx context.Context, userID, role, id string, req OperatorListingRequest) (Experience, error) {
	orgID, err := s.requireOperatorOrg(ctx, userID, role)
	if err != nil {
		return Experience{}, err
	}
	return s.upsertOperatorListing(ctx, userID, orgID, id, req)
}

func (s *Service) upsertOperatorListing(ctx context.Context, actorID, orgID, id string, req OperatorListingRequest) (Experience, error) {
	title := strings.TrimSpace(req.Title)
	if !printableName(title) {
		return Experience{}, middleware.Invalid("invalid_request", "title is required")
	}
	if req.PriceMinor <= 0 {
		return Experience{}, middleware.Invalid("invalid_request", "price_minor must be positive")
	}
	kind, err := normalizeKind(req.Kind)
	if err != nil {
		return Experience{}, err
	}
	schedule, month, day, err := normalizeSchedule(kind, req.ScheduleType, req.AnnualMonth, req.AnnualDay)
	if err != nil {
		return Experience{}, err
	}
	currency := strings.ToUpper(strings.TrimSpace(req.PriceCurrency))
	if currency == "" {
		currency = "UGX"
	}
	if !SupportedExperienceCurrency(currency) {
		return Experience{}, middleware.Invalid("invalid_request", "unsupported price currency")
	}
	policy := strings.TrimSpace(req.CancellationPolicy)
	if policy == "" {
		policy = PolicyModerate
	}
	if !validPolicy(policy) {
		return Experience{}, middleware.Invalid("invalid_request", "invalid cancellation policy")
	}
	duration := req.DurationMinutes
	if duration <= 0 {
		duration = 60
	}
	party := req.MaxPartySize
	if party <= 0 {
		party = 1
	}
	capacity := req.Capacity
	if capacity <= 0 {
		capacity = party
	}
	slugBase := strings.TrimSpace(req.Slug)
	if slugBase == "" {
		slugBase = slugify(title)
	} else {
		slugBase = slugify(slugBase)
	}
	slug, err := s.ensureUniqueSlug(ctx, slugBase, id)
	if err != nil {
		return Experience{}, err
	}
	mediaURLs, err := media.NormalizeExperienceMedia(req.Media)
	if err != nil {
		return Experience{}, err
	}
	now := s.now()
	seedTimes, err := seedSlotTimes(schedule, month, day, req.StartsAt, now, 3)
	if err != nil {
		return Experience{}, err
	}

	if id == "" {
		exp := Experience{
			ID: uuid.NewString(), OrganisationID: orgID, Kind: kind, ScheduleType: schedule,
			AnnualMonth: month, AnnualDay: day,
			Title: title, Slug: slug,
			Summary: strings.TrimSpace(req.Summary), Description: strings.TrimSpace(req.Description),
			Region: strings.TrimSpace(req.Region), Category: strings.TrimSpace(req.Category),
			DurationMinutes: duration, PriceMinor: req.PriceMinor, PriceCurrency: currency,
			MaxPartySize: party, Includes: req.Includes, CancellationPolicy: policy,
			Status: StatusDraft, CommissionBps: 0, Media: mediaURLs,
			CreatedAt: now, UpdatedAt: now,
		}
		if exp.Includes == nil {
			exp.Includes = []string{}
		}
		if err := s.store.InsertExperience(ctx, exp); err != nil {
			return Experience{}, middleware.Internal("internal_error", "internal server error")
		}
		if err := s.seedSlots(ctx, actorID, exp.ID, seedTimes, capacity); err != nil {
			return Experience{}, err
		}
		if s.audit != nil {
			_ = s.audit.Write(ctx, nil, audit.Entry{
				ActorUserID: actorID, Action: "experience.create", EntityType: "experience", EntityID: exp.ID, After: exp,
			})
		}
		return exp, nil
	}

	existing, err := s.store.ExperienceByID(ctx, id)
	if errors.Is(err, errNotFound) {
		return Experience{}, middleware.NotFound("not_found", "listing was not found")
	}
	if err != nil {
		return Experience{}, middleware.Internal("internal_error", "internal server error")
	}
	if existing.OrganisationID != orgID {
		return Experience{}, middleware.Forbidden("forbidden", "you do not own that listing")
	}
	switch existing.Status {
	case StatusDraft, StatusPendingReview, StatusPublished:
	default:
		return Experience{}, middleware.Unprocessable("invalid_status", "archived listings cannot be edited")
	}
	existing.Kind = kind
	existing.ScheduleType = schedule
	existing.AnnualMonth = month
	existing.AnnualDay = day
	existing.Title = title
	existing.Slug = slug
	existing.Summary = strings.TrimSpace(req.Summary)
	existing.Description = strings.TrimSpace(req.Description)
	existing.Region = strings.TrimSpace(req.Region)
	existing.Category = strings.TrimSpace(req.Category)
	existing.DurationMinutes = duration
	existing.PriceMinor = req.PriceMinor
	existing.PriceCurrency = currency
	existing.MaxPartySize = party
	if req.Includes != nil {
		existing.Includes = req.Includes
	}
	existing.CancellationPolicy = policy
	if req.Media != nil {
		existing.Media = mediaURLs
	}
	existing.UpdatedAt = now
	if err := s.store.UpdateExperience(ctx, existing); err != nil {
		return Experience{}, middleware.Internal("internal_error", "internal server error")
	}
	if len(seedTimes) > 0 && (schedule == ScheduleOneTime || schedule == ScheduleAnnual) {
		if err := s.seedSlots(ctx, actorID, existing.ID, seedTimes, capacity); err != nil {
			return Experience{}, err
		}
	}
	if s.audit != nil {
		_ = s.audit.Write(ctx, nil, audit.Entry{
			ActorUserID: actorID, Action: "experience.update", EntityType: "experience", EntityID: existing.ID, After: existing,
		})
	}
	return existing, nil
}

func (s *Service) seedSlots(ctx context.Context, actorID, experienceID string, times []time.Time, capacity int) error {
	for _, starts := range times {
		_, err := s.createSlotUnchecked(ctx, actorID, experienceID, SlotRequest{StartsAt: starts, Capacity: capacity})
		if err != nil {
			var app *middleware.AppError
			if errors.As(err, &app) && app.Kind == middleware.KindConflict {
				continue
			}
			return err
		}
	}
	return nil
}

// GetOperatorListing is GET /v1/operator/experiences/:id.
func (s *Service) GetOperatorListing(ctx context.Context, userID, role, id string) (Experience, error) {
	orgID, err := s.requireOperatorOrg(ctx, userID, role)
	if err != nil {
		return Experience{}, err
	}
	exp, err := s.store.ExperienceByID(ctx, id)
	if errors.Is(err, errNotFound) {
		return Experience{}, middleware.NotFound("not_found", "listing was not found")
	}
	if err != nil {
		return Experience{}, middleware.Internal("internal_error", "internal server error")
	}
	if exp.OrganisationID != orgID {
		return Experience{}, middleware.Forbidden("forbidden", "you do not own that listing")
	}
	return exp, nil
}

// SubmitOperatorListing is POST /v1/operator/experiences/:id/submit.
func (s *Service) SubmitOperatorListing(ctx context.Context, userID, role, id string) (Experience, error) {
	orgID, err := s.requireOperatorOrg(ctx, userID, role)
	if err != nil {
		return Experience{}, err
	}
	exp, err := s.store.ExperienceByID(ctx, id)
	if errors.Is(err, errNotFound) {
		return Experience{}, middleware.NotFound("not_found", "listing was not found")
	}
	if err != nil {
		return Experience{}, middleware.Internal("internal_error", "internal server error")
	}
	if exp.OrganisationID != orgID {
		return Experience{}, middleware.Forbidden("forbidden", "you do not own that listing")
	}
	if exp.Status != StatusDraft {
		return Experience{}, middleware.Unprocessable("invalid_status", "only draft listings can be submitted")
	}
	if err := media.RequireExperienceMediaCount(exp.Media); err != nil {
		return Experience{}, err
	}
	exp.Status = StatusPendingReview
	exp.UpdatedAt = s.now()
	if err := s.store.UpdateExperience(ctx, exp); err != nil {
		return Experience{}, middleware.Internal("internal_error", "internal server error")
	}
	if s.audit != nil {
		_ = s.audit.Write(ctx, nil, audit.Entry{
			ActorUserID: userID, Action: "experience.submit", EntityType: "experience", EntityID: exp.ID, After: exp,
		})
	}
	return exp, nil
}

// ListOperatorSlots is GET /v1/operator/experiences/:id/slots.
func (s *Service) ListOperatorSlots(ctx context.Context, userID, role, experienceID string) ([]Slot, error) {
	if err := s.requireOperatorOwns(ctx, userID, role, experienceID); err != nil {
		return nil, err
	}
	slots, err := s.store.ListSlots(ctx, experienceID)
	if err != nil {
		return nil, middleware.Internal("internal_error", "internal server error")
	}
	return slots, nil
}

// CreateOperatorSlot is POST /v1/operator/experiences/:id/slots.
func (s *Service) CreateOperatorSlot(ctx context.Context, userID, role, experienceID string, req SlotRequest) (Slot, error) {
	if err := s.requireOperatorOwns(ctx, userID, role, experienceID); err != nil {
		return Slot{}, err
	}
	return s.createSlotUnchecked(ctx, userID, experienceID, req)
}

// BulkCreateOperatorSlots is POST /v1/operator/experiences/:id/slots/bulk.
func (s *Service) BulkCreateOperatorSlots(ctx context.Context, userID, role, experienceID string, req BulkSlotsRequest) ([]Slot, error) {
	if err := s.requireOperatorOwns(ctx, userID, role, experienceID); err != nil {
		return nil, err
	}
	return s.bulkCreateSlotsUnchecked(ctx, userID, experienceID, req)
}

func (s *Service) requireOperatorOwns(ctx context.Context, userID, role, experienceID string) error {
	orgID, err := s.requireOperatorOrg(ctx, userID, role)
	if err != nil {
		return err
	}
	exp, err := s.store.ExperienceByID(ctx, experienceID)
	if errors.Is(err, errNotFound) {
		return middleware.NotFound("not_found", "listing was not found")
	}
	if err != nil {
		return middleware.Internal("internal_error", "internal server error")
	}
	if exp.OrganisationID != orgID {
		return middleware.Forbidden("forbidden", "you do not own that listing")
	}
	return nil
}
