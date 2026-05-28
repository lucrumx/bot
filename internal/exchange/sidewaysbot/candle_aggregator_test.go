package sidewaysbot

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lucrumx/bot/internal/exchange"
)

func TestCandleAggregator_FlushesOnBoundary(t *testing.T) {
	var closed []exchange.Candle
	agg := NewCandleAggregator(15*time.Minute, func(_ string, c exchange.Candle) {
		closed = append(closed, c)
	})

	base := time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC)

	agg.Process(exchange.Trade{Symbol: "BTC", Ts: base.UnixMilli(), Price: 100.0, Volume: 1.0})
	agg.Process(exchange.Trade{Symbol: "BTC", Ts: base.Add(5 * time.Minute).UnixMilli(), Price: 105.0, Volume: 2.0})
	agg.Process(exchange.Trade{Symbol: "BTC", Ts: base.Add(10 * time.Minute).UnixMilli(), Price: 98.0, Volume: 1.5})

	assert.Empty(t, closed, "no flush before boundary")

	// 10:15 — new candle starts, old one is flushed
	agg.Process(exchange.Trade{Symbol: "BTC", Ts: base.Add(15 * time.Minute).UnixMilli(), Price: 102.0, Volume: 0.5})

	require.Len(t, closed, 1)
	c := closed[0]
	assert.Equal(t, base.Unix(), c.StartTime.Unix())
	assert.Equal(t, "100", c.Open.String())
	assert.Equal(t, "105", c.High.String())
	assert.Equal(t, "98", c.Low.String())
	assert.Equal(t, "98", c.Close.String())
	assert.Equal(t, decimal.NewFromFloat(4.5).String(), c.Volume.String())
}

func TestCandleAggregator_TwoSymbolsIndependent(t *testing.T) {
	closed := map[string]int{}
	agg := NewCandleAggregator(15*time.Minute, func(sym string, _ exchange.Candle) {
		closed[sym]++
	})

	base := time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC)
	next := base.Add(15 * time.Minute)

	agg.Process(exchange.Trade{Symbol: "AAA", Ts: base.UnixMilli(), Price: 1.0, Volume: 1.0})
	agg.Process(exchange.Trade{Symbol: "BBB", Ts: base.UnixMilli(), Price: 2.0, Volume: 1.0})
	agg.Process(exchange.Trade{Symbol: "AAA", Ts: next.UnixMilli(), Price: 1.1, Volume: 1.0})

	assert.Equal(t, 1, closed["AAA"])
	assert.Equal(t, 0, closed["BBB"])
}
