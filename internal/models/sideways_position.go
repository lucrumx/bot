package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

const (
	SidewaysPositionStatusOpen          = "OPEN"
	SidewaysPositionStatusClosedTP      = "CLOSED_TP"
	SidewaysPositionStatusClosedSL      = "CLOSED_SL"
	SidewaysPositionStatusClosedUnknown = "CLOSED_UNKNOWN" // close sent but result uncertain — requires manual check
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
