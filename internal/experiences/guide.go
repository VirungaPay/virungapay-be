package experiences

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"virungapay-be/internal/audit"
	"virungapay-be/internal/auth"
	"virungapay-be/internal/media"
	"virungapay-be/internal/middleware"
)

// ListGuideExperiences is GET /v1/guide/experiences.
func (s *Service) ListGuideExperiences(ctx context.Context, userID, role string) ([]Experience, error) {
	if role != auth.RoleGuide {
		return nil, middleware.Forbidden("forbidden", "only a guide can list their tours")
	}
	items, err := s.store.ListExperiencesByGuide(ctx, userID)
	if err != nil {
		return nil, middleware.Internal("internal_error", "internal server error")
	}
	return items, nil
}

// CreateGuideExperience is POST /v1/guide/experiences.
func (s *Service) CreateGuideExperience(ctx context.Context, userID, role string, req GuideExperienceRequest) (Experience, error) {
	if role != auth.RoleGuide {
		return Experience{}, middleware.Forbidden("forbidden", "only a guide can create tours")
	}
	return s.upsertGuideExperience(ctx, userID, "", req)
}

// UpdateGuideExperience is PUT /v1/guide/experiences/:id.
func (s *Service) UpdateGuideExperience(ctx context.Context, userID, role, id string, req GuideExperienceRequest) (Experience, error) {
	if role != auth.RoleGuide {
		return Experience{}, middleware.Forbidden("forbidden", "only a guide can update tours")
	}
	return s.upsertGuideExperience(ctx, userID, id, req)
}

