package sidewaysbot

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lucrumx/bot/internal/exchange"
)

func TestBollingerBands_FlatPrices(t *testing.T) {
	candles := make([]exchange.Candle, 20)
	for i := range candles {
		candles[i] = exchange.Candle{Close: decimal.NewFromInt(100)}
	}
	bb, err := BollingerBands(candles, 20)
	require.NoError(t, err)
	assert.Equal(t, "100", bb.Middle.String())
	assert.True(t, bb.Width.IsZero(), "flat prices → zero width")
}

func TestBollingerBands_NotEnoughCandles(t *testing.T) {
	_, err := BollingerBands([]exchange.Candle{{Close: decimal.NewFromInt(100)}}, 20)
	assert.Error(t, err)
}

func TestBollingerBands_KnownValues(t *testing.T) {
	closes := []float64{10, 12, 11, 14, 13}
	candles := make([]exchange.Candle, len(closes))
	for i, v := range closes {
		candles[i] = exchange.Candle{Close: decimal.NewFromFloat(v)}
	}
	bb, err := BollingerBands(candles, 5)
	require.NoError(t, err)
	// SMA = (10+12+11+14+13)/5 = 60/5 = 12
	assert.Equal(t, "12", bb.Middle.String())
	assert.True(t, bb.Upper.GreaterThan(bb.Middle))
	assert.True(t, bb.Lower.LessThan(bb.Middle))
}

func TestATR_SimpleValues(t *testing.T) {
	candles := []exchange.Candle{
		{High: decimal.NewFromInt(110), Low: decimal.NewFromInt(90), Close: decimal.NewFromInt(100)},
		{High: decimal.NewFromInt(115), Low: decimal.NewFromInt(95), Close: decimal.NewFromInt(105)},
		{High: decimal.NewFromInt(120), Low: decimal.NewFromInt(100), Close: decimal.NewFromInt(110)},
	}
	// TR[1] = max(115-95, |115-100|, |95-100|) = max(20,15,5) = 20
	// TR[2] = max(120-100, |120-105|, |100-105|) = max(20,15,5) = 20
	// ATR(2) = 20
	atr, err := ATR(candles, 2)
	require.NoError(t, err)
	assert.Equal(t, "20", atr.String())
}

func TestATR_NotEnoughCandles(t *testing.T) {
	_, err := ATR([]exchange.Candle{{Close: decimal.NewFromInt(100)}}, 2)
	assert.Error(t, err)
}

func TestADX_NotEnoughCandles(t *testing.T) {
	_, err := ADX(makeFlatCandles(5, 100), 14)
	assert.Error(t, err)
}

func TestADX_FlatMarket_LowADX(t *testing.T) {
	// Flat prices → no directional movement → ADX should be near 0.
	candles := makeFlatCandles(100, 100.0)
	adx, err := ADX(candles, 14)
	require.NoError(t, err)
	assert.Less(t, adx, 5.0, "flat market should have near-zero ADX")
}

func TestADX_StrongUptrend_HighADX(t *testing.T) {
	// Prices rise steadily by 1 per candle — strong directional move → high ADX.
	candles := make([]exchange.Candle, 100)
	for i := range candles {
		p := decimal.NewFromFloat(float64(100 + i))
		candles[i] = exchange.Candle{
			Open:  p,
			High:  p.Add(decimal.NewFromFloat(0.5)),
			Low:   p.Sub(decimal.NewFromFloat(0.5)),
			Close: p,
		}
	}
	adx, err := ADX(candles, 14)
	require.NoError(t, err)
	assert.Greater(t, adx, 25.0, "strong uptrend should have ADX > 25")
}

// makeFlatCandles is a helper used by other tests in this package.
func makeFlatCandles(n int, price float64) []exchange.Candle {
	c := make([]exchange.Candle, n)
	p := decimal.NewFromFloat(price)
	for i := range c {
		c[i] = exchange.Candle{
			Open:  p,
			High:  p.Add(decimal.NewFromFloat(0.1)),
			Low:   p.Sub(decimal.NewFromFloat(0.1)),
			Close: p,
		}
	}
	return c
}
