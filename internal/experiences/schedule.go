package experiences

import (
	"strings"
	"time"

	"virungapay-be/internal/middleware"
)

func normalizeKind(raw string) (string, error) {
	kind := strings.ToLower(strings.TrimSpace(raw))
	if kind == "" {
		kind = KindTour
	}
	switch kind {
	case KindTour, KindEvent:
		return kind, nil
	default:
		return "", middleware.Invalid("invalid_request", "kind must be tour or event")
	}
}

func normalizeSchedule(kind, raw string, month, day *int) (string, *int, *int, error) {
	schedule := strings.ToLower(strings.TrimSpace(raw))
	if schedule == "" {
		if kind == KindEvent {
			schedule = ScheduleOneTime
		} else {
			schedule = ScheduleSlotBased
		}
	}
	switch schedule {
	case ScheduleSlotBased, ScheduleOneTime, ScheduleAnnual:
	default:
		return "", nil, nil, middleware.Invalid("invalid_request", "schedule_type must be slot_based, one_time, or annual")
	}
	if schedule != ScheduleAnnual {
		return schedule, nil, nil, nil
	}
	if month == nil || day == nil {
		return "", nil, nil, middleware.Invalid("invalid_request", "annual events require annual_month and annual_day")
	}
	m, d := *month, *day
	if m < 1 || m > 12 || d < 1 || d > 31 {
		return "", nil, nil, middleware.Invalid("invalid_request", "invalid annual_month or annual_day")
	}
	// Validate calendar day for a non-leap reference year.
	ref := time.Date(2021, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	if int(ref.Month()) != m || ref.Day() != d {
		return "", nil, nil, middleware.Invalid("invalid_request", "invalid annual date")
	}
	return schedule, &m, &d, nil
}

func seedSlotTimes(schedule string, month, day *int, startsAt *time.Time, now time.Time, yearsAhead int) ([]time.Time, error) {
	switch schedule {
	case ScheduleOneTime:
		if startsAt == nil || startsAt.IsZero() {
			return nil, middleware.Invalid("invalid_request", "one_time listings require starts_at")
		}
		t := startsAt.UTC()
		if !t.After(now) {
			return nil, middleware.Invalid("invalid_request", "starts_at must be in the future")
		}
		return []time.Time{t}, nil
	case ScheduleAnnual:
		if month == nil || day == nil {
			return nil, middleware.Invalid("invalid_request", "annual events require annual_month and annual_day")
		}
		if yearsAhead < 1 {
			yearsAhead = 3
		}
		out := make([]time.Time, 0, yearsAhead)
		year := now.Year()
		for len(out) < yearsAhead {
			candidate := time.Date(year, time.Month(*month), *day, 9, 0, 0, 0, time.UTC)
			if startsAt != nil && !startsAt.IsZero() && year == startsAt.UTC().Year() {
				candidate = startsAt.UTC()
			}
			if candidate.After(now) {
				out = append(out, candidate)
			}
			year++
			if year > now.Year()+10 {
				break
			}
		}
		if len(out) == 0 {
			return nil, middleware.Invalid("invalid_request", "could not schedule annual occurrences in the future")
		}
		return out, nil
	default:
		return nil, nil
	}
}
