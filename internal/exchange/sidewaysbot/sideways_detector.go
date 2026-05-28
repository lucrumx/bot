package sidewaysbot

import (
	"math"
	"sync"

	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"

	"github.com/lucrumx/bot/internal/config"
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
func (d *SidewaysDetector) Evaluate(symbol string) {
	// Fetch enough candles for both BB calculation and slope check.
	// Slope needs the full kline window; BB needs BBPeriod candles.
	limit := d.cfg.KlineLimit
	if limit < d.cfg.BBPeriod+1 {
		limit = d.cfg.BBPeriod + 1
	}
	candles := d.store.Last(symbol, limit)

	bb, err := BollingerBands(candles, d.cfg.BBPeriod)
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

	// Slope check: compare SMA of first half vs second half of the full window.
	// A trending instrument will have significant drift even if the recent BB is narrow
	// (e.g. price dropped, then stabilised — BB is tight but we're at the bottom of a trend).
	if isSideways && d.cfg.MaxSMASlopePct > 0 && len(candles) >= 4 {
		half := len(candles) / 2
		var sumFirst, sumSecond float64
		for _, c := range candles[:half] {
			v, _ := c.Close.Float64()
			sumFirst += v
		}
		for _, c := range candles[half:] {
			v, _ := c.Close.Float64()
			sumSecond += v
		}
		smaFirst := sumFirst / float64(half)
		smaSecond := sumSecond / float64(len(candles)-half)
		slopePct := math.Abs(smaSecond-smaFirst) / smaFirst * 100
		if slopePct > d.cfg.MaxSMASlopePct {
			isSideways = false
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

	widthPct := bb.Width.Mul(decimal.NewFromInt(100))

	// Compute slope pct for logging (reuse if already computed above, else compute fresh).
	var slopePctLog float64
	if len(candles) >= 4 {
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
		smaF := s1 / float64(half)
		smaS := s2 / float64(len(candles)-half)
		if smaF > 0 {
			slopePctLog = math.Abs(smaS-smaF) / smaF * 100
		}
	}

	switch {
	case isSideways && !prev.IsSideways:
		d.logger.Info().
			Str("symbol", symbol).
			Str("bb_lower", bb.Lower.StringFixed(6)).
			Str("bb_upper", bb.Upper.StringFixed(6)).
			Str("bb_mid", bb.Middle.StringFixed(6)).
			Str("bb_width_pct", widthPct.StringFixed(2)).
			Str("sma_slope_pct", decimal.NewFromFloat(slopePctLog).StringFixed(2)).
			Msg("sidewaysbot: sideways pattern detected")
	case !isSideways && prev.IsSideways:
		d.logger.Info().
			Str("symbol", symbol).
			Str("bb_width_pct", widthPct.StringFixed(2)).
			Str("sma_slope_pct", decimal.NewFromFloat(slopePctLog).StringFixed(2)).
			Msg("sidewaysbot: sideways pattern lost (trend resumed)")
	}
}

// State returns the current sideways state for a symbol.
func (d *SidewaysDetector) State(symbol string) (SidewaysState, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	s, ok := d.states[symbol]
	return s, ok
}
