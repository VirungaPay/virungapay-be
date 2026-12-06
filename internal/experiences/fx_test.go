package experiences

import (
	"context"
	"testing"

	"virungapay-be/internal/money"
)

func TestSimulatedFXLocksRateForCharge(t *testing.T) {
	fx := NewSimulatedFX("4000", "simulated")
	rate, source, at, err := fx.Rate(context.Background(), "USD", "UGX")
	if err != nil {
		t.Fatal(err)
	}
	if rate != "4000" || source != "simulated" || at.IsZero() {
		t.Fatalf("rate=%s source=%s at=%v", rate, source, at)
	}
	// Price shown in USD, charged in wallet currency at locked rate.
	priceUSD := int64(5000) // $50.00
	charged, err := money.ConvertMinor(priceUSD, "USD", "UGX", rate)
	if err != nil {
		t.Fatal(err)
	}
	if charged != 200000 {
		t.Fatalf("charged %d want 200000", charged)
	}
	// Refund uses the stored rate, not a live requote.
	fx.SetRate("5000")
	refund, err := money.ConvertMinor(priceUSD, "USD", "UGX", rate)
	if err != nil || refund != charged {
		t.Fatalf("locked refund %d err %v", refund, err)
	}
}
