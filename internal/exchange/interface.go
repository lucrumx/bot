// Package exchange provides an interface for interacting with various cryptocurrency exchanges.
package exchange

import (
	"context"

	"github.com/google/uuid"

	"github.com/lucrumx/bot/internal/models"
)

// Category represents the type of trading instruments available on an exchange.
type Category string

const (

	// CategorySpot represents the category for spot trading instruments on an ByBit exchange.
	CategorySpot Category = "spot"
	// CategoryLinear represents the category for linear trading instruments on an ByBit exchange.
	CategoryLinear Category = "linear"
)

// Provider represents an exchange provider (ByBit, Binance, BingX, and etc.).
//
//mockery:generate: true
type Provider interface {
	GetExchangeName() string
	GetTickers(ctx context.Context, symbols []string, category Category) ([]Ticker, error)
	GetInstruments(ctx context.Context) (map[string]Instrument, error)
	SubscribeTrades(ctx context.Context, symbols []string, category Category) (<-chan Trade, error)
	CreateOrder(ctx context.Context, order *models.Order) error
	CloseOrder(ctx context.Context, order *models.Order) error
	CancelOrder(ctx context.Context, orderID uuid.UUID, exchangeOrderID string, symbol string) error
	GetBalances(ctx context.Context) ([]models.Balance, error)
	SetLeverage(ctx context.Context, symbol string, leverage int64) error
	GetOrder(ctx context.Context, orderID uuid.UUID, exchangeOrderID string, symbol string) (ExchangeOrder, error)
	GetPositions(ctx context.Context, category Category) ([]Position, error)
	//
	SubscribeExecutions(ctx context.Context) (<-chan OrderExecutionEvent, error)
}
