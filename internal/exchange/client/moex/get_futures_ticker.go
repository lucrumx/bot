package moex

import (
	"context"
	"fmt"
	"net/url"
)

// FuturesTicker represents futures market data from MOEX.
type FuturesTicker struct {
	SecurityID  string
	LastPrice   float64
	Bid         float64
	Offer       float64
	SettlePrice float64
}

// GetFuturesTicker retrieves market data for a specific futures contract.
// Example: GetFuturesTicker("GDZ4") for Gold December 2024
func (c *APIClient) GetFuturesTicker(ctx context.Context, securityID string) (*FuturesTicker, error) {
	path := fmt.Sprintf("/engines/futures/markets/forts/securities/%s", securityID)
	q := url.Values{}
	q.Set("iss.only", "marketdata")

	data, err := c.get(ctx, path, q)
	if err != nil {
		return nil, err
	}

	marketDataBlock, ok := (*data)["marketdata"]
	if !ok {
		return nil, fmt.Errorf("marketdata block not found")
	}

	if len(marketDataBlock.Data) == 0 {
		return nil, fmt.Errorf("no data for security %s", securityID)
	}

	// Parse columns and data
	columns := marketDataBlock.Columns
	row := marketDataBlock.Data[0]

	ticker := &FuturesTicker{
		SecurityID: securityID,
	}

	for i, col := range columns {
		if i >= len(row) {
			continue
		}

		switch col {
		case "LAST":
			if val, ok := row[i].(float64); ok {
				ticker.LastPrice = val
			}
		case "BID":
			if val, ok := row[i].(float64); ok {
				ticker.Bid = val
			}
		case "OFFER":
			if val, ok := row[i].(float64); ok {
				ticker.Offer = val
			}
		case "SETTLEPRICE":
			if val, ok := row[i].(float64); ok {
				ticker.SettlePrice = val
			}
		}
	}

	return ticker, nil
}

// GetAllFuturesTickers retrieves market data for all futures contracts.
func (c *APIClient) GetAllFuturesTickers(ctx context.Context) ([]FuturesTicker, error) {
	path := "/engines/futures/markets/forts/securities"
	q := url.Values{}
	q.Set("iss.only", "marketdata")

	data, err := c.get(ctx, path, q)
	if err != nil {
		return nil, err
	}

	marketDataBlock, ok := (*data)["marketdata"]
	if !ok {
		return nil, fmt.Errorf("marketdata block not found")
	}

	var tickers []FuturesTicker
	columns := marketDataBlock.Columns

	// Find column indices
	var secIDIdx, lastIdx, bidIdx, offerIdx, settleIdx int = -1, -1, -1, -1, -1
	for i, col := range columns {
		switch col {
		case "SECID":
			secIDIdx = i
		case "LAST":
			lastIdx = i
		case "BID":
			bidIdx = i
		case "OFFER":
			offerIdx = i
		case "SETTLEPRICE":
			settleIdx = i
		}
	}

	for _, row := range marketDataBlock.Data {
		if secIDIdx == -1 || secIDIdx >= len(row) {
			continue
		}

		secID, ok := row[secIDIdx].(string)
		if !ok {
			continue
		}

		ticker := FuturesTicker{
			SecurityID: secID,
		}

		if lastIdx != -1 && lastIdx < len(row) {
			if val, ok := row[lastIdx].(float64); ok {
				ticker.LastPrice = val
			}
		}
		if bidIdx != -1 && bidIdx < len(row) {
			if val, ok := row[bidIdx].(float64); ok {
				ticker.Bid = val
			}
		}
		if offerIdx != -1 && offerIdx < len(row) {
			if val, ok := row[offerIdx].(float64); ok {
				ticker.Offer = val
			}
		}
		if settleIdx != -1 && settleIdx < len(row) {
			if val, ok := row[settleIdx].(float64); ok {
				ticker.SettlePrice = val
			}
		}

		tickers = append(tickers, ticker)
	}

	return tickers, nil
}
