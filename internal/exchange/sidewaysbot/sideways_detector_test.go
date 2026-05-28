package sidewaysbot

import (
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lucrumx/bot/internal/config"
)

func TestSidewaysDetector_IdentifiesSideways(t *testing.T) {
	// KlineLimit=6: load 6 candles, BB period=6
	cfg := config.SidewaysBotConfig{KlineLimit: 6, BBWidthThreshold: 0.05}
	store := NewCandleStore(20)
	for _, c := range makeFlatCandles(6, 100.0) {
		store.Append("BTCUSDT", c)
	}

	d := NewSidewaysDetector(cfg, store, zerolog.Nop())
	d.Evaluate("BTCUSDT")

	state, ok := d.State("BTCUSDT")
	require.True(t, ok)
	assert.True(t, state.IsSideways)
	assert.True(t, state.UpperBB.GreaterThanOrEqual(state.LowerBB))
}

func TestSidewaysDetector_TrendingNotSideways(t *testing.T) {
	// 6 candles trending sharply up → wide BB over the full window
	cfg := config.SidewaysBotConfig{KlineLimit: 6, BBWidthThreshold: 0.01}
	store := NewCandleStore(20)
	for i := 0; i < 6; i++ {
		store.Append("BTCUSDT", makeFlatCandles(1, float64(100+i*20))[0])
	}

	d := NewSidewaysDetector(cfg, store, zerolog.Nop())
	d.Evaluate("BTCUSDT")

	state, ok := d.State("BTCUSDT")
	require.True(t, ok)
	assert.False(t, state.IsSideways)
}

func TestSidewaysDetector_NotEnoughCandles(t *testing.T) {
	// KlineLimit=20 but only 1 candle in store → BollingerBands fails → not sideways
	cfg := config.SidewaysBotConfig{KlineLimit: 20, BBWidthThreshold: 0.04}
	store := NewCandleStore(30)
	store.Append("BTCUSDT", makeFlatCandles(1, 100.0)[0])

	d := NewSidewaysDetector(cfg, store, zerolog.Nop())
	d.Evaluate("BTCUSDT") // must not panic

	state, ok := d.State("BTCUSDT")
	require.True(t, ok)
	assert.False(t, state.IsSideways)
}
