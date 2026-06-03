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

// ADX computes the Average Directional Index (Wilder's smoothing) over all provided candles.
// ADX measures trend strength regardless of direction: low values (~<20) = ranging/sideways,
// high values (>25-30) = trending.
// Requires len(candles) >= 2*period+1.
func ADX(candles []exchange.Candle, period int) (float64, error) {
	if period <= 0 {
		return 0, fmt.Errorf("ADX: period must be > 0, got %d", period)
	}
	need := 2*period + 1
	if len(candles) < need {
		return 0, fmt.Errorf("ADX: need %d candles, got %d", need, len(candles))
	}

	n := len(candles)
	tr := make([]float64, n)
	plusDM := make([]float64, n)
	minusDM := make([]float64, n)

	for i := 1; i < n; i++ {
		h, _ := candles[i].High.Float64()
		l, _ := candles[i].Low.Float64()
		prevH, _ := candles[i-1].High.Float64()
		prevL, _ := candles[i-1].Low.Float64()
		prevC, _ := candles[i-1].Close.Float64()

		tr[i] = math.Max(h-l, math.Max(math.Abs(h-prevC), math.Abs(l-prevC)))

		upMove := h - prevH
		downMove := prevL - l
		if upMove > downMove && upMove > 0 {
			plusDM[i] = upMove
		}
		if downMove > upMove && downMove > 0 {
			minusDM[i] = downMove
		}
	}

	// Wilder's initial sums over the first `period` TR/DM values (indices 1..period).
	var smoothTR, smoothPlus, smoothMinus float64
	for i := 1; i <= period; i++ {
		smoothTR += tr[i]
		smoothPlus += plusDM[i]
		smoothMinus += minusDM[i]
	}

	// Compute DX for each subsequent candle; accumulate all DX values.
	dx := make([]float64, 0, n-period-1)
	for i := period + 1; i < n; i++ {
		smoothTR = smoothTR - smoothTR/float64(period) + tr[i]
		smoothPlus = smoothPlus - smoothPlus/float64(period) + plusDM[i]
		smoothMinus = smoothMinus - smoothMinus/float64(period) + minusDM[i]

		var d float64
		if smoothTR > 0 {
			pdi := 100 * smoothPlus / smoothTR
			mdi := 100 * smoothMinus / smoothTR
			if s := pdi + mdi; s > 0 {
				d = 100 * math.Abs(pdi-mdi) / s
			}
		}
		dx = append(dx, d)
	}

	if len(dx) < period {
		return 0, fmt.Errorf("ADX: not enough DX values after smoothing")
	}

	// Initial ADX = average of first `period` DX values.
	adx := 0.0
	for _, v := range dx[:period] {
		adx += v
	}
	adx /= float64(period)

	// Continue Wilder's smoothing for remaining DX values to warm up the estimate.
	for _, v := range dx[period:] {
		adx = (adx*float64(period-1) + v) / float64(period)
	}

	if math.IsNaN(adx) || math.IsInf(adx, 0) {
		return 0, fmt.Errorf("ADX: result is NaN/Inf — malformed price data")
	}
	return adx, nil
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
