package weborigin

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAllowedKeepsTheDeployedWebsite(t *testing.T) {
	got := Allowed("https://dev.virungapay.com", "http://localhost:3000", []string{"http://localhost:3000"})
	require.Equal(t, "https://dev.virungapay.com", got)
	require.Equal(t, "https://dev.virungapay.com", From(NewContext(context.Background(), got), "http://localhost:3000"))
}

func TestAllowedRejectsAStrangerAndTheAPIHost(t *testing.T) {
	require.Empty(t, Allowed("https://evil.example", "http://localhost:3000", nil))
	require.Empty(t, Allowed("https://dev.api.virungapay.com", "http://localhost:3000", nil))
	require.Empty(t, Allowed("http://dev.virungapay.com", "http://localhost:3000", nil))
}

func TestFromUsesTheConfiguredOriginWhenTheRequestHasNone(t *testing.T) {
	require.Equal(t, "http://localhost:3000", From(context.Background(), "http://localhost:3000"))
}