func (s *Service) upsertGuideExperience(ctx context.Context, guideUserID, id string, req GuideExperienceRequest) (Experience, error) {
	title := strings.TrimSpace(req.Title)
	if !printableName(title) {
		return Experience{}, middleware.Invalid("invalid_request", "title is required")
	}
	if req.PriceMinor <= 0 {
		return Experience{}, middleware.Invalid("invalid_request", "price_minor must be positive")
	}
	currency := strings.ToUpper(strings.TrimSpace(req.PriceCurrency))
	if currency == "" {
		currency = GuideLocalCurrency(guideUserID)
	}
	if !SupportedExperienceCurrency(currency) {
		return Experience{}, middleware.Invalid("invalid_request", "unsupported price currency")
	}
	if !GuideCurrencyEnabled(currency) {
		return Experience{}, middleware.Unprocessable("currency_not_enabled", "that local currency is not enabled for guides yet")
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
	kind, err := normalizeKind(req.Kind)
	if err != nil {
		return Experience{}, err
	}
	schedule, month, day, err := normalizeSchedule(kind, req.ScheduleType, req.AnnualMonth, req.AnnualDay)
	if err != nil {
		return Experience{}, err
	}
	capacity := req.Capacity
	if capacity <= 0 {
		capacity = party
	}
	now := s.now()
	seedTimes, err := seedSlotTimes(schedule, month, day, req.StartsAt, now, 3)
	if err != nil {
		return Experience{}, err
	}
	if id == "" {
		exp := Experience{
			ID: uuid.NewString(), GuideUserID: guideUserID, Kind: kind, ScheduleType: schedule,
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
		if err := s.seedSlots(ctx, guideUserID, exp.ID, seedTimes, capacity); err != nil {
			return Experience{}, err
		}
		if s.audit != nil {
			_ = s.audit.Write(ctx, nil, audit.Entry{
				ActorUserID: guideUserID, Action: "experience.create", EntityType: "experience", EntityID: exp.ID, After: exp,
			})
		}
		return exp, nil
	}
	existing, err := s.store.ExperienceByID(ctx, id)
	if errors.Is(err, errNotFound) {
		return Experience{}, middleware.NotFound("not_found", "tour was not found")
	}
	if err != nil {
		return Experience{}, middleware.Internal("internal_error", "internal server error")
	}
	if existing.GuideUserID != guideUserID {
		return Experience{}, middleware.Forbidden("forbidden", "you do not own that tour")
	}
	switch existing.Status {
	case StatusDraft, StatusPendingReview, StatusPublished:
		// editable (including media on live listings)
	default:
		return Experience{}, middleware.Unprocessable("invalid_status", "archived tours cannot be edited")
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
	if len(seedTimes) > 0 {
		if err := s.seedSlots(ctx, guideUserID, existing.ID, seedTimes, capacity); err != nil {
			return Experience{}, err
		}
	}
	if s.audit != nil {
		_ = s.audit.Write(ctx, nil, audit.Entry{
			ActorUserID: guideUserID, Action: "experience.update", EntityType: "experience", EntityID: existing.ID, After: existing,
		})
	}
	return existing, nil
}

// SubmitGuideExperience is POST /v1/guide/experiences/:id/submit.
func (s *Service) SubmitGuideExperience(ctx context.Context, userID, role, id string) (Experience, error) {
	if role != auth.RoleGuide {
		return Experience{}, middleware.Forbidden("forbidden", "only a guide can submit tours")
	}
	exp, err := s.store.ExperienceByID(ctx, id)
	if errors.Is(err, errNotFound) {
		return Experience{}, middleware.NotFound("not_found", "tour was not found")
	}
	if err != nil {
		return Experience{}, middleware.Internal("internal_error", "internal server error")
	}
	if exp.GuideUserID != userID {
		return Experience{}, middleware.Forbidden("forbidden", "you do not own that tour")
	}
	if exp.Status != StatusDraft && exp.Status != StatusPendingReview {
		return Experience{}, middleware.Unprocessable("invalid_status", "only draft tours can be submitted")
	}
	if exp.Status == StatusPendingReview {
		return exp, nil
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

// GetGuideExperience is GET /v1/guide/experiences/:id.
func (s *Service) GetGuideExperience(ctx context.Context, userID, role, id string) (Experience, error) {
	if role != auth.RoleGuide {
		return Experience{}, middleware.Forbidden("forbidden", "only a guide can view their tours")
	}
	exp, err := s.store.ExperienceByID(ctx, id)
	if errors.Is(err, errNotFound) {
		return Experience{}, middleware.NotFound("not_found", "tour was not found")
	}
	if err != nil {
		return Experience{}, middleware.Internal("internal_error", "internal server error")
	}
	if exp.GuideUserID != userID {
		return Experience{}, middleware.Forbidden("forbidden", "you do not own that tour")
	}
	slots, _ := s.store.ListSlots(ctx, exp.ID)
	exp.NextSlots = slots
	return exp, nil
}

// CreateGuideSlot is POST /v1/guide/experiences/:id/slots.
func (s *Service) CreateGuideSlot(ctx context.Context, userID, role, experienceID string, req SlotRequest) (Slot, error) {
	if role != auth.RoleGuide {
		return Slot{}, middleware.Forbidden("forbidden", "only a guide can manage slots")
	}
	if err := s.requireGuideOwns(ctx, userID, experienceID); err != nil {
		return Slot{}, err
	}
	return s.createSlotUnchecked(ctx, userID, experienceID, req)
}

// BulkCreateGuideSlots is POST /v1/guide/experiences/:id/slots/bulk.
func (s *Service) BulkCreateGuideSlots(ctx context.Context, userID, role, experienceID string, req BulkSlotsRequest) ([]Slot, error) {
	if role != auth.RoleGuide {
		return nil, middleware.Forbidden("forbidden", "only a guide can manage slots")
	}
	if err := s.requireGuideOwns(ctx, userID, experienceID); err != nil {
		return nil, err
	}
	return s.bulkCreateSlotsUnchecked(ctx, userID, experienceID, req)
}

// ListGuideSlots is GET /v1/guide/experiences/:id/slots.
func (s *Service) ListGuideSlots(ctx context.Context, userID, role, experienceID string) ([]Slot, error) {
	if role != auth.RoleGuide {
		return nil, middleware.Forbidden("forbidden", "only a guide can list slots")
	}
	if err := s.requireGuideOwns(ctx, userID, experienceID); err != nil {
		return nil, err
	}
	slots, err := s.store.ListSlots(ctx, experienceID)
	if err != nil {
		return nil, middleware.Internal("internal_error", "internal server error")
	}
	return slots, nil
}

// DeleteGuideSlot is DELETE /v1/guide/slots/:id.
func (s *Service) DeleteGuideSlot(ctx context.Context, userID, role, slotID string) error {
	if role != auth.RoleGuide {
		return middleware.Forbidden("forbidden", "only a guide can delete slots")
	}
	slot, err := s.store.SlotByID(ctx, slotID)
	if errors.Is(err, errNotFound) {
		return middleware.NotFound("not_found", "slot was not found")
	}
	if err != nil {
		return middleware.Internal("internal_error", "internal server error")
	}
	if err := s.requireGuideOwns(ctx, userID, slot.ExperienceID); err != nil {
		return err
	}
	if slot.BookedCount > 0 {
		return middleware.Unprocessable("slot_has_bookings", "cannot delete a slot with bookings")
	}
	if err := s.store.DeleteSlot(ctx, slotID); err != nil {
		return middleware.Internal("internal_error", "internal server error")
	}
	if s.audit != nil {
		_ = s.audit.Write(ctx, nil, audit.Entry{
			ActorUserID: userID, Action: "slot.delete", EntityType: "experience_slot", EntityID: slotID,
		})
	}
	return nil
}

// ListGuideBookings is GET /v1/guide/bookings.
func (s *Service) ListGuideBookings(ctx context.Context, userID, role string) ([]Booking, error) {
	if role != auth.RoleGuide {
		return nil, middleware.Forbidden("forbidden", "only a guide can list their bookings")
	}
	items, err := s.store.ListBookingsByGuide(ctx, userID)
	if err != nil {
		return nil, middleware.Internal("internal_error", "internal server error")
	}
	return items, nil
}

func (s *Service) requireGuideOwns(ctx context.Context, guideUserID, experienceID string) error {
	exp, err := s.store.ExperienceByID(ctx, experienceID)
	if errors.Is(err, errNotFound) {
		return middleware.NotFound("not_found", "tour was not found")
	}
	if err != nil {
		return middleware.Internal("internal_error", "internal server error")
	}
	if exp.GuideUserID != guideUserID {
		return middleware.Forbidden("forbidden", "you do not own that tour")
	}
	return nil
}
