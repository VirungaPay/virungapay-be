package experiences

import (
	"testing"
	"time"
)

func TestNormalizeKindAndSchedule(t *testing.T) {
	kind, err := normalizeKind("event")
	if err != nil || kind != KindEvent {
		t.Fatalf("kind=%q err=%v", kind, err)
	}
	schedule, month, day, err := normalizeSchedule(KindEvent, "annual", intPtr(3), intPtr(15))
	if err != nil || schedule != ScheduleAnnual || month == nil || day == nil {
		t.Fatalf("schedule=%q month=%v day=%v err=%v", schedule, month, day, err)
	}
	_, _, _, err = normalizeSchedule(KindEvent, "annual", nil, nil)
	if err == nil {
		t.Fatal("expected annual without date to fail")
	}
}

func TestSeedSlotTimes(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	one := now.Add(48 * time.Hour)
	times, err := seedSlotTimes(ScheduleOneTime, nil, nil, &one, now, 3)
	if err != nil || len(times) != 1 {
		t.Fatalf("one_time: %v %#v", err, times)
	}
	m, d := 3, 15
	times, err = seedSlotTimes(ScheduleAnnual, &m, &d, nil, now, 3)
	if err != nil || len(times) != 3 {
		t.Fatalf("annual: %v %#v", err, times)
	}
}

func intPtr(v int) *int { return &v }
