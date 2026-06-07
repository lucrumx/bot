package finam

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
)

// Quote holds the latest market data for an instrument.
type Quote struct {
	LastPrice float64
}

// GetLatestQuote returns the latest quote for the given symbol (e.g. "GDM6@RTSX").
func (c *APIClient) GetLatestQuote(ctx context.Context, symbol string) (*Quote, error) {
	path := "/v1/instruments/" + url.PathEscape(symbol) + "/quotes/latest"

	resp, err := c.get(ctx, path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("unexpected status %s for %s", resp.Status, symbol)
	}

	var result struct {
		Quote struct {
			Last struct {
				Value string `json:"value"`
			} `json:"last"`
		} `json:"quote"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode quote response: %w", err)
	}

	price, err := strconv.ParseFloat(result.Quote.Last.Value, 64)
	if err != nil || price == 0 {
		return nil, fmt.Errorf("no last price for %s (value=%q)", symbol, result.Quote.Last.Value)
	}

	return &Quote{LastPrice: price}, nil
}
