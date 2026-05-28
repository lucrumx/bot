package binance

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func Test_GetTickerPrice_Integration(t *testing.T) {
	if os.Getenv("INTEGRATION_TEST") != "1" {
		t.Skip("skip: set INTEGRATION_TEST=1 to run")
	}

	client := NewClient()
	ctx := context.Background()

	// Test with Gold (XAUUSDT)
	ticker, err := client.GetTickerPrice(ctx, "XAUUSDT")
	require.NoError(t, err, "Error getting ticker price")
	require.NotNil(t, ticker, "Ticker should not be nil")
	require.Equal(t, "XAUUSDT", ticker.Symbol)
	require.NotEmpty(t, ticker.Price, "Price should not be empty")
	require.Greater(t, ticker.Time, int64(0), "Timestamp should be positive")

	t.Logf("Gold (XAUUSDT) Price: %s at %d", ticker.Price, ticker.Time)
}

func Test_GetAllTickerPrices_Integration(t *testing.T) {
	if os.Getenv("INTEGRATION_TEST") != "1" {
		t.Skip("skip: set INTEGRATION_TEST=1 to run")
	}

	client := NewClient()
	ctx := context.Background()

	tickers, err := client.GetAllTickerPrices(ctx)
	require.NoError(t, err, "Error getting all ticker prices")
	require.NotEmpty(t, tickers, "Should have at least one ticker")

	t.Logf("Total Binance futures tickers: %d", len(tickers))

	// Check that we have some commodity futures
	var foundGold, foundSilver bool
	for _, ticker := range tickers {
		if ticker.Symbol == "XAUUSDT" {
			foundGold = true
		}
		if ticker.Symbol == "XAGUSDT" {
			foundSilver = true
		}
	}

	require.True(t, foundGold, "Should find Gold futures")
	require.True(t, foundSilver, "Should find Silver futures")
}
