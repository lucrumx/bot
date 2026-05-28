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
		prev := d.states[symbol]
		d.states[symbol] = SidewaysState{IsSideways: false}
		d.mu.Unlock()
		if prev.IsSideways {
			d.logger.Info().Str("symbol", symbol).Msg("sidewaysbot: sideways pattern lost (not enough candles)")
		}
		return
	}

	bb, err := BollingerBands(candles, len(candles))
	if err != nil {
		d.mu.Lock()
		prev := d.states[symbol]
		d.states[symbol] = SidewaysState{IsSideways: false}
		d.mu.Unlock()
		if prev.IsSideways {
			d.logger.Info().Str("symbol", symbol).Msg("sidewaysbot: sideways pattern lost (not enough candles)")
		}
		return
	}

	widthF, _ := bb.Width.Float64()
	isSideways := widthF <= d.cfg.BBWidthThreshold

	// Extra slope check: compare SMA of first vs second half of the window.
	// Guards against edge cases where a slow drift still produces a narrow BB
	// (e.g. very gradual monotonic move). With a full-window BB this rarely triggers,
	// but keeps filtering robust.
	slopePct := smaSlopePct(candles)
	if isSideways && d.cfg.MaxSMASlopePct > 0 && slopePct > d.cfg.MaxSMASlopePct {
		isSideways = false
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

	widthPct := bb.Width.Mul(decimal.NewFromInt(100))

	switch {
	case isSideways && !prev.IsSideways:
		d.logger.Info().
			Str("symbol", symbol).
			Str("bb_lower", bb.Lower.StringFixed(6)).
			Str("bb_upper", bb.Upper.StringFixed(6)).
			Str("bb_mid", bb.Middle.StringFixed(6)).
			Str("bb_width_pct", widthPct.StringFixed(2)).
			Str("sma_slope_pct", decimal.NewFromFloat(slopePct).StringFixed(2)).
			Int("candles", len(candles)).
			Msg("sidewaysbot: sideways pattern detected")
	case !isSideways && prev.IsSideways:
		d.logger.Info().
			Str("symbol", symbol).
			Str("bb_width_pct", widthPct.StringFixed(2)).
			Str("sma_slope_pct", decimal.NewFromFloat(slopePct).StringFixed(2)).
			Msg("sidewaysbot: sideways pattern lost (trend resumed)")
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
	for _, c := range candles[half:] {
		v, _ := c.Close.Float64()
		s2 += v
	}
	smaFirst := s1 / float64(half)
	smaSecond := s2 / float64(len(candles)-half)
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
