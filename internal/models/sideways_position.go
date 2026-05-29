package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

const (
	// SidewaysPositionStatusOpen represents the status of a position that is currently open in the trading system.
	SidewaysPositionStatusOpen = "OPEN"
	// SidewaysPositionStatusClosedTP represents a position closed with a take-profit trigger in the trading system.
	SidewaysPositionStatusClosedTP = "CLOSED_TP"
	// SidewaysPositionStatusClosedSL represents a position that was closed due to a stop-loss trigger in the trading system.
	SidewaysPositionStatusClosedSL = "CLOSED_SL"
	// SidewaysPositionStatusClosedUnknown close sent but result uncertain — requires manual check
	SidewaysPositionStatusClosedUnknown = "CLOSED_UNKNOWN"
)

// SidewaysPosition records a single range-trade lifecycle.
type SidewaysPosition struct {
	ID           uuid.UUID       `gorm:"type:uuid;primary_key;default:uuidv7()"`
	Symbol       string          `gorm:"type:text;not null"`
	Side         string          `gorm:"type:text;not null"`
	EntryPrice   decimal.Decimal `gorm:"type:decimal(28,12);not null"`
	ClosePrice   decimal.Decimal `gorm:"type:decimal(28,12)"`
	Quantity     decimal.Decimal `gorm:"type:decimal(28,12);not null"`
	TakeProfit   decimal.Decimal `gorm:"type:decimal(28,12);not null"`
	StopLoss     decimal.Decimal `gorm:"type:decimal(28,12);not null"`
	Status       string          `gorm:"type:text;not null;default:'OPEN'"`
	OpenOrderID  uuid.UUID       `gorm:"type:uuid"`
	CloseOrderID uuid.UUID       `gorm:"type:uuid"`
	CreatedAt    time.Time       `gorm:"type:timestamptz;default:now()"`
	UpdatedAt    time.Time       `gorm:"type:timestamptz"`
}
