package fxrate

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestPendingSourceSkipsUntilAPartnerIsChosen(t *testing.T) {
	_, err := NewSource("", "").Quote(context.Background(), Pair)
	require.ErrorIs(t, err, ErrNotConfigured)
}

func TestHTTPSourceReadsTheQuotation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer secret", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"pair":"USD/UGX","rate":"3700.50"}`))
	}))
	t.Cleanup(srv.Close)

	quote, err := NewSource(srv.URL, "secret").Quote(context.Background(), Pair)
	require.NoError(t, err)
	require.Equal(t, "3700.50", quote.Rate)
}

func TestRefreshSkipsWhenThePartnerIsMissing(t *testing.T) {
	err := Refresh(context.Background(), Pending{}, func(context.Context, string, string) error {
		t.Fatal("applied a rate")
		return nil
	})
	require.ErrorIs(t, err, ErrNotConfigured)
}

func TestRunChecksImmediately(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	applied := make(chan string, 1)
	done := make(chan struct{})
	go func() {
		Run(ctx, time.Hour, stubSource{rate: "3700"}, func(_ context.Context, pair, rate string) error {
			require.Equal(t, Pair, pair)
			applied <- rate
			cancel()
			return nil
		}, zerolog.Nop())
		close(done)
	}()

	require.Equal(t, "3700", <-applied)
	<-done
}

type stubSource struct {
	rate string
}

func (s stubSource) Quote(context.Context, string) (Quote, error) {
	return Quote{Pair: Pair, Rate: s.rate}, nil
}
