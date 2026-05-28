package moexbot

import (
	"context"
	"fmt"

	"github.com/lucrumx/bot/internal/exchange/client/moex"
)

// MOEXRateProvider implements ExchangeRateProvider using MOEX currency market.
type MOEXRateProvider struct {
	client *moex.APIClient
}

// NewMOEXRateProvider creates a new MOEX-based exchange rate provider.
func NewMOEXRateProvider(client *moex.APIClient) *MOEXRateProvider {
	return &MOEXRateProvider{
		client: client,
	}
}

// GetRate returns the exchange rate from baseCurrency to quoteCurrency.
// Currently, supports USD/RUB only.
func (p *MOEXRateProvider) GetRate(ctx context.Context, baseCurrency, quoteCurrency string) (float64, error) {
	// Currently, only USD/RUB is supported
	if baseCurrency == "USD" && quoteCurrency == "RUB" {
		rate, err := p.client.GetUSDRUBRate(ctx)
		if err != nil {
			return 0, fmt.Errorf("failed to get USD/RUB rate: %w", err)
		}
		return rate, nil
	}

	// For inverse rate (RUB to USD)
	if baseCurrency == "RUB" && quoteCurrency == "USD" {
		rate, err := p.client.GetUSDRUBRate(ctx)
		if err != nil {
			return 0, fmt.Errorf("failed to get USD/RUB rate: %w", err)
		}
		if rate == 0 {
			return 0, fmt.Errorf("RUB/USD rate is zero")
		}
		return 1.0 / rate, nil
	}

	return 0, fmt.Errorf("unsupported currency pair: %s/%s (only USD/RUB is supported)", baseCurrency, quoteCurrency)
}
