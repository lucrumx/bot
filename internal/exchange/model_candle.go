package exchange

import (
	"time"

	"github.com/shopspring/decimal"
)

// Candle represents an OHLCV candlestick.
type Candle struct {
	StartTime time.Time
	Open      decimal.Decimal
	High      decimal.Decimal
	Low       decimal.Decimal
	Close     decimal.Decimal
	Volume    decimal.Decimal
}
