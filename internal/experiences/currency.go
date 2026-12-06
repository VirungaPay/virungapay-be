package experiences

import (
	"strings"

	"virungapay-be/internal/money"
)

const (
	// FXRiskSameCurrency is used when listing and wallet charge share one currency (no FX).
	FXRiskSameCurrency = "same_currency"
)

// GuideLocalCurrency returns the payout/listing currency for a guide.
// Uganda guides start on UGX; extend here when RWF/KES wallets go live.
func GuideLocalCurrency(_userID string) string {
	return "UGX"
}

// SupportedExperienceCurrency reports currencies allowed on listings and payables.
func SupportedExperienceCurrency(currency string) bool {
	c := strings.ToUpper(strings.TrimSpace(currency))
	switch c {
	case "UGX", "USD", "RWF", "KES":
		return money.Valid(c)
	default:
		return false
	}
}

// GuideCurrencyEnabled is true when guides may price listings in that currency today.
// RWF/KES are schema-ready but not enabled until wallets exist.
func GuideCurrencyEnabled(currency string) bool {
	c := strings.ToUpper(strings.TrimSpace(currency))
	return c == "UGX"
}
