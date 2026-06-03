package sidewaysbot

import (
	"testing"

	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lucrumx/bot/internal/config"
	"github.com/lucrumx/bot/internal/exchange"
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

func TestSidewaysDetector_BreakoutSuppressesEntry(t *testing.T) {
	// 6 flat candles → would be sideways, but the last candle has a high wick 10% above UpperBB.
	// breakout_lookback=3, breakout_threshold_pct=1.0 → should suppress IsSideways.
	cfg := config.SidewaysBotConfig{
		KlineLimit:           6,
		BBWidthThreshold:     0.05,
		BreakoutLookback:     3,
		BreakoutThresholdPct: 1.0,
	}
	store := NewCandleStore(20)
	for _, c := range makeFlatCandles(5, 100.0) {
		store.Append("BTCUSDT", c)
	}
	// Candle with wick 15% above the flat range — simulates a breakout + pullback.
	breakout := makeFlatCandles(1, 100.0)[0]
	breakout.High = decimal.NewFromFloat(115.0) // well above any BB upper band
	store.Append("BTCUSDT", breakout)

	d := NewSidewaysDetector(cfg, store, zerolog.Nop())
	d.Evaluate("BTCUSDT")

	state, ok := d.State("BTCUSDT")
	require.True(t, ok)
	assert.False(t, state.IsSideways, "breakout wick should suppress sideways signal")
}

func TestSidewaysDetector_BreakoutOutsideLookbackAllowed(t *testing.T) {
	// Breakout candle is older than the lookback window → should NOT suppress.
	cfg := config.SidewaysBotConfig{
		KlineLimit:           6,
		BBWidthThreshold:     0.05,
		BreakoutLookback:     2, // only last 2 candles checked
		BreakoutThresholdPct: 1.0,
	}
	store := NewCandleStore(20)
	// First candle has a huge wick (outside lookback window).
	breakout := makeFlatCandles(1, 100.0)[0]
	breakout.High = decimal.NewFromFloat(115.0)
	store.Append("BTCUSDT", breakout)
	// 5 more flat candles — these are the ones in the lookback window.
	for _, c := range makeFlatCandles(5, 100.0) {
		store.Append("BTCUSDT", c)
	}

	d := NewSidewaysDetector(cfg, store, zerolog.Nop())
	d.Evaluate("BTCUSDT")

	state, ok := d.State("BTCUSDT")
	require.True(t, ok)
	assert.True(t, state.IsSideways, "old breakout outside lookback should not suppress sideways")
}

func TestSidewaysDetector_ShortTermSlopeSuppressesSlowDrift(t *testing.T) {
	// Simulate ENSUSDT scenario: 6 candles with gradual decline, no individual wick
	// going far enough below LowerBB to trigger the wick check, but the combined
	// slope is steep enough to suppress entry.
	cfg := config.SidewaysBotConfig{
		KlineLimit:           6,
		BBWidthThreshold:     0.05,
		BreakoutLookback:     6,
		BreakoutThresholdPct: 0.5, // wick threshold — won't trigger for this scenario
		ShortTermSlopePct:    0.4, // slope threshold — should trigger
	}
	store := NewCandleStore(20)
	// Gradual decline: 100.0 → 99.0 (1% decline) over 6 candles.
	// Each candle is flat (High=Close+tiny, Low=Close-tiny) so no wick sticks out.
	prices := []float64{100.0, 99.8, 99.6, 99.4, 99.2, 99.0}
	for _, p := range prices {
		c := makeFlatCandles(1, p)[0]
		store.Append("BTCUSDT", c)
	}

	d := NewSidewaysDetector(cfg, store, zerolog.Nop())
	d.Evaluate("BTCUSDT")

	state, ok := d.State("BTCUSDT")
	require.True(t, ok)
	assert.False(t, state.IsSideways, "short-term slope should suppress sideways signal for slow drift")
}

func TestSidewaysDetector_ADXTrendingSuppressesSignal(t *testing.T) {
	// 60 candles with a strong uptrend → BB width may still look narrow (recent range)
	// but ADX will be high → should suppress sideways signal.
	cfg := config.SidewaysBotConfig{
		KlineLimit:       60,
		BBWidthThreshold: 0.10, // generous to ensure BB doesn't reject
		ADXPeriod:        14,
		ADXThreshold:     25.0,
	}
	store := NewCandleStore(70)
	for i := 0; i < 60; i++ {
		p := decimal.NewFromFloat(float64(100 + i)) // steady rise
		store.Append("BTCUSDT", exchange.Candle{
			Open:  p,
			High:  p.Add(decimal.NewFromFloat(0.5)),
			Low:   p.Sub(decimal.NewFromFloat(0.5)),
			Close: p,
		})
	}

	d := NewSidewaysDetector(cfg, store, zerolog.Nop())
	d.Evaluate("BTCUSDT")

	state, ok := d.State("BTCUSDT")
	require.True(t, ok)
	assert.False(t, state.IsSideways, "trending market should be rejected by ADX filter")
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
