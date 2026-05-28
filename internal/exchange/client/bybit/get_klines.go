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

// GetKlines retrieves OHLCV candles for a linear perpetual symbol.
// interval is the candle size in minutes (e.g. 5, 15, 60).
// limit is the number of candles to return (max 1000).
// Returns candles in ascending order (oldest first).
func (c *Client) GetKlines(ctx context.Context, symbol string, interval int, limit int) ([]exchange.Candle, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v5/market/kline", nil)
	if err != nil {
		return nil, fmt.Errorf("ByBit GetKlines: failed to create request: %w", err)
	}

	q := req.URL.Query()
	q.Set("category", "linear")
	q.Set("symbol", symbol)
	q.Set("interval", strconv.Itoa(interval))
	q.Set("limit", strconv.Itoa(limit))
	req.URL.RawQuery = q.Encode()

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ByBit GetKlines: http request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("ByBit GetKlines: failed to read body: %w", err)
	}

	var raw response[struct {
		List [][]string `json:"list"`
	}]
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("ByBit GetKlines: failed to unmarshal: %w", err)
	}
	if raw.RetCode != 0 {
		return nil, &apiError{Code: raw.RetCode, Message: raw.RetMsg}
	}

	// ByBit returns descending (newest first); reverse to get ascending.
	list := raw.Result.List
	candles := make([]exchange.Candle, 0, len(list))
	for i := len(list) - 1; i >= 0; i-- {
		row := list[i]
		if len(row) < 6 {
			continue
		}
		tsMs, err := strconv.ParseInt(row[0], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("ByBit GetKlines: invalid startTime: %w", err)
		}
		open, err := decimal.NewFromString(row[1])
		if err != nil {
			return nil, fmt.Errorf("ByBit GetKlines: invalid open: %w", err)
		}
		high, err := decimal.NewFromString(row[2])
		if err != nil {
			return nil, fmt.Errorf("ByBit GetKlines: invalid high: %w", err)
		}
		low, err := decimal.NewFromString(row[3])
		if err != nil {
			return nil, fmt.Errorf("ByBit GetKlines: invalid low: %w", err)
		}
		closeP, err := decimal.NewFromString(row[4])
		if err != nil {
			return nil, fmt.Errorf("ByBit GetKlines: invalid close: %w", err)
		}
		vol, err := decimal.NewFromString(row[5])
		if err != nil {
			return nil, fmt.Errorf("ByBit GetKlines: invalid volume: %w", err)
		}
		candles = append(candles, exchange.Candle{
			StartTime: time.UnixMilli(tsMs),
			Open:      open,
			High:      high,
			Low:       low,
			Close:     closeP,
			Volume:    vol,
		})
	}
	return candles, nil
}
