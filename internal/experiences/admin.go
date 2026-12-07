package experiences

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"virungapay-be/internal/audit"
	"virungapay-be/internal/media"
	"virungapay-be/internal/middleware"
	"virungapay-be/internal/money"
)

// --- Suppliers ---

func (s *Service) AdminListSuppliers(ctx context.Context, role, status string) ([]Supplier, error) {
	if !staff(role) {
		return nil, middleware.Forbidden("forbidden", "staff only")
	}
	items, err := s.store.ListSuppliers(ctx, status)
	if err != nil {
		return nil, middleware.Internal("internal_error", "internal server error")
	}
	return items, nil
}

func (s *Service) CreateSupplier(ctx context.Context, actorID, role string, req SupplierRequest) (Supplier, error) {
	if !staff(role) {
		return Supplier{}, middleware.Forbidden("forbidden", "staff only")
	}
	name := strings.TrimSpace(req.Name)
	if !printableName(name) {
		return Supplier{}, middleware.Invalid("invalid_request", "name is required")
	}
	currency := strings.ToUpper(strings.TrimSpace(req.PayoutCurrency))
	if currency == "" {
		currency = "USD"
	}
	if !money.Valid(currency) {
		return Supplier{}, middleware.Invalid("invalid_request", "unsupported payout currency")
	}
	status := strings.TrimSpace(req.Status)
	if status == "" {
		status = SupplierPending
	}
	if !validSupplierStatus(status) {
		return Supplier{}, middleware.Invalid("invalid_request", "invalid supplier status")
	}
	now := s.now()
	sup := Supplier{
		ID: uuid.NewString(), Name: name, LicenceNumber: strings.TrimSpace(req.LicenceNumber),
		ContactName: strings.TrimSpace(req.ContactName), ContactEmail: strings.TrimSpace(req.ContactEmail),
		PayoutCurrency: currency, Status: status, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.store.InsertSupplier(ctx, sup); err != nil {
		return Supplier{}, middleware.Internal("internal_error", "internal server error")
	}
	if s.audit != nil {
		_ = s.audit.Write(ctx, nil, audit.Entry{
			ActorUserID: actorID, Action: "supplier.create", EntityType: "experience_supplier", EntityID: sup.ID, After: sup,
		})
	}
	return sup, nil
}

func (s *Service) UpdateSupplier(ctx context.Context, actorID, role, id string, req SupplierRequest) (Supplier, error) {
	if !staff(role) {
		return Supplier{}, middleware.Forbidden("forbidden", "staff only")
	}
	existing, err := s.store.SupplierByID(ctx, id)
	if errors.Is(err, errNotFound) {
		return Supplier{}, middleware.NotFound("not_found", "supplier was not found")
	}
	if err != nil {
		return Supplier{}, middleware.Internal("internal_error", "internal server error")
	}
	name := strings.TrimSpace(req.Name)
	if !printableName(name) {
		return Supplier{}, middleware.Invalid("invalid_request", "name is required")
	}
	currency := strings.ToUpper(strings.TrimSpace(req.PayoutCurrency))
	if currency == "" {
		currency = existing.PayoutCurrency
	}
	if !money.Valid(currency) {
		return Supplier{}, middleware.Invalid("invalid_request", "unsupported payout currency")
	}
	status := strings.TrimSpace(req.Status)
	if status == "" {
		status = existing.Status
	}
	if !validSupplierStatus(status) {
		return Supplier{}, middleware.Invalid("invalid_request", "invalid supplier status")
	}
	existing.Name = name
	existing.LicenceNumber = strings.TrimSpace(req.LicenceNumber)
	existing.ContactName = strings.TrimSpace(req.ContactName)
	existing.ContactEmail = strings.TrimSpace(req.ContactEmail)
	existing.PayoutCurrency = currency
	existing.Status = status
	existing.UpdatedAt = s.now()
	if err := s.store.UpdateSupplier(ctx, existing); err != nil {
		return Supplier{}, middleware.Internal("internal_error", "internal server error")
	}
	if s.audit != nil {
		_ = s.audit.Write(ctx, nil, audit.Entry{
			ActorUserID: actorID, Action: "supplier.update", EntityType: "experience_supplier", EntityID: existing.ID, After: existing,
		})
	}
	return existing, nil
}

func (s *Service) GetSupplier(ctx context.Context, role, id string) (Supplier, error) {
	if !staff(role) {
		return Supplier{}, middleware.Forbidden("forbidden", "staff only")
	}
	sup, err := s.store.SupplierByID(ctx, id)
	if errors.Is(err, errNotFound) {
		return Supplier{}, middleware.NotFound("not_found", "supplier was not found")
	}
	if err != nil {
		return Supplier{}, middleware.Internal("internal_error", "internal server error")
	}
	return sup, nil
}

// --- Experiences ---

func (s *Service) AdminListExperiences(ctx context.Context, role string, f ListFilter) (ExperienceList, error) {
	if !staff(role) {
		return ExperienceList{}, middleware.Forbidden("forbidden", "staff only")
	}
	f.PublishedOnly = false
	items, total, err := s.store.ListExperiences(ctx, f)
	if err != nil {
		return ExperienceList{}, middleware.Internal("internal_error", "internal server error")
	}
	for i := range items {
		s.attachGuideName(ctx, &items[i])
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

func (s *Service) attachGuideName(ctx context.Context, exp *Experience) {
	if exp == nil || exp.GuideUserID == "" {
		return
	}
	if name, err := s.store.UserName(ctx, exp.GuideUserID); err == nil {
		exp.GuideName = name
	}
}

func (s *Service) CreateExperience(ctx context.Context, actorID, role string, req ExperienceRequest) (Experience, error) {
	if !staff(role) {
		return Experience{}, middleware.Forbidden("forbidden", "staff only")
	}
	return s.upsertExperience(ctx, actorID, role, "", req)
}

func (s *Service) UpdateExperience(ctx context.Context, actorID, role, id string, req ExperienceRequest) (Experience, error) {
	if !staff(role) {
		return Experience{}, middleware.Forbidden("forbidden", "staff only")
	}
	return s.upsertExperience(ctx, actorID, role, id, req)
}

func (s *Service) upsertExperience(ctx context.Context, actorID, role, id string, req ExperienceRequest) (Experience, error) {
	var existing Experience
	var err error
	if id != "" {
		existing, err = s.store.ExperienceByID(ctx, id)
		if errors.Is(err, errNotFound) {
			return Experience{}, middleware.NotFound("not_found", "tour was not found")
		}
		if err != nil {
			return Experience{}, middleware.Internal("internal_error", "internal server error")
		}
	}
	supplierID := strings.TrimSpace(req.SupplierID)
	if supplierID == "" && id != "" {
		supplierID = existing.SupplierID
	}
	if existing.GuideUserID == "" {
		if supplierID == "" {
			return Experience{}, middleware.Invalid("invalid_request", "supplier_id is required")
		}
		if _, err := s.store.SupplierByID(ctx, supplierID); errors.Is(err, errNotFound) {
			return Experience{}, middleware.NotFound("not_found", "supplier was not found")
		} else if err != nil {
			return Experience{}, middleware.Internal("internal_error", "internal server error")
		}
	} else if supplierID == "" {
		supplierID = existing.SupplierID
	}
	title := strings.TrimSpace(req.Title)
	if !printableName(title) {
		return Experience{}, middleware.Invalid("invalid_request", "title is required")
	}
	if req.PriceMinor <= 0 {
		return Experience{}, middleware.Invalid("invalid_request", "price_minor must be positive")
	}
	currency := strings.ToUpper(strings.TrimSpace(req.PriceCurrency))
	if currency == "" {
		currency = "USD"
	}
	if !money.Valid(currency) {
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
	commission := 0
	if req.CommissionBps != nil {
		commission = *req.CommissionBps
	}
	if commission < 0 || commission > 10000 {
		return Experience{}, middleware.Invalid("invalid_request", "commission_bps out of range")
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
			ID: uuid.NewString(), SupplierID: supplierID, Kind: kind, ScheduleType: schedule,
			AnnualMonth: month, AnnualDay: day,
			Title: title, Slug: slug,
			Summary: strings.TrimSpace(req.Summary), Description: strings.TrimSpace(req.Description),
			Region: strings.TrimSpace(req.Region), Category: strings.TrimSpace(req.Category),
			DurationMinutes: duration, PriceMinor: req.PriceMinor, PriceCurrency: currency,
			MaxPartySize: party, Includes: req.Includes, CancellationPolicy: policy,
			Status: StatusDraft, CommissionBps: commission, Media: mediaURLs,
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
	if req.CommissionBps == nil {
		commission = existing.CommissionBps
	}
	if existing.GuideUserID == "" && existing.OrganisationID == "" {
		existing.SupplierID = supplierID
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
	existing.CommissionBps = commission
	if req.Media != nil {
		existing.Media = mediaURLs
	}
	existing.UpdatedAt = now
	if err := s.store.UpdateExperience(ctx, existing); err != nil {
		return Experience{}, middleware.Internal("internal_error", "internal server error")
	}
	if len(seedTimes) > 0 {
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

func (s *Service) GetExperienceAdmin(ctx context.Context, role, id string) (Experience, error) {
	if !staff(role) {
		return Experience{}, middleware.Forbidden("forbidden", "staff only")
	}
	exp, err := s.store.ExperienceByID(ctx, id)
	if errors.Is(err, errNotFound) {
		return Experience{}, middleware.NotFound("not_found", "tour was not found")
	}
	if err != nil {
		return Experience{}, middleware.Internal("internal_error", "internal server error")
	}
	slots, _ := s.store.ListSlots(ctx, exp.ID)
	exp.NextSlots = slots
	s.attachGuideName(ctx, &exp)
	if exp.SupplierID != "" {
		if sup, err := s.store.SupplierByID(ctx, exp.SupplierID); err == nil {
			exp.Supplier = &sup
		}
	}
	return exp, nil
}

func (s *Service) SubmitExperience(ctx context.Context, actorID, role, id string) (Experience, error) {
	return s.transitionExperience(ctx, actorID, role, id, StatusPendingReview, "experience.submit", func(e Experience, _ *Supplier) error {
		if e.Status != StatusDraft && e.Status != StatusPendingReview {
			return middleware.Unprocessable("invalid_status", "only draft tours can be submitted")
		}
		if e.Status == StatusPendingReview {
			return nil
		}
		return media.RequireExperienceMediaCount(e.Media)
	})
}

func (s *Service) PublishExperience(ctx context.Context, actorID, role, id string) (Experience, error) {
	return s.transitionExperience(ctx, actorID, role, id, StatusPublished, "experience.publish", func(e Experience, sup *Supplier) error {
		if e.Status != StatusPendingReview && e.Status != StatusDraft && e.Status != StatusPublished {
			return middleware.Unprocessable("invalid_status", "tour cannot be published from this status")
		}
		if e.Status != StatusPublished {
			if err := media.RequireExperienceMediaCount(e.Media); err != nil {
				return err
			}
		}
		if e.CommissionBps <= 0 {
			return middleware.Unprocessable("commission_required", "commission_bps must be set before publish")
		}
		if e.GuideUserID != "" {
			return nil
		}
		if sup == nil {
			return middleware.Unprocessable("supplier_required", "supplier is required to publish")
		}
		if sup.Status != SupplierActive {
			return middleware.Unprocessable("supplier_not_active", "supplier must be active to publish")
		}
		if strings.TrimSpace(sup.LicenceNumber) == "" {
			return middleware.Unprocessable("licence_required", "supplier licence_number is required to publish")
		}
		return nil
	})
}

func (s *Service) ArchiveExperience(ctx context.Context, actorID, role, id string) (Experience, error) {
	return s.transitionExperience(ctx, actorID, role, id, StatusArchived, "experience.archive", func(e Experience, _ *Supplier) error {
		if e.Status == StatusArchived {
			return nil
		}
		return nil
	})
}

// RejectExperience returns a pending_review listing to draft with a staff note (audit).
func (s *Service) RejectExperience(ctx context.Context, actorID, role, id, note string) (Experience, error) {
	if !staff(role) {
		return Experience{}, middleware.Forbidden("forbidden", "staff only")
	}
	note = strings.TrimSpace(note)
	if note == "" {
		return Experience{}, middleware.Invalid("invalid_request", "a review note is required")
	}
	exp, err := s.store.ExperienceByID(ctx, id)
	if errors.Is(err, errNotFound) {
		return Experience{}, middleware.NotFound("not_found", "tour was not found")
	}
	if err != nil {
		return Experience{}, middleware.Internal("internal_error", "internal server error")
	}
	if exp.Status != StatusPendingReview {
		return Experience{}, middleware.Unprocessable("invalid_status", "only pending_review tours can be sent back")
	}
	exp.Status = StatusDraft
	exp.UpdatedAt = s.now()
	if err := s.store.UpdateExperience(ctx, exp); err != nil {
		return Experience{}, middleware.Internal("internal_error", "internal server error")
	}
	if s.audit != nil {
		_ = s.audit.Write(ctx, nil, audit.Entry{
			ActorUserID: actorID, Action: "experience.reject", EntityType: "experience", EntityID: exp.ID,
			After: map[string]any{"status": StatusDraft, "note": note},
		})
	}
	return exp, nil
}

// AdminListBookings is GET /admin/v1/bookings.
func (s *Service) AdminListBookings(ctx context.Context, role, status, experienceID string) ([]Booking, error) {
	if !staff(role) {
		return nil, middleware.Forbidden("forbidden", "staff only")
	}
	items, err := s.store.ListBookingsAdmin(ctx, status, experienceID)
	if err != nil {
		return nil, middleware.Internal("internal_error", "internal server error")
	}
	return items, nil
}

func (s *Service) transitionExperience(ctx context.Context, actorID, role, id, next, action string, check func(Experience, *Supplier) error) (Experience, error) {
	if !staff(role) {
		return Experience{}, middleware.Forbidden("forbidden", "staff only")
	}
	exp, err := s.store.ExperienceByID(ctx, id)
	if errors.Is(err, errNotFound) {
		return Experience{}, middleware.NotFound("not_found", "tour was not found")
	}
	if err != nil {
		return Experience{}, middleware.Internal("internal_error", "internal server error")
	}
	var supPtr *Supplier
	if exp.SupplierID != "" {
		sup, err := s.store.SupplierByID(ctx, exp.SupplierID)
		if errors.Is(err, errNotFound) {
			return Experience{}, middleware.NotFound("not_found", "supplier was not found")
		}
		if err != nil {
			return Experience{}, middleware.Internal("internal_error", "internal server error")
		}
		supPtr = &sup
	}
	if check != nil {
		if err := check(exp, supPtr); err != nil {
			return Experience{}, err
		}
	}
	if exp.Status == next {
		return exp, nil
	}
	exp.Status = next
	exp.UpdatedAt = s.now()
	if err := s.store.UpdateExperience(ctx, exp); err != nil {
		return Experience{}, middleware.Internal("internal_error", "internal server error")
	}
	if s.audit != nil {
		_ = s.audit.Write(ctx, nil, audit.Entry{
			ActorUserID: actorID, Action: action, EntityType: "experience", EntityID: exp.ID, After: exp,
		})
	}
	return exp, nil
}

// --- Slots ---

func (s *Service) CreateSlot(ctx context.Context, actorID, role, experienceID string, req SlotRequest) (Slot, error) {
	if !staff(role) {
		return Slot{}, middleware.Forbidden("forbidden", "staff only")
	}
	if _, err := s.store.ExperienceByID(ctx, experienceID); errors.Is(err, errNotFound) {
		return Slot{}, middleware.NotFound("not_found", "tour was not found")
	} else if err != nil {
		return Slot{}, middleware.Internal("internal_error", "internal server error")
	}
	return s.createSlotUnchecked(ctx, actorID, experienceID, req)
}

func (s *Service) createSlotUnchecked(ctx context.Context, actorID, experienceID string, req SlotRequest) (Slot, error) {
	if req.Capacity <= 0 {
		return Slot{}, middleware.Invalid("invalid_request", "capacity must be positive")
	}
	if req.StartsAt.IsZero() {
		return Slot{}, middleware.Invalid("invalid_request", "starts_at is required")
	}
	slot := Slot{
		ID: uuid.NewString(), ExperienceID: experienceID, StartsAt: req.StartsAt.UTC(),
		Capacity: req.Capacity, BookedCount: 0, CreatedAt: s.now(),
	}
	slot.Remaining = slot.Capacity
	if err := s.store.InsertSlot(ctx, nil, slot); err != nil {
		if isUniqueViolation(err) {
			return Slot{}, middleware.Conflict("slot_exists", "a slot already exists at that start time")
		}
		return Slot{}, middleware.Internal("internal_error", "internal server error")
	}
	if s.audit != nil {
		_ = s.audit.Write(ctx, nil, audit.Entry{
			ActorUserID: actorID, Action: "slot.create", EntityType: "experience_slot", EntityID: slot.ID, After: slot,
		})
	}
	return slot, nil
}

func (s *Service) BulkCreateSlots(ctx context.Context, actorID, role, experienceID string, req BulkSlotsRequest) ([]Slot, error) {
	if !staff(role) {
		return nil, middleware.Forbidden("forbidden", "staff only")
	}
	if _, err := s.store.ExperienceByID(ctx, experienceID); errors.Is(err, errNotFound) {
		return nil, middleware.NotFound("not_found", "tour was not found")
	} else if err != nil {
		return nil, middleware.Internal("internal_error", "internal server error")
	}
	return s.bulkCreateSlotsUnchecked(ctx, actorID, experienceID, req)
}

func (s *Service) bulkCreateSlotsUnchecked(ctx context.Context, actorID, experienceID string, req BulkSlotsRequest) ([]Slot, error) {
	if req.Capacity <= 0 {
		return nil, middleware.Invalid("invalid_request", "capacity must be positive")
	}
	start := req.StartsAt.UTC()
	end := req.EndsAt.UTC()
	if !end.After(start) {
		return nil, middleware.Invalid("invalid_request", "ends_at must be after starts_at")
	}
	var times []time.Time
	weekdayOK := map[time.Weekday]bool{}
	if len(req.Weekdays) > 0 {
		for _, w := range req.Weekdays {
			if w < 0 || w > 6 {
				return nil, middleware.Invalid("invalid_request", "weekdays must be 0–6")
			}
			weekdayOK[time.Weekday(w)] = true
		}
	}
	if len(req.DailyTimes) > 0 {
		for d := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC); !d.After(end); d = d.Add(24 * time.Hour) {
			if len(weekdayOK) > 0 && !weekdayOK[d.Weekday()] {
				continue
			}
			for _, hhmm := range req.DailyTimes {
				parts := strings.Split(strings.TrimSpace(hhmm), ":")
				if len(parts) != 2 {
					return nil, middleware.Invalid("invalid_request", "daily_times must be HH:MM")
				}
				var hour, min int
				if _, err := parseTwoInts(parts[0], parts[1], &hour, &min); err != nil {
					return nil, middleware.Invalid("invalid_request", "daily_times must be HH:MM")
				}
				t := time.Date(d.Year(), d.Month(), d.Day(), hour, min, 0, 0, time.UTC)
				if !t.Before(start) && !t.After(end) {
					times = append(times, t)
				}
			}
		}
	} else {
		interval := req.IntervalHrs
		if interval <= 0 {
			interval = 24
		}
		for t := start; !t.After(end); t = t.Add(time.Duration(interval) * time.Hour) {
			times = append(times, t)
		}
	}
	created := make([]Slot, 0, len(times))
	for _, t := range times {
		slot := Slot{
			ID: uuid.NewString(), ExperienceID: experienceID, StartsAt: t,
			Capacity: req.Capacity, BookedCount: 0, Remaining: req.Capacity, CreatedAt: s.now(),
		}
		if err := s.store.InsertSlot(ctx, nil, slot); err != nil {
			if isUniqueViolation(err) {
				continue
			}
			return nil, middleware.Internal("internal_error", "internal server error")
		}
		created = append(created, slot)
	}
	if s.audit != nil {
		_ = s.audit.Write(ctx, nil, audit.Entry{
			ActorUserID: actorID, Action: "slot.bulk_create", EntityType: "experience", EntityID: experienceID,
			After: map[string]any{"count": len(created)},
		})
	}
	return created, nil
}

func parseTwoInts(a, b string, hour, min *int) (int, error) {
	var ha, hb int
	for _, ch := range a {
		if ch < '0' || ch > '9' {
			return 0, errors.New("bad")
		}
		ha = ha*10 + int(ch-'0')
	}
	for _, ch := range b {
		if ch < '0' || ch > '9' {
			return 0, errors.New("bad")
		}
		hb = hb*10 + int(ch-'0')
	}
	if ha > 23 || hb > 59 {
		return 0, errors.New("bad")
	}
	*hour, *min = ha, hb
	return 0, nil
}

func (s *Service) DeleteSlot(ctx context.Context, actorID, role, id string) error {
	if !staff(role) {
		return middleware.Forbidden("forbidden", "staff only")
	}
	if err := s.store.DeleteSlot(ctx, id); err != nil {
		if errors.Is(err, errNotFound) {
			return middleware.Unprocessable("slot_not_deletable", "slot not found or already has bookings")
		}
		return middleware.Internal("internal_error", "internal server error")
	}
	if s.audit != nil {
		_ = s.audit.Write(ctx, nil, audit.Entry{
			ActorUserID: actorID, Action: "slot.delete", EntityType: "experience_slot", EntityID: id,
		})
	}
	return nil
}

func (s *Service) ListPayables(ctx context.Context, role, supplierID, status, from, to string) ([]Payable, error) {
	if !staff(role) {
		return nil, middleware.Forbidden("forbidden", "staff only")
	}
	items, err := s.store.ListPayables(ctx, supplierID, status, from, to)
	if err != nil {
		return nil, middleware.Internal("internal_error", "internal server error")
	}
	return items, nil
}
