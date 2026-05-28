// Package fundingbot implements a funding bot.
package fundingbot

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"

	"github.com/lucrumx/bot/internal/config"
	"github.com/lucrumx/bot/internal/exchange"
)

// multiplierRe strips Bybit contract-size multipliers (1000, 10000, ..., 1000000+)
// from the start or end of a perp baseCoin so it lines up with the spot pair.
// "1000PEPE" → "PEPE", "SHIB1000" → "SHIB", "1000000BABYDOGE" → "BABYDOGE".
// "1INCH" is preserved (one trailing letter, not a 1000-multiplier).
var multiplierRe = regexp.MustCompile(`^1[0]{3,}|1[0]{3,}$`)

func normalizeBase(base string) string {
	return multiplierRe.ReplaceAllString(base, "")
}

// FundingBot is a funding bot.
type FundingBot struct {
	logger  zerolog.Logger
	clients []exchange.Provider
	cfg     *config.Config
}

// Coin represents a coin.
type Coin struct {
	Symbol           string
	BaseCoin         string
	FundingRate      decimal.Decimal
	NextFundingTime  time.Time
	LowerFundingRate decimal.Decimal
	UpperFundingRate decimal.Decimal
}

// NewFundingBot creates a new FundingBot (constructor).
func NewFundingBot(
	clients []exchange.Provider,
	logger zerolog.Logger,
	cfg *config.Config,
) *FundingBot {
	return &FundingBot{
		logger:  logger,
		clients: clients,
		cfg:     cfg,
	}
}

// Run runs the funding bot.
func (f *FundingBot) Run(ctx context.Context) {
	symbols := make(map[string][]Coin)

	for _, c := range f.clients {
		if c.GetExchangeName() == "ByBit" {
			coins, err := f.getByBitInstrument(ctx, c)
			if err != nil {
				f.logger.Error().Err(err).Str("exchange", c.GetExchangeName()).Msg("failed to get coins")
				continue
			}

			// sort by funding rate
			sort.Slice(coins, func(i, j int) bool {
				return coins[i].FundingRate.GreaterThan(coins[j].FundingRate)
			})

			symbols[c.GetExchangeName()] = coins
		}
	}

	for e, coins := range symbols {
		for _, coin := range coins {
			fmt.Printf(
				"%-6s | %-23s | lowerFundingRate=%-12s | upperFundingRate=%-12s | funding=%-12s | next=%s\n",
				e, // exchange name
				coin.Symbol,
				coin.LowerFundingRate.String(),
				coin.UpperFundingRate.String(),
				coin.FundingRate.String(),
				coin.NextFundingTime.Format(time.RFC3339),
			)
		}
	}
}

func (f *FundingBot) getByBitInstrument(ctx context.Context, c exchange.Provider) ([]Coin, error) {
	instuments, err := c.GetInstruments(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get instruments from %s: %w", c.GetExchangeName(), err)
	}

	spotTickers, err := c.GetTickers(ctx, []string{}, exchange.CategorySpot)
	if err != nil {
		return nil, fmt.Errorf("failed to get spot tickers from %s: %w", c.GetExchangeName(), err)
	}

	perpTickers, err := c.GetTickers(ctx, []string{}, exchange.CategoryLinear)
	if err != nil {
		return nil, fmt.Errorf("failed to get perpetual spot tickers from %s: %w", c.GetExchangeName(), err)
	}

	// Bybit spot symbols don't carry contract-size prefixes ("PEPEUSDT", not "1000PEPEUSDT"),
	// so we can't match perp symbol → spot symbol directly. Build a set of spot baseCoins
	// by stripping the USDT suffix, then match against the normalized perp baseCoin.
	spotBases := make(map[string]bool, len(spotTickers))
	for _, ticker := range spotTickers {
		if !strings.HasSuffix(ticker.Symbol, "USDT") {
			continue
		}
		base := strings.TrimSuffix(ticker.Symbol, "USDT")
		if base == "" {
			continue
		}
		spotBases[base] = true
	}

	mapPerpetualTickers := make(map[string]exchange.Ticker, len(perpTickers))
	for _, ticker := range perpTickers {
		mapPerpetualTickers[ticker.Symbol] = ticker
	}

	coins := make([]Coin, 0, len(instuments))
	for _, i := range instuments {
		if !spotBases[normalizeBase(i.BaseCoin)] {
			continue
		}

		if mapPerpetualTickers[i.Symbol].FundingRate.LessThanOrEqual(decimal.Zero) {
			continue
		}

		coins = append(coins, Coin{
			Symbol:           i.Symbol,
			BaseCoin:         i.BaseCoin,
			FundingRate:      mapPerpetualTickers[i.Symbol].FundingRate,
			NextFundingTime:  mapPerpetualTickers[i.Symbol].NextFundingTime,
			LowerFundingRate: i.LowerFundingRate,
			UpperFundingRate: i.UpperFundingRate,
		})
	}

	return coins, nil
}
