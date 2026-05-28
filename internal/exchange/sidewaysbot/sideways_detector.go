package sidewaysbot

import (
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
	candles := d.store.Last(symbol, d.cfg.BBPeriod+1)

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
			Msg("sidewaysbot: sideways pattern detected")
	case !isSideways && prev.IsSideways:
		d.logger.Info().
			Str("symbol", symbol).
			Str("bb_width_pct", widthPct.StringFixed(2)).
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
