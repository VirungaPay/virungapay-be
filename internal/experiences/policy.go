package experiences

import "time"

// PLACEHOLDER cancellation windows — product has not locked final policy yet.
// Keep all thresholds here so matrix tests and runtime stay in sync.
const (
	// FlexibleFullRefundHours: full refund until this many hours before start.
	FlexibleFullRefundHours = 48 // PLACEHOLDER

	// ModerateFullRefundHours: full refund until this many hours before start.
	ModerateFullRefundHours = 7 * 24 // PLACEHOLDER (7 days)
	// ModeratePartialRefundBps: refund fraction after the full window closes.
	ModeratePartialRefundBps = 5000 // PLACEHOLDER 50%

	// StrictNoRefundHours: no refund inside this many hours before start.
	StrictNoRefundHours = 14 * 24 // PLACEHOLDER (14 days)
)

// RefundFractionBps returns the refundable share of charged_minor (0–10000)
// given policy and hours until the slot starts. Fulfilled bookings are not cancellable
// at the service layer; this helper assumes status is still confirmed.
func RefundFractionBps(policy string, hoursUntilStart float64) int {
	switch policy {
	case PolicyFlexible:
		if hoursUntilStart >= FlexibleFullRefundHours {
			return 10000
		}
		return 0
	case PolicyModerate:
		if hoursUntilStart >= ModerateFullRefundHours {
			return 10000
		}
		if hoursUntilStart > 0 {
			return ModeratePartialRefundBps
		}
		return 0
	case PolicyStrict:
		if hoursUntilStart >= StrictNoRefundHours {
			return 10000
		}
		return 0
	default:
		return 0
	}
}

// HoursUntil returns fractional hours from now until startsAt (may be negative).
func HoursUntil(now, startsAt time.Time) float64 {
	return startsAt.Sub(now).Hours()
}
