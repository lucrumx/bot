package sidewaysbot

import (
	"sync"

	"github.com/lucrumx/bot/internal/exchange"
)

// CandleStore is a thread-safe rolling window of candles per symbol.
type CandleStore struct {
	mu    sync.RWMutex
	data  map[string][]exchange.Candle
	limit int
}

// NewCandleStore creates a store that keeps the last `limit` candles per symbol.
func NewCandleStore(limit int) *CandleStore {
	return &CandleStore{data: make(map[string][]exchange.Candle), limit: limit}
}

// Seed initialises candle history for a symbol, replacing any existing data.
func (s *CandleStore) Seed(symbol string, candles []exchange.Candle) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(candles) > s.limit {
		candles = candles[len(candles)-s.limit:]
	}
	dst := make([]exchange.Candle, len(candles))
	copy(dst, candles)
	s.data[symbol] = dst
}

// Append adds a closed candle, pruning the oldest if the window is full.
func (s *CandleStore) Append(symbol string, candle exchange.Candle) {
	s.mu.Lock()
	defer s.mu.Unlock()
	candles := append(s.data[symbol], candle)
	if len(candles) > s.limit {
		candles = candles[len(candles)-s.limit:]
	}
	s.data[symbol] = candles
}

// Last returns up to n most recent candles for a symbol (copy, safe to mutate).
func (s *CandleStore) Last(symbol string, n int) []exchange.Candle {
	s.mu.RLock()
	defer s.mu.RUnlock()
	all := s.data[symbol]
	if len(all) == 0 {
		return nil
	}
	start := len(all) - n
	if start < 0 {
		start = 0
	}
	dst := make([]exchange.Candle, len(all)-start)
	copy(dst, all[start:])
	return dst
}
