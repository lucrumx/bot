package sidewaysbot

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lucrumx/bot/internal/exchange"
)

func TestCandleStore_AppendRespectsLimit(t *testing.T) {
	store := NewCandleStore(5)
	for i := 0; i < 7; i++ {
		store.Append("BTCUSDT", exchange.Candle{Close: decimal.NewFromInt(int64(i))})
	}
	result := store.Last("BTCUSDT", 10)
	assert.Len(t, result, 5, "store should cap at limit")
	assert.Equal(t, "2", result[0].Close.String(), "oldest kept = index 2")
	assert.Equal(t, "6", result[4].Close.String(), "newest = index 6")
}

func TestCandleStore_LastReturnsCorrectWindow(t *testing.T) {
	store := NewCandleStore(10)
	for i := 0; i < 7; i++ {
		store.Append("BTCUSDT", exchange.Candle{Close: decimal.NewFromInt(int64(i))})
	}
	result := store.Last("BTCUSDT", 3)
	require.Len(t, result, 3)
	assert.Equal(t, "4", result[0].Close.String())
	assert.Equal(t, "5", result[1].Close.String())
	assert.Equal(t, "6", result[2].Close.String())
}

func TestCandleStore_SeedReplacesExisting(t *testing.T) {
	store := NewCandleStore(10)
	store.Seed("BTCUSDT", []exchange.Candle{{Close: decimal.NewFromInt(1)}})
	store.Seed("BTCUSDT", []exchange.Candle{{Close: decimal.NewFromInt(99)}})
	result := store.Last("BTCUSDT", 2)
	require.Len(t, result, 1)
	assert.Equal(t, "99", result[0].Close.String())
}

func TestCandleStore_LastEmptySymbol(t *testing.T) {
	store := NewCandleStore(10)
	result := store.Last("UNKNOWN", 5)
	assert.Empty(t, result)
}
