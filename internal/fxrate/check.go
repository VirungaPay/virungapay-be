package fxrate

import (
	"context"
	"errors"
	"time"

	"github.com/rs/zerolog"
)

// Apply stores a partner quotation. The caller adds the saved markup.
type Apply func(ctx context.Context, pair, rate string) error

// Refresh fetches the USD/UGX quotation and stores it.
func Refresh(ctx context.Context, source Source, apply Apply) error {
	quote, err := source.Quote(ctx, Pair)
	if err != nil {
		return err
	}
	if quote.Pair != "" && quote.Pair != Pair {
		return errors.New("forex source returned " + quote.Pair)
	}
	return apply(ctx, Pair, quote.Rate)
}

// Run checks immediately, then again after every interval, until ctx is cancelled.
func Run(ctx context.Context, every time.Duration, source Source, apply Apply, logger zerolog.Logger) {
	check := func() {
		err := Refresh(ctx, source, apply)
		if errors.Is(err, ErrNotConfigured) {
			logger.Info().Msg("forex partner is not configured; rate check skipped")
			return
		}
		if err != nil {
			logger.Error().Err(err).Msg("forex rate check failed")
			return
		}
		logger.Info().Str("pair", Pair).Msg("forex rate checked")
	}
	check()
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			check()
		}
	}
}
