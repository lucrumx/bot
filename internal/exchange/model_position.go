package exchange

import "github.com/shopspring/decimal"

// Position represents an open perpetual position on the exchange.
type Position struct {
	Symbol     string
	Side       string // "LONG" or "SHORT"
	Size       decimal.Decimal
	EntryPrice decimal.Decimal
}
