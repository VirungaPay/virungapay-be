package experiences

import "testing"

func TestRefundFractionMatrix(t *testing.T) {
	cases := []struct {
		name   string
		policy string
		hours  float64
		want   int
	}{
		{"flexible_full", PolicyFlexible, FlexibleFullRefundHours, 10000},
		{"flexible_full_plus", PolicyFlexible, FlexibleFullRefundHours + 1, 10000},
		{"flexible_inside", PolicyFlexible, FlexibleFullRefundHours - 1, 0},
		{"moderate_full", PolicyModerate, ModerateFullRefundHours, 10000},
		{"moderate_partial", PolicyModerate, ModerateFullRefundHours - 1, ModeratePartialRefundBps},
		{"moderate_started", PolicyModerate, 0, 0},
		{"strict_full", PolicyStrict, StrictNoRefundHours, 10000},
		{"strict_inside", PolicyStrict, StrictNoRefundHours - 1, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := RefundFractionBps(tc.policy, tc.hours)
			if got != tc.want {
				t.Fatalf("got %d want %d", got, tc.want)
			}
		})
	}
}

func TestRefundUsesChargedMinorFraction(t *testing.T) {
	charged := int64(370000) // e.g. locked UGX charge
	frac := RefundFractionBps(PolicyModerate, float64(ModerateFullRefundHours-24))
	if frac != ModeratePartialRefundBps {
		t.Fatalf("frac %d", frac)
	}
	refundable := (charged * int64(frac)) / 10000
	if refundable != 185000 {
		t.Fatalf("refundable %d", refundable)
	}
}
