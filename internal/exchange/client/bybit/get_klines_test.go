package bybit

import (
	"os"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lucrumx/bot/internal/utils/testutils"
)

func Test_GetKlines_Integration(t *testing.T) {
	if os.Getenv("INTEGRATION_TEST") != "1" {
		t.Skip("skip: set INTEGRATION_TEST=1 to run")
	}

	cfg := testutils.LoadTestConfig(t)
	client := NewByBitClient(cfg, zerolog.Nop())

	candles, err := client.GetKlines(t.Context(), "BTCUSDT", 15, 10)
	require.NoError(t, err)
	assert.Len(t, candles, 10)
	assert.True(t, candles[0].StartTime.Before(candles[1].StartTime), "candles must be ascending")
	assert.True(t, candles[0].Close.IsPositive())
}
