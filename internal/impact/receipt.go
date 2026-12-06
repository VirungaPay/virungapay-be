package impact

import (
	"fmt"
	"strings"

	"virungapay-be/internal/money"
)

// ErrLinesMismatch is returned when receipt lines do not sum to total_minor.
var ErrLinesMismatch = fmt.Errorf("receipt_lines_sum_mismatch")

// ReconcileLines checks that sum(lines.amount_minor) == totalMinor for one currency.
func ReconcileLines(totalMinor int64, lines []ReceiptLine) error {
	var sum int64
	for _, line := range lines {
		if line.AmountMinor < 0 {
			return fmt.Errorf("%w: negative line", ErrLinesMismatch)
		}
		sum += line.AmountMinor
	}
	if sum != totalMinor {
		return fmt.Errorf("%w: sum=%d total=%d", ErrLinesMismatch, sum, totalMinor)
	}
	return nil
}

// BuildTipLines derives tip receipt lines from ledger amounts (no free-text claims).
// Platform fee is always its own line.
func BuildTipLines(amountMinor, feeMinor int64, currency, payeeRole string) []ReceiptLine {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	role := strings.TrimSpace(payeeRole)
	if role == "" {
		role = "payee"
	}
	lines := []ReceiptLine{
		{
			RecipientType: RecipientIndividual,
			Label:         "Tip to " + role,
			Category:      CategoryLivelihoods,
			AmountMinor:   amountMinor,
			Currency:      currency,
			SortOrder:     0,
		},
		{
			RecipientType: RecipientPlatformFee,
			Label:         "Platform fee",
			Category:      CategoryOperations,
			AmountMinor:   feeMinor,
			Currency:      currency,
			SortOrder:     1,
		},
	}
	return lines
}

// BuildBookingLines derives booking receipt lines: operator + platform commission.
func BuildBookingLines(operatorMinor, feeMinor int64, currency, experienceTitle string) []ReceiptLine {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	title := strings.TrimSpace(experienceTitle)
	if title == "" {
		title = "experience operator"
	}
	return []ReceiptLine{
		{
			RecipientType: RecipientOperator,
			Label:         title,
			Category:      CategoryLivelihoods,
			AmountMinor:   operatorMinor,
			Currency:      currency,
			SortOrder:     0,
		},
		{
			RecipientType: RecipientPlatformFee,
			Label:         "Platform fee",
			Category:      CategoryOperations,
			AmountMinor:   feeMinor,
			Currency:      currency,
			SortOrder:     1,
		},
	}
}

// BuildDonationLines derives donation receipt lines. Platform fee is always present (0 when none).
func BuildDonationLines(amountMinor, feeMinor int64, currency, projectName string) []ReceiptLine {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	name := strings.TrimSpace(projectName)
	if name == "" {
		name = "community project"
	}
	return []ReceiptLine{
		{
			RecipientType: RecipientCommunityProject,
			Label:         name,
			Category:      CategoryCommunity,
			AmountMinor:   amountMinor,
			Currency:      currency,
			SortOrder:     0,
		},
		{
			RecipientType: RecipientPlatformFee,
			Label:         "Platform fee",
			Category:      CategoryOperations,
			AmountMinor:   feeMinor,
			Currency:      currency,
			SortOrder:     1,
		},
	}
}

// DisplayUSD converts a minor amount to approximate USD minors for display.
func DisplayUSD(amountMinor int64, currency, rate string) (int64, error) {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if currency == "USD" {
		return amountMinor, nil
	}
	return money.ConvertMinor(amountMinor, currency, "USD", rate)
}

// ShareToIndividualsBps is individuals / total * 10000, half-up via integer math.
func ShareToIndividualsBps(individuals, total int64) int {
	if total <= 0 {
		return 0
	}
	if individuals < 0 {
		individuals = 0
	}
	return int((individuals*10000 + total/2) / total)
}
