package moex

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func Test_GetFuturesTicker_Integration(t *testing.T) {
	if os.Getenv("INTEGRATION_TEST") != "1" {
		t.Skip("skip: set INTEGRATION_TEST=1 to run")
	}

	client := NewMOEXApiClient()
	ctx := t.Context()

	// Test with Gold futures (GDM6)
	ticker, err := client.GetFuturesTicker(ctx, "GDM6")
	require.NoError(t, err, "Error getting futures ticker")
	require.NotNil(t, ticker, "Ticker should not be nil")
	require.Equal(t, "GDM6", ticker.SecurityID)
	require.Greater(t, ticker.LastPrice, 0.0, "Last price should be positive")

	t.Logf("Gold (GDM6) Last Price: %.2f", ticker.LastPrice)
}

func Test_GetAllFuturesTickers_Integration(t *testing.T) {
	if os.Getenv("INTEGRATION_TEST") != "1" {
		t.Skip("skip: set INTEGRATION_TEST=1 to run")
	}
	ctx := t.Context()

	client := NewMOEXApiClient()

	tickers, err := client.GetAllFuturesTickers(ctx)
	require.NoError(t, err, "Error getting all futures tickers")
	require.NotEmpty(t, tickers, "Should have at least one ticker")

	t.Logf("Total futures tickers: %d", len(tickers))

	// Check that we have some commodity futures
	var foundGold, foundSilver, foundOil bool
	for _, ticker := range tickers {
		if ticker.SecurityID == "GDM6" {
			foundGold = true
		}
		if ticker.SecurityID == "SLVRUBF" {
			foundSilver = true
		}
		if ticker.SecurityID == "BRM6" {
			foundOil = true
		}
	}

	require.True(t, foundGold, "Should find Gold futures")
	require.True(t, foundSilver, "Should find Silver futures")
	require.True(t, foundOil, "Should find Brent Oil futures")
}
