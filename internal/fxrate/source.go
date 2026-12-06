// Package fxrate checks the USD/UGX quotation on a schedule.
// The rate partner is not chosen yet. Leave FX_RATE_URL empty until it is.
package fxrate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const Pair = "USD/UGX"

// ErrNotConfigured means the rate partner has not been connected.
var ErrNotConfigured = errors.New("forex partner is not configured")

// Quote is the partner quotation before VirungaPay's markup.
type Quote struct {
	Pair string
	Rate string
}

// Source fetches one quotation. A future partner replaces or configures this.
type Source interface {
	Quote(ctx context.Context, pair string) (Quote, error)
}

// Pending is the source used until FX_RATE_URL is set.
type Pending struct{}

func (Pending) Quote(context.Context, string) (Quote, error) {
	return Quote{}, ErrNotConfigured
}

// HTTPSource reads a quotation from GET FX_RATE_URL.
// The body is JSON {"rate":"3700.50"}. Pair is optional and must be USD/UGX when present.
type HTTPSource struct {
	URL    string
	Token  string
	Client *http.Client
}

// NewSource returns the pending source until a partner URL is configured.
func NewSource(rawURL, token string) Source {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return Pending{}
	}
	return &HTTPSource{URL: rawURL, Token: strings.TrimSpace(token), Client: &http.Client{Timeout: 15 * time.Second}}
}

func (s *HTTPSource) Quote(ctx context.Context, pair string) (Quote, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return Quote{}, err
	}
	req.Header.Set("Accept", "application/json")
	if s.Token != "" {
		req.Header.Set("Authorization", "Bearer "+s.Token)
	}
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		return Quote{}, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return Quote{}, err
	}
	if res.StatusCode != http.StatusOK {
		return Quote{}, fmt.Errorf("forex rate source returned %d", res.StatusCode)
	}
	var payload struct {
		Pair string `json:"pair"`
		Rate string `json:"rate"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return Quote{}, fmt.Errorf("forex rate source returned invalid JSON")
	}
	payload.Rate = strings.TrimSpace(payload.Rate)
	payload.Pair = strings.TrimSpace(payload.Pair)
	if payload.Rate == "" {
		return Quote{}, fmt.Errorf("forex rate source omitted the rate")
	}
	if payload.Pair != "" && payload.Pair != pair {
		return Quote{}, fmt.Errorf("forex rate source returned %s", payload.Pair)
	}
	return Quote{Pair: pair, Rate: payload.Rate}, nil
}
