package sidewaysbot

import (
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/lucrumx/bot/internal/models"
)

// SidewaysState is the current sideways-detection result for a symbol.
type SidewaysState struct {
	IsSideways bool
	UpperBB    decimal.Decimal
	LowerBB    decimal.Decimal
	MidBB      decimal.Decimal
}

// Signal is a trading entry opportunity emitted by the detector.
type Signal struct {
	Symbol     string
	Side       string // "LONG" or "SHORT"
	EntryPrice decimal.Decimal
	TP         decimal.Decimal
	SL         decimal.Decimal
}

// ActivePosition holds in-memory runtime state for an open position.
type ActivePosition struct {
	Symbol     string
	Side       string           // "LONG" or "SHORT"
	OrderSide  models.OrderSide // original entry order side (for CloseOrder)
	TP         decimal.Decimal
	SL         decimal.Decimal
	Quantity   decimal.Decimal
	DBRecordID uuid.UUID
}
