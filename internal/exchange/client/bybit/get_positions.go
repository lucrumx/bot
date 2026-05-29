package bybit

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/shopspring/decimal"

	"github.com/lucrumx/bot/internal/exchange"
)

// GetPositions returns all open linear perpetual positions (size > 0).
func (c *Client) GetPositions(ctx context.Context, category exchange.Category) ([]exchange.Position, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v5/position/list", nil)
	if err != nil {
		return nil, fmt.Errorf("ByBit GetPositions: failed to create request: %w", err)
	}

	q := req.URL.Query()
	q.Set("category", string(category))
	q.Set("settleCoin", "USDT")
	req.URL.RawQuery = q.Encode()

	timestamp := strconv.FormatInt(time.Now().UnixMilli(), 10)
	recvWindow := "5000"
	payload := timestamp + c.cfg.Exchange.ByBit.APIKey + recvWindow + req.URL.RawQuery
	signature := sign(c.cfg.Exchange.ByBit.APISecret, payload)
	c.setHeader(req, signature, timestamp, recvWindow)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ByBit GetPositions: http request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("ByBit GetPositions: failed to read body: %w", err)
	}

	var raw struct {
		RetCode int    `json:"retCode"`
		RetMsg  string `json:"retMsg"`
		Result  struct {
			List []struct {
				Symbol   string `json:"symbol"`
				Side     string `json:"side"` // "Buy" or "Sell"
				Size     string `json:"size"`
				AvgPrice string `json:"avgPrice"`
			} `json:"list"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("ByBit GetPositions: failed to unmarshal: %w", err)
	}
	if raw.RetCode != 0 {
		return nil, fmt.Errorf("ByBit GetPositions: API error %d: %s", raw.RetCode, raw.RetMsg)
	}

	var positions []exchange.Position
	for _, item := range raw.Result.List {
		size, _ := decimal.NewFromString(item.Size)
		if !size.IsPositive() {
			continue // skip flat positions
		}
		side := "LONG"
		if item.Side == "Sell" {
			side = "SHORT"
		}
		entryPrice, _ := decimal.NewFromString(item.AvgPrice)
		positions = append(positions, exchange.Position{
			Symbol:     item.Symbol,
			Side:       side,
			Size:       size,
			EntryPrice: entryPrice,
		})
	}
	return positions, nil
}
