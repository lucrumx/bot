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

// GetInstruments retrieves contract specifications for all linear instruments from ByBit {[symbol] => data}.
func (c *Client) GetInstruments(ctx context.Context) (map[string]exchange.Instrument, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v5/market/instruments-info", nil)
	if err != nil {
		return nil, fmt.Errorf("ByBit GetInstruments: failed to create request: %w", err)
	}

	q := req.URL.Query()
	q.Set("category", "linear")
	q.Set("limit", "1000")
	// Explicit status filter: the v5 default for linear is also "Trading", but make it explicit so
	// behaviour doesn't change silently if Bybit ever revises the default. Status enum:
	// PreLaunch / Trading / Delivering / Closed — only Trading is fully open for new orders.
	q.Set("status", "Trading")
	req.URL.RawQuery = q.Encode()

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ByBit GetInstruments: http request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("ByBit GetInstruments: failed to read body: %w", err)
	}

	var raw response[struct {
		List []struct {
			Symbol          string `json:"symbol"`
			BaseCoin        string `json:"baseCoin"`
			ContractType    string `json:"contractType"`
			Status          string `json:"status"` // PreLaunch / Trading / Delivering / Closed
			SettleCoin      string `json:"settleCoin"`
			FundingInterval int    `json:"fundingInterval"`
			LotSizeFilter   struct {
				QtyStep     string `json:"qtyStep"`
				MinOrderQty string `json:"minOrderQty"`
			} `json:"lotSizeFilter"`
			PriceFilter struct {
				TickSize string `json:"tickSize"`
			} `json:"priceFilter"`
			UpperFundingRate string `json:"upperFundingRate"`
			LowerFundingRate string `json:"lowerFundingRate"`
			IsPreListing     bool   `json:"isPreListing"`
			LaunchTime       string `json:"launchTime"`
		} `json:"list"`
	}]

	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("ByBit GetInstruments: failed to unmarshal: %w", err)
	}

	if raw.RetCode != 0 {
		return nil, &apiError{Code: raw.RetCode, Message: raw.RetMsg}
	}

	result := make(map[string]exchange.Instrument, len(raw.Result.List))
	var skippedStatus int
	for _, item := range raw.Result.List {
		// Belt-and-suspenders: also filter client-side so we don't depend on the API default.
		// If status=Trading was overridden upstream we'd silently start accepting PreLaunch /
		// Delivering / Closed contracts; this loop catches that.
		if item.Status != "Trading" {
			skippedStatus++
			continue
		}

		if item.IsPreListing {
			skippedStatus++
			continue
		}

		if item.SettleCoin != "USDT" {
			skippedStatus++
			continue
		}

		if item.ContractType != "LinearPerpetual" {
			skippedStatus++
			continue
		}

		volStep, err := decimal.NewFromString(item.LotSizeFilter.QtyStep)
		if err != nil {
			return nil, fmt.Errorf("ByBit GetInstruments: invalid qtyStep for %s: %w", item.Symbol, err)
		}
		minVol, err := decimal.NewFromString(item.LotSizeFilter.MinOrderQty)
		if err != nil {
			return nil, fmt.Errorf("ByBit GetInstruments: invalid minOrderQty for %s: %w", item.Symbol, err)
		}
		priceStep, err := decimal.NewFromString(item.PriceFilter.TickSize)
		if err != nil {
			return nil, fmt.Errorf("ByBit GetInstruments: invalid tickSize for %s: %w", item.Symbol, err)
		}

		lowerFundingRate, err := decimal.NewFromString(item.LowerFundingRate)
		if err != nil {
			return nil, fmt.Errorf("ByBit GetInstruments: invalid lowerFundingRate for %s: %w", item.Symbol, err)
		}
		upperFundingRate, err := decimal.NewFromString(item.UpperFundingRate)
		if err != nil {
			return nil, fmt.Errorf("ByBit GetInstruments: invalid upperFundingRate for %s: %w", item.Symbol, err)
		}

		launchTimeMs, err := strconv.ParseInt(item.LaunchTime, 10, 64)
		if err != nil || launchTimeMs == 0 {
			skippedStatus++
			continue
		}

		result[item.Symbol] = exchange.Instrument{
			Symbol:           item.Symbol,
			BaseCoin:         item.BaseCoin,
			VolStep:          volStep,
			MinVol:           minVol,
			PriceStep:        priceStep,
			ContractSize:     decimal.NewFromInt(1),
			FundingInterval:  item.FundingInterval,
			LowerFundingRate: lowerFundingRate,
			UpperFundingRate: upperFundingRate,
			LaunchTime:       time.UnixMilli(launchTimeMs),
		}
	}

	c.logger.Info().
		Int("kept", len(result)).
		Int("skipped_non_trading", skippedStatus).
		Msg("ByBit instruments loaded")

	return result, nil
}
