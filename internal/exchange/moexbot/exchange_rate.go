package moexbot

import "context"

// ExchangeRateProvider is an interface for getting currency exchange rates.
type ExchangeRateProvider interface {
	// GetRate returns the exchange rate from baseCurrency to quoteCurrency.
	// For example, GetRate(ctx, "USD", "RUB") returns how many RUB per 1 USD.
	GetRate(ctx context.Context, baseCurrency, quoteCurrency string) (float64, error)
}
