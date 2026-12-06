package experiences

import (
	"context"
	"strings"
	"sync"
	"time"
)

// FXRateProvider quotes a conversion rate for booking charge lock-in.
type FXRateProvider interface {
	Rate(ctx context.Context, from, to string) (rate string, source string, at time.Time, err error)
}

// SimulatedFX is a fixed-rate FX provider for the MVP simulation.
type SimulatedFX struct {
	mu     sync.RWMutex
	rate   string // UGX per 1 USD
	source string
	now    func() time.Time
}

// NewSimulatedFX builds a quote source. Empty rate defaults to 3700 (PLACEHOLDER).
func NewSimulatedFX(rate, source string) *SimulatedFX {
	rate = strings.TrimSpace(rate)
	if rate == "" {
		rate = "3700" // PLACEHOLDER fictional USD/UGX
	}
	source = strings.TrimSpace(source)
	if source == "" {
		source = "simulated"
	}
	return &SimulatedFX{
		rate:   rate,
		source: source,
		now:    func() time.Time { return time.Now().UTC() },
	}
}

// Rate returns UGX-per-USD style quotes for USD↔UGX. Same-currency returns "1".
func (s *SimulatedFX) Rate(ctx context.Context, from, to string) (string, string, time.Time, error) {
	_ = ctx
	from = strings.ToUpper(strings.TrimSpace(from))
	to = strings.ToUpper(strings.TrimSpace(to))
	at := s.now()
	if from == to {
		return "1", s.source, at, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	// ConvertMinor expects the USD/UGX pair rate (UGX per 1 USD) for both directions.
	if (from == "USD" && to == "UGX") || (from == "UGX" && to == "USD") {
		return s.rate, s.source, at, nil
	}
	return "", "", at, errUnsupportedPair
}

// SetRate updates the simulated quote (tests).
func (s *SimulatedFX) SetRate(rate string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rate = strings.TrimSpace(rate)
}

var errUnsupportedPair = errString("unsupported currency pair")

type errString string

func (e errString) Error() string { return string(e) }
