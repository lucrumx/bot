package moex

import (
	"context"
	"fmt"
	"net/url"
)

// ExchangeRate represents a currency exchange rate from MOEX.
type ExchangeRate struct {
	From string
	To   string
	Rate float64
}

// GetUSDRUBRate retrieves the current USD/RUB exchange rate from MOEX.
// Returns the rate as RUB per 1 USD.
func (c *APIClient) GetUSDRUBRate(ctx context.Context) (float64, error) {
	// MOEX currency market: engines/currency/markets/selt/securities/USD000UTSTOM
	// USD000UTSTOM is the "TOD" (today) USD/RUB pair on MOEX currency market
	path := "/engines/currency/markets/selt/securities/USD000UTSTOM"
	q := url.Values{}
	q.Set("iss.only", "marketdata")

	data, err := c.get(ctx, path, q)
	if err != nil {
		return 0, fmt.Errorf("failed to get USD/RUB rate: %w", err)
	}

	marketDataBlock, ok := (*data)["marketdata"]
	if !ok {
		return 0, fmt.Errorf("marketdata block not found")
	}

	if len(marketDataBlock.Data) == 0 {
		return 0, fmt.Errorf("no data for USD/RUB")
	}

	// Parse columns to find indices
	columns := marketDataBlock.Columns
	var lastIdx, boardIdx int = -1, -1
	for i, col := range columns {
		if col == "LAST" {
			lastIdx = i
		}
		if col == "BOARDID" {
			boardIdx = i
		}
	}

	if lastIdx == -1 {
		return 0, fmt.Errorf("LAST column not found")
	}

	// Look for CETS board (main currency trading board) with non-null LAST price
	for _, row := range marketDataBlock.Data {
		if len(row) <= lastIdx {
			continue
		}

		// Check if this is CETS board
		if boardIdx != -1 && boardIdx < len(row) {
			if boardID, ok := row[boardIdx].(string); ok && boardID == "CETS" {
				// Try to get LAST price
				if val, ok := row[lastIdx].(float64); ok && val > 0 {
					return val, nil
				}
			}
		}
	}

	// Fallback: try any row with non-null LAST price
	for _, row := range marketDataBlock.Data {
		if len(row) > lastIdx {
			if val, ok := row[lastIdx].(float64); ok && val > 0 {
				return val, nil
			}
		}
	}

	return 0, fmt.Errorf("no valid LAST price found in USD/RUB data")
}
