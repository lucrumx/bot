package sidewaysbot

import (
	"sync"

	"github.com/lucrumx/bot/internal/config"
)

// SidewaysDetector evaluates sideways state from the CandleStore on each closed candle.
type SidewaysDetector struct {
	mu     sync.RWMutex
	states map[string]SidewaysState
	cfg    config.SidewaysBotConfig
	store  *CandleStore
}

// NewSidewaysDetector creates a detector that reads from store.
func NewSidewaysDetector(cfg config.SidewaysBotConfig, store *CandleStore) *SidewaysDetector {
	return &SidewaysDetector{
		states: make(map[string]SidewaysState),
		cfg:    cfg,
		store:  store,
	}
}

// Evaluate recalculates the sideways state for symbol. Call after appending a closed candle.
func (d *SidewaysDetector) Evaluate(symbol string) {
	candles := d.store.Last(symbol, d.cfg.BBPeriod+1)

	bb, err := BollingerBands(candles, d.cfg.BBPeriod)
	if err != nil {
		d.mu.Lock()
		d.states[symbol] = SidewaysState{IsSideways: false}
		d.mu.Unlock()
		return
	}

	widthF, _ := bb.Width.Float64()
	isSideways := widthF <= d.cfg.BBWidthThreshold

	d.mu.Lock()
	d.states[symbol] = SidewaysState{
		IsSideways: isSideways,
		UpperBB:    bb.Upper,
		LowerBB:    bb.Lower,
		MidBB:      bb.Middle,
	}
	d.mu.Unlock()
}

// State returns the current sideways state for a symbol.
func (d *SidewaysDetector) State(symbol string) (SidewaysState, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	s, ok := d.states[symbol]
	return s, ok
}
