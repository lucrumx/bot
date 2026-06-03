package sidewaysbot

import (
	"math"
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"github.com/lucrumx/bot/internal/exchange"
)

// CandleAggregator aggregates trade ticks into OHLCV candles.
// onClose is called synchronously each time a candle closes.
type CandleAggregator struct {
	mu       sync.Mutex
	interval time.Duration
	current  map[string]*exchange.Candle
	onClose  func(symbol string, candle exchange.Candle)
}

// NewCandleAggregator creates an aggregator with the given candle interval.
func NewCandleAggregator(interval time.Duration, onClose func(string, exchange.Candle)) *CandleAggregator {
	return &CandleAggregator{
		interval: interval,
		current:  make(map[string]*exchange.Candle),
		onClose:  onClose,
	}
}

// Process updates the current candle for the trade's symbol.
// If the trade crosses the interval boundary the current candle is flushed via onClose.
func (a *CandleAggregator) Process(trade exchange.Trade) {
	// Discard malformed ticks: NaN/Inf price panics decimal.NewFromFloat;
	// strconv.ParseFloat accepts "NaN"/"+Inf" without error from WS frames.
	if trade.Price <= 0 || math.IsNaN(trade.Price) || math.IsInf(trade.Price, 0) || trade.Ts <= 0 {
		return
	}
	if trade.Volume < 0 || math.IsNaN(trade.Volume) || math.IsInf(trade.Volume, 0) {
		return
	}
	// Discard ticks with a timestamp far in the future (clock skew / malformed feed).
	// A future-timestamped tick would set cur.StartTime to that future epoch, causing
	// all subsequent legitimate ticks to be rejected as "late" indefinitely.
	if trade.Ts > time.Now().Add(2*a.interval).UnixMilli() {
		return
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	ts := time.UnixMilli(trade.Ts)
	candleStart := ts.Truncate(a.interval)
	price := decimal.NewFromFloat(trade.Price)
	volume := decimal.NewFromFloat(trade.Volume)

	cur, ok := a.current[trade.Symbol]
	// Discard late/out-of-order ticks that belong to an already-closed candle.
	if ok && candleStart.Before(cur.StartTime) {
		return
	}
	if !ok || cur.StartTime.Before(candleStart) {
		if ok {
			a.onClose(trade.Symbol, *cur)
		}
		a.current[trade.Symbol] = &exchange.Candle{
			StartTime: candleStart,
			Open:      price,
			High:      price,
			Low:       price,
			Close:     price,
			Volume:    volume,
		}
		return
	}
	if price.GreaterThan(cur.High) {
		cur.High = price
	}
	if price.LessThan(cur.Low) {
		cur.Low = price
	}
	cur.Close = price
	cur.Volume = cur.Volume.Add(volume)
}
