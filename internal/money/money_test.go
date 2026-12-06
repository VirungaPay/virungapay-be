package money

import "testing"

func TestFormatAndParseMinor(t *testing.T) {
	cases := []struct {
		currency string
		minor    int64
		text     string
	}{
		{"UGX", 40000, "40000.00"},
		{"UGX", 0, "0.00"},
		{"USD", 1250, "12.50"},
		{"USD", 1, "0.01"},
		{"USD", 100, "1.00"},
	}
	for _, tc := range cases {
		got, err := FormatMinor(tc.minor, tc.currency)
		if err != nil {
			t.Fatalf("%s: %v", tc.currency, err)
		}
		if got != tc.text {
			t.Fatalf("FormatMinor(%d,%s)=%q want %q", tc.minor, tc.currency, got, tc.text)
		}
		back, err := ParseDecimalToMinor(tc.text, tc.currency)
		if err != nil {
			t.Fatalf("parse %s: %v", tc.text, err)
		}
		if back != tc.minor {
			t.Fatalf("ParseDecimalToMinor(%q)=%d want %d", tc.text, back, tc.minor)
		}
	}
}

func TestFeeMinor(t *testing.T) {
	cases := []struct {
		name          string
		amount, flat  int64
		bps           int
		want          int64
	}{
		{"ugx flat only", 40000, 500, 0, 500},
		{"ugx flat+1pct", 40000, 500, 100, 900}, // 500 + 400
		{"ugx half-up bps", 1000, 0, 150, 15},     // 1.5% of 1000 = 15
		{"usd cents", 10000, 50, 100, 150},        // $100 + $0.50 + 1%
	}
	for _, tc := range cases {
		if got := FeeMinor(tc.amount, tc.flat, tc.bps); got != tc.want {
			t.Fatalf("%s: got %d want %d", tc.name, got, tc.want)
		}
	}
}

func TestConvertMinorUSDDisplay(t *testing.T) {
	// 40_000 UGX at 4000 UGX/USD -> 10.00 USD = 1000 cents
	usd, err := ConvertMinor(40000, "UGX", "USD", "4000")
	if err != nil {
		t.Fatal(err)
	}
	if usd != 1000 {
		t.Fatalf("got %d want 1000", usd)
	}
	// Half-up: 1000 UGX / 4000 = 0.25 USD = 25 cents
	usd, err = ConvertMinor(1000, "UGX", "USD", "4000")
	if err != nil {
		t.Fatal(err)
	}
	if usd != 25 {
		t.Fatalf("got %d want 25", usd)
	}
	// 1 USD -> 3700 UGX
	ugx, err := ConvertMinor(100, "USD", "UGX", "3700")
	if err != nil {
		t.Fatal(err)
	}
	if ugx != 3700 {
		t.Fatalf("got %d want 3700", ugx)
	}
}

func TestRoundHalfUpTies(t *testing.T) {
	// 1.5% of 1001 UGX = 15.015 -> 15
	if got := FeeMinor(1001, 0, 150); got != 15 {
		t.Fatalf("got %d want 15", got)
	}
	// 1.5% of 1034 = 15.51 -> 16
	if got := FeeMinor(1034, 0, 150); got != 16 {
		t.Fatalf("got %d want 16", got)
	}
}
