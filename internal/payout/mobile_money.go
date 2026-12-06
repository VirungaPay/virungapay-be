// Package payout abstracts mobile-money disbursement behind a provider interface.
package payout

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

// Request is one disbursement to a payee MSISDN.
type Request struct {
	TipID       string
	AmountMinor int64
	Currency    string
	Network     string
	MSISDN      string
}

// Provider sends and checks mobile-money payouts.
type Provider interface {
	Send(ctx context.Context, req Request) (ref string, err error)
	Status(ctx context.Context, ref string) (string, error)
}

// Simulated is an in-process payout provider with delay and failure injection.
type Simulated struct {
	Delay       time.Duration
	FailEvery   int32 // fail every Nth Send when > 0
	FailAlways  bool
	mu          sync.Mutex
	sent        int32
	statuses    map[string]string
}

// NewSimulated builds a configurable simulated provider.
func NewSimulated(delay time.Duration, failEvery int, failAlways bool) *Simulated {
	return &Simulated{
		Delay:      delay,
		FailEvery:  int32(failEvery),
		FailAlways: failAlways,
		statuses:   map[string]string{},
	}
}

// Send queues a payout and returns a provider reference.
func (s *Simulated) Send(ctx context.Context, req Request) (string, error) {
	if s.Delay > 0 {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(s.Delay):
		}
	}
	n := atomic.AddInt32(&s.sent, 1)
	ref := "sim_" + uuid.NewString()
	status := "pending"
	if s.FailAlways || (s.FailEvery > 0 && n%s.FailEvery == 0) {
		status = "failed"
		s.mu.Lock()
		s.statuses[ref] = status
		s.mu.Unlock()
		return ref, errors.New("simulated payout failure")
	}
	s.mu.Lock()
	s.statuses[ref] = status
	s.mu.Unlock()
	_ = req
	return ref, nil
}

// Status returns pending|sent|failed for a reference.
func (s *Simulated) Status(ctx context.Context, ref string) (string, error) {
	_ = ctx
	s.mu.Lock()
	defer s.mu.Unlock()
	status, ok := s.statuses[ref]
	if !ok {
		return "", errors.New("unknown payout ref")
	}
	return status, nil
}

// Mark sets a ref status (used by the simulated webhook).
func (s *Simulated) Mark(ref, status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.statuses[ref] = status
}
