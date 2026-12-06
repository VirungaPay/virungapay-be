package impact

import (
	"errors"
	"testing"

	"virungapay-be/internal/money"
)

func TestReconcileLinesMatchesTotal(t *testing.T) {
	lines := BuildTipLines(20000, 900, "UGX", "guide")
	if err := ReconcileLines(20900, lines); err != nil {
		t.Fatalf("expected match: %v", err)
	}
	if err := ReconcileLines(20000, lines); !errors.Is(err, ErrLinesMismatch) {
		t.Fatalf("expected mismatch, got %v", err)
	}
}

func TestPlatformFeeAlwaysOwnLine(t *testing.T) {
	tipLines := BuildTipLines(1000, 0, "UGX", "porter")
	if len(tipLines) != 2 {
		t.Fatalf("want 2 lines, got %d", len(tipLines))
	}
	if tipLines[1].RecipientType != RecipientPlatformFee {
		t.Fatalf("fee line missing: %+v", tipLines)
	}
	donationLines := BuildDonationLines(5000, 0, "UGX", "Bwindi community livelihoods")
	if err := ReconcileLines(5000, donationLines); err != nil {
		t.Fatal(err)
	}
	if donationLines[1].RecipientType != RecipientPlatformFee || donationLines[1].AmountMinor != 0 {
		t.Fatalf("donation fee line: %+v", donationLines[1])
	}
	bookingLines := BuildBookingLines(4500, 500, "USD", "Bwindi forest walk")
	if err := ReconcileLines(5000, bookingLines); err != nil {
		t.Fatal(err)
	}
	if bookingLines[0].RecipientType != RecipientOperator || bookingLines[1].RecipientType != RecipientPlatformFee {
		t.Fatalf("booking lines: %+v", bookingLines)
	}
}

func TestRoundingAcrossUGXAndUSDDisplay(t *testing.T) {
	cases := []struct {
		ugx  int64
		rate string
		usd  int64
	}{
		{40000, "4000", 1000},
		{1000, "4000", 25},
		{3700, "3700", 100},
		{1, "3700", 0}, // half-up: 1/3700 < 0.005 USD
	}
	for _, tc := range cases {
		got, err := DisplayUSD(tc.ugx, "UGX", tc.rate)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.usd {
			t.Fatalf("UGX %d @%s -> %d want %d", tc.ugx, tc.rate, got, tc.usd)
		}
	}
	// USD minor units round-trip via money helpers used by receipts.
	text, err := money.FormatMinor(1250, "USD")
	if err != nil {
		t.Fatal(err)
	}
	if text != "12.50" {
		t.Fatalf("got %q", text)
	}
	back, err := money.ParseDecimalToMinor(text, "USD")
	if err != nil || back != 1250 {
		t.Fatalf("parse got %d err %v", back, err)
	}
}

func TestShareToIndividualsBps(t *testing.T) {
	if got := ShareToIndividualsBps(20000, 20900); got != 9569 {
		// 20000/20900 * 10000 = 9569.377… half-up via total/2 → 9569
		t.Fatalf("got %d", got)
	}
	if got := ShareToIndividualsBps(0, 0); got != 0 {
		t.Fatalf("got %d", got)
	}
}
