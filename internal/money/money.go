// Package money holds ISO currency exponents and int64 minor-unit helpers.
// Wallet storage remains decimal strings; convert at the tip ledger edge.
package money

import (
	"fmt"
	"math/big"
	"strings"
)

// Exponent is the ISO 4217 fraction digits for a currency.
// RWF/KES are allow-listed for guide local-currency experiences (wallets later).
var Exponent = map[string]int{
	"USD": 2,
	"UGX": 0,
	"RWF": 0,
	"KES": 2,
}

// Valid reports whether currency is supported.
func Valid(currency string) bool {
	_, ok := Exponent[strings.ToUpper(strings.TrimSpace(currency))]
	return ok
}

// FormatMinor renders minor units as a decimal string for NUMERIC wallets.
func FormatMinor(minor int64, currency string) (string, error) {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	exp, ok := Exponent[currency]
	if !ok {
		return "", fmt.Errorf("unsupported currency %q", currency)
	}
	if exp == 0 {
		return fmt.Sprintf("%d.00", minor), nil
	}
	neg := minor < 0
	if neg {
		minor = -minor
	}
	scale := int64(1)
	for i := 0; i < exp; i++ {
		scale *= 10
	}
	whole := minor / scale
	frac := minor % scale
	sign := ""
	if neg {
		sign = "-"
	}
	return fmt.Sprintf("%s%d.%0*d", sign, whole, exp, frac), nil
}

// ParseDecimalToMinor converts a decimal money string into minor units (half up).
func ParseDecimalToMinor(value, currency string) (int64, error) {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	exp, ok := Exponent[currency]
	if !ok {
		return 0, fmt.Errorf("unsupported currency %q", currency)
	}
	rat, ok := new(big.Rat).SetString(strings.TrimSpace(value))
	if !ok {
		return 0, fmt.Errorf("invalid money %q", value)
	}
	scale := new(big.Rat).SetInt64(pow10(exp))
	scaled := new(big.Rat).Mul(rat, scale)
	return roundHalfUp(scaled), nil
}

// FeeMinor returns flat + percent (bps) fee in minor units, rounded half up.
func FeeMinor(amountMinor, flatMinor int64, bps int) int64 {
	if amountMinor < 0 {
		amountMinor = 0
	}
	if flatMinor < 0 {
		flatMinor = 0
	}
	if bps < 0 {
		bps = 0
	}
	percent := new(big.Rat).SetFrac(
		big.NewInt(amountMinor*int64(bps)),
		big.NewInt(10000),
	)
	return flatMinor + roundHalfUp(percent)
}

// ConvertMinor converts amount from one currency to another using a decimal rate
// quoted as units of quote per one unit of base (e.g. USD/UGX rate 3700 means
// 1 USD = 3700 UGX). Rounding is half up into the destination exponent.
func ConvertMinor(amountMinor int64, from, to, rate string) (int64, error) {
	from = strings.ToUpper(strings.TrimSpace(from))
	to = strings.ToUpper(strings.TrimSpace(to))
	if from == to {
		return amountMinor, nil
	}
	if !Valid(from) || !Valid(to) {
		return 0, fmt.Errorf("unsupported currency pair %s/%s", from, to)
	}
	quote, ok := new(big.Rat).SetString(strings.TrimSpace(rate))
	if !ok || quote.Sign() <= 0 {
		return 0, fmt.Errorf("invalid rate %q", rate)
	}
	fromMajor := new(big.Rat).SetFrac(big.NewInt(amountMinor), big.NewInt(pow10(Exponent[from])))
	var toMajor *big.Rat
	// USD/UGX style: rate is UGX per 1 USD.
	switch {
	case from == "USD" && to == "UGX":
		toMajor = new(big.Rat).Mul(fromMajor, quote)
	case from == "UGX" && to == "USD":
		toMajor = new(big.Rat).Quo(fromMajor, quote)
	default:
		return 0, fmt.Errorf("unsupported conversion %s->%s", from, to)
	}
	scaled := new(big.Rat).Mul(toMajor, big.NewRat(pow10(Exponent[to]), 1))
	return roundHalfUp(scaled), nil
}

func pow10(exp int) int64 {
	n := int64(1)
	for i := 0; i < exp; i++ {
		n *= 10
	}
	return n
}

// roundHalfUp rounds a rational to the nearest int64, ties away from zero via +0.5 then trunc toward zero on the sum.
func roundHalfUp(v *big.Rat) int64 {
	if v == nil {
		return 0
	}
	neg := v.Sign() < 0
	abs := new(big.Rat).Abs(v)
	half := big.NewRat(1, 2)
	abs.Add(abs, half)
	whole := new(big.Int).Quo(abs.Num(), abs.Denom())
	out := whole.Int64()
	if neg {
		return -out
	}
	return out
}
