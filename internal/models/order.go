package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// OrderSide represents the side of an order, either buy or sell, typically used in trading operations.
type OrderSide string

const (
	// OrderSideBuy represents the buy side of an order.
	OrderSideBuy OrderSide = "BUY"
	// OrderSideSell represents the sell side of an order.
	OrderSideSell OrderSide = "SELL"
)

// OrderType represents the type of order, either limit or market
type OrderType string

const (
	// OrderTypeLimit represents a limit order.
	OrderTypeLimit OrderType = "LIMIT"
	// OrderTypeMarket represents a market order.
	OrderTypeMarket OrderType = "MARKET"
)

// OrderStatus represents the status of an order, such as "NEW", "PARTIALLY_FILLED", "FILLED", etc.
type OrderStatus string

const (

	// OrderStatusNew represents an order status indicating that the order has been newly created and not yet processed.
	OrderStatusNew OrderStatus = "NEW"
	// OrderStatusPartiallyFilled represents an order status indicating that the order has been partially filled.
	OrderStatusPartiallyFilled OrderStatus = "PARTIALLY_FILLED"
	// OrderStatusFilled represents an order status indicating that the order has been fully filled (executed).
	OrderStatusFilled OrderStatus = "FILLED"
	// OrderStatusCanceled represents an order status indicating that the order has been canceled.
	OrderStatusCanceled OrderStatus = "CANCELED"
	// OrderStatusPending represents an order status indicating that the order is pending (not yet processed).
	OrderStatusPending OrderStatus = "PENDING"
	// OrderStatusRejected represents an order status indicating that the order has been rejected.
	OrderStatusRejected OrderStatus = "REJECTED"
	// OrderStatusExpired represents an order status indicating that the order has expired.
	OrderStatusExpired OrderStatus = "EXPIRED"
)

// TimeInForce represents how long a limit order remains active before it is executed or expires.
type TimeInForce string

const (
	// TimeInForceGTC — Good Till Cancelled. Order stays on the book until filled or cancelled.
	TimeInForceGTC TimeInForce = "GTC"
	// TimeInForceIOC — Immediate Or Cancel. Fills as much as possible immediately, cancels remainder.
	TimeInForceIOC TimeInForce = "IOC"
	// TimeInForceFOK — Fill Or Kill. Fills entirely immediately or cancels the whole order.
	TimeInForceFOK TimeInForce = "FOK"
	// TimeInForcePostOnly — only adds liquidity (rejects if would match immediately as taker).
	TimeInForcePostOnly TimeInForce = "POST_ONLY"
)

// OrderMarket represents the market type of an order, either spot or linear.
type OrderMarket string

const (
	// OrderMarketSpot represents a spot market type for an order.
	OrderMarketSpot OrderMarket = "SPOT"
	// OrderMarketLinear represents a linear (perpetual futures) market type for an order.
	OrderMarketLinear OrderMarket = "LINEAR"
)

// Order represents an order placed on an exchange.
type Order struct {
	ID               uuid.UUID       `gorm:"type:uuid;primary_key;default:uuidv7()"`
	ExchangeOrderID  string          `gorm:"type:text;"` // Exchange assigned order id
	ExchangeName     string          `gorm:"type:text;not null"`
	Status           OrderStatus     `gorm:"type:text;not null;default:'PENDING'"`
	Symbol           string          `gorm:"type:text;not null"`
	Market           OrderMarket     `gorm:"type:text;not null"`
	Side             OrderSide       `gorm:"type:text;not null"`
	Type             OrderType       `gorm:"type:text;not null"`
	TimeInForce      TimeInForce     `gorm:"type:text;"`           // Only for limit orders
	Price            decimal.Decimal `gorm:"type:decimal(28,12);"` // Price for limit order
	Quantity         decimal.Decimal `gorm:"type:decimal(28,12);not null"`
	TakeProfit       decimal.Decimal `gorm:"-"`                    // set on exchange via TP/SL order; not persisted
	StopLoss         decimal.Decimal `gorm:"-"`                    // set on exchange via TP/SL order; not persisted
	AvgPrice         decimal.Decimal `gorm:"type:decimal(28,12);"` // Average price of the market order
	ExecutedQuantity decimal.Decimal `gorm:"type:decimal(28,12);"` // executed quantity for limit order
	Commission       decimal.Decimal `gorm:"type:decimal(28,12);"` // commission for the order
	HasErrors        bool            `gorm:"type:boolean;default:false"`
	RawResponse      string          `gorm:"type:text;"`
	Fees             decimal.Decimal `gorm:"type:numeric(38,18);"`
	Profit           decimal.Decimal `gorm:"type:numeric(38,18);"`
	CreatedAt        time.Time       `gorm:"type:timestamptz;default:now()"`
	UpdatedAt        time.Time       `gorm:"type:timestamptz;"`
}
