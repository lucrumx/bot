package sidewaysbot

import (
	"fmt"
	"math"

	"github.com/shopspring/decimal"

	"github.com/lucrumx/bot/internal/exchange"
)

// BollingerBandsResult holds computed BB values.
type BollingerBandsResult struct {
	Upper  decimal.Decimal
	Middle decimal.Decimal
	Lower  decimal.Decimal
	Width  decimal.Decimal // (Upper - Lower) / Middle
}

// BollingerBands computes Bollinger Bands using the last `period` closes from candles.
// Requires len(candles) >= period.
func BollingerBands(candles []exchange.Candle, period int) (BollingerBandsResult, error) {
	if period <= 0 {
		return BollingerBandsResult{}, fmt.Errorf("BollingerBands: period must be > 0, got %d", period)
	}
	if len(candles) < period {
		return BollingerBandsResult{}, fmt.Errorf("BollingerBands: need %d candles, got %d", period, len(candles))
	}
	slice := candles[len(candles)-period:]

	sum := decimal.Zero
	for _, c := range slice {
		sum = sum.Add(c.Close)
	}
	sma := sum.Div(decimal.NewFromInt(int64(period)))

	smaF, _ := sma.Float64()
	var variance float64
	for _, c := range slice {
		v, _ := c.Close.Float64()
		d := v - smaF
		variance += d * d
	}
	variance /= float64(period)
	sqrtVar := math.Sqrt(variance)
	if math.IsNaN(sqrtVar) || math.IsInf(sqrtVar, 0) {
		return BollingerBandsResult{}, fmt.Errorf("BollingerBands: invalid stddev (%v) — malformed price data", sqrtVar)
	}
	stddev := decimal.NewFromFloat(sqrtVar)

	two := decimal.NewFromInt(2)
	upper := sma.Add(two.Mul(stddev))
	lower := sma.Sub(two.Mul(stddev))

	if !sma.IsPositive() {
		return BollingerBandsResult{}, fmt.Errorf("BollingerBands: SMA is non-positive (%s) — likely malformed price data", sma)
	}
	width := upper.Sub(lower).Div(sma)
	return BollingerBandsResult{Upper: upper, Middle: sma, Lower: lower, Width: width}, nil
}

// ATR computes the Simple ATR over the last `period` candles.
// Requires len(candles) >= period+1 (needs previous close for first TR).
func ATR(candles []exchange.Candle, period int) (decimal.Decimal, error) {
	if period <= 0 {
		return decimal.Zero, fmt.Errorf("ATR: period must be > 0, got %d", period)
	}
	if len(candles) < period+1 {
		return decimal.Zero, fmt.Errorf("ATR: need %d candles, got %d", period+1, len(candles))
	}
	slice := candles[len(candles)-period-1:]

	sum := decimal.Zero
	for i := 1; i <= period; i++ {
		cur := slice[i]
		prev := slice[i-1]
		hl := cur.High.Sub(cur.Low)
		hc := cur.High.Sub(prev.Close).Abs()
		lc := cur.Low.Sub(prev.Close).Abs()
		tr := hl
		if hc.GreaterThan(tr) {
			tr = hc
		}
		if lc.GreaterThan(tr) {
			tr = lc
		}
		sum = sum.Add(tr)
	}
	return sum.Div(decimal.NewFromInt(int64(period))), nil
}
