// Package sms notifies tip recipients without logging full MSISDNs.
package sms

import (
	"context"

	"github.com/rs/zerolog"

	"virungapay-be/internal/crypto"
)

// Notifier delivers short text messages.
type Notifier interface {
	Notify(ctx context.Context, msisdn, text string) error
}

// LogOnly writes a masked delivery line; never logs the full number.
type LogOnly struct{}

// Notify logs a masked MSISDN and message length only.
func (LogOnly) Notify(ctx context.Context, msisdn, text string) error {
	zerolog.Ctx(ctx).Info().
		Str("msisdn", crypto.Mask(msisdn)).
		Int("text_len", len(text)).
		Msg("sms notify (simulated)")
	return nil
}
