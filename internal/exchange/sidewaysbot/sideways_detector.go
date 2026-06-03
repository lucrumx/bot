package sidewaysbot

import (
	"math"
	"sync"

	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"

	"github.com/lucrumx/bot/internal/config"
	"github.com/lucrumx/bot/internal/exchange"
)

// SidewaysDetector evaluates sideways state from the CandleStore on each closed candle.
type SidewaysDetector struct {
	mu     sync.RWMutex
	states map[string]SidewaysState
	cfg    config.SidewaysBotConfig
	store  *CandleStore
	logger zerolog.Logger
}

// NewSidewaysDetector creates a detector that reads from store.
func NewSidewaysDetector(cfg config.SidewaysBotConfig, store *CandleStore, logger zerolog.Logger) *SidewaysDetector {
	return &SidewaysDetector{
		states: make(map[string]SidewaysState),
		cfg:    cfg,
		store:  store,
		logger: logger,
	}
}

// Evaluate recalculates the sideways state for symbol. Call after appending a closed candle.
// BB period = KlineLimit so the full loaded window is used — a trend over the entire window
// produces wide bands regardless of candle interval (5m, 15m, 60m).
func (d *SidewaysDetector) Evaluate(symbol string) {
	period := d.cfg.KlineLimit
	candles := d.store.Last(symbol, period)

	// Require the full window before evaluating — avoid false sideways on small samples.
	if len(candles) < period {
		d.mu.Lock()
		d.states[symbol] = SidewaysState{IsSideways: false}
		d.mu.Unlock()
		return
	}

	bb, err := BollingerBands(candles, len(candles))
	if err != nil {
		d.logger.Warn().Err(err).Str("symbol", symbol).Msg("sidewaysbot: BB calculation failed — skipping symbol")
		d.mu.Lock()
		d.states[symbol] = SidewaysState{IsSideways: false}
		d.mu.Unlock()
		return
	}

	widthF, _ := bb.Width.Float64()
	isSideways := widthF <= d.cfg.BBWidthThreshold

	// Extra slope check: compare SMA of first vs second half of the window.
	// Guards against edge cases where a slow drift still produces a narrow BB
	// (e.g. very gradual monotonic move). With a full-window BB this rarely triggers,
	// but keeps filtering robust.
	slopePct := smaSlopePct(candles)
	if math.IsNaN(slopePct) || math.IsInf(slopePct, 0) {
		slopePct = 0
	}
	if isSideways && d.cfg.MaxSMASlopePct > 0 && slopePct > d.cfg.MaxSMASlopePct {
		isSideways = false
	}

	// ADX confirmation: trend-strength filter independent of BB geometry.
	// ADX < threshold → weak/no trend → sideways confirmed.
	// ADX ≥ threshold → trending market → suppress signal even if BB looks narrow.
	if isSideways && d.cfg.ADXPeriod > 0 {
		adxVal, err := ADX(candles, d.cfg.ADXPeriod)
		if err != nil {
			d.logger.Warn().Err(err).Str("symbol", symbol).Msg("sidewaysbot: ADX calculation failed — skipping ADX filter")
		} else if adxVal >= d.cfg.ADXThreshold {
			isSideways = false
			/*d.logger.Info().
			Str("symbol", symbol).
			Str("adx", decimal.NewFromFloat(adxVal).StringFixed(2)).
			Float64("threshold", d.cfg.ADXThreshold).
			Msg("📈 ADX above threshold — trending market, suppressing sideways signal")
			*/
		}
	}

	if isSideways && d.cfg.BreakoutLookback > 0 {
		buf := decimal.NewFromFloat(d.cfg.BreakoutThresholdPct / 100)
		one := decimal.NewFromInt(1)
		upperLimit := bb.Upper.Mul(one.Add(buf))
		// When LowerBB <= 0, multiplying by (1-buf) gives a non-positive lowerLimit.
		// Any real candle Low (always positive) would be above it, silently disabling
		// the lower wick check. Fall back to the raw LowerBB in that case.
		var lowerLimit decimal.Decimal
		if bb.Lower.IsPositive() {
			lowerLimit = bb.Lower.Mul(one.Sub(buf))
		} else {
			lowerLimit = bb.Lower
		}
		recent := d.store.Last(symbol, d.cfg.BreakoutLookback)

		// Guard 1: wick breakout — catches spikes that went visibly outside the bands.
		for _, c := range recent {
			if c.High.GreaterThan(upperLimit) || c.Low.LessThan(lowerLimit) {
				isSideways = false
				/*d.logger.Info().
				Str("symbol", symbol).
				Str("candle_high", c.High.StringFixed(6)).
				Str("candle_low", c.Low.StringFixed(6)).
				Str("bb_upper_limit", upperLimit.StringFixed(6)).
				Str("bb_lower_limit", lowerLimit.StringFixed(6)).
				Msg("🚧 recent wick breakout — suppressing sideways signal")
				*/
				break
			}
		}

		// Guard 2: short-term slope — catches gradual directional moves toward a band
		// that don't produce a single large wick (e.g. slow drift down to LowerBB).
		// Uses the same lookback window; threshold is MaxSMASlopePct applied to the
		// short window instead of the full BB window.
		if isSideways && d.cfg.ShortTermSlopePct > 0 && len(recent) >= 4 {
			shortSlope := smaSlopePct(recent)
			if math.IsNaN(shortSlope) || math.IsInf(shortSlope, 0) {
				shortSlope = 0
			}
			if shortSlope > d.cfg.ShortTermSlopePct {
				isSideways = false
				/*d.logger.Info().
				Str("symbol", symbol).
				Str("short_slope_pct", decimal.NewFromFloat(shortSlope).StringFixed(2)).
				Float64("threshold", d.cfg.ShortTermSlopePct).
				Int("lookback", len(recent)).
				Msg("🚧 short-term slope too steep — suppressing sideways signal")
				*/
			}
		}
	}

	d.mu.Lock()
	prev := d.states[symbol]
	d.states[symbol] = SidewaysState{
		IsSideways: isSideways,
		UpperBB:    bb.Upper,
		LowerBB:    bb.Lower,
		MidBB:      bb.Middle,
	}
	d.mu.Unlock()

	if isSideways && !prev.IsSideways {
		widthPct := bb.Width.Mul(decimal.NewFromInt(100))
		d.logger.Info().
			Str("symbol", symbol).
			Str("bb_lower", bb.Lower.StringFixed(6)).
			Str("bb_upper", bb.Upper.StringFixed(6)).
			Str("bb_mid", bb.Middle.StringFixed(6)).
			Str("bb_width_pct", widthPct.StringFixed(2)).
			Str("sma_slope_pct", decimal.NewFromFloat(slopePct).StringFixed(2)).
			Int("candles", len(candles)).
			Msg("📊 sideways pattern detected")
	}
}

// smaSlopePct returns the absolute drift (%) between the SMA of the first and second halves.
func smaSlopePct(candles []exchange.Candle) float64 {
	if len(candles) < 4 {
		return 0
	}
	half := len(candles) / 2
	var s1, s2 float64
	for _, c := range candles[:half] {
		v, _ := c.Close.Float64()
		s1 += v
	}
	// Use the same window size (half) for both halves so the two averages are
	// computed over equal-length samples. For odd-length slices the middle candle
	// is excluded; this keeps the comparison symmetric and avoids noise bias.
	for _, c := range candles[len(candles)-half:] {
		v, _ := c.Close.Float64()
		s2 += v
	}
	smaFirst := s1 / float64(half)
	smaSecond := s2 / float64(half)
	if smaFirst == 0 {
		return 0
	}
	return math.Abs(smaSecond-smaFirst) / smaFirst * 100
}

// State returns the current sideways state for a symbol.
func (d *SidewaysDetector) State(symbol string) (SidewaysState, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	s, ok := d.states[symbol]
	return s, ok
}
