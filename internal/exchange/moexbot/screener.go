// Package moexbot contains the MOEX/Binance commodity spread screener.
package moexbot

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog"

	"github.com/lucrumx/bot/internal/exchange/client/binance"
	"github.com/lucrumx/bot/internal/exchange/client/moex"
	"github.com/lucrumx/bot/internal/notifier"
)

// InstrumentPair represents a commodity instrument on both MOEX and Binance.
type InstrumentPair struct {
	Name                     string  // Human-readable name (e.g., "Gold", "Silver", "Oil")
	MOEXSymbol               string  // MOEX futures symbol (e.g., "GDZ4")
	MOEXCurrency             string  // Currency of MOEX price (e.g., "USD", "RUB")
	BinanceSymbol            string  // Binance futures symbol (e.g., "XAUUSDT"), empty if not available
	UnitConversionMultiplier float64 // Multiplier to convert MOEX units to Binance units (e.g., 31.1 for grams to troy ounce)
}

// Screener monitors commodity price spreads between MOEX and Binance.
type Screener struct {
	moexClient     *moex.APIClient
	binanceClient  *binance.Client
	rateProvider   ExchangeRateProvider
	spreadDetector *SpreadDetector
	notifier       notifier.Notifier
	instruments    []InstrumentPair
	interval       time.Duration
	logger         zerolog.Logger
}

// NewScreener creates a screener with custom alert configuration.
func NewScreener(instruments []InstrumentPair, interval time.Duration, alertConfig *SpreadAlertConfig, logger zerolog.Logger) *Screener {
	moexClient := moex.NewMOEXApiClient()
	return &Screener{
		moexClient:     moexClient,
		binanceClient:  binance.NewClient(),
		rateProvider:   NewMOEXRateProvider(moexClient),
		spreadDetector: NewSpreadDetector(alertConfig, logger),
		notifier:       nil, // No notifier by default
		instruments:    instruments,
		interval:       interval,
		logger:         logger,
	}
}

// SetNotifier sets the notifier for sending alerts.
func (s *Screener) SetNotifier(n notifier.Notifier) {
	s.notifier = n
}

// SpreadData represents the spread information for a commodity.
type SpreadData struct {
	Name          string
	MOEXSymbol    string
	MOEXPrice     float64
	BinanceSymbol string
	BinancePrice  float64
	Spread        float64
	SpreadPercent float64
	BuyExchange   string // Where to buy (cheaper)
	SellExchange  string // Where to sell (more expensive)
	Timestamp     time.Time
}

// Run starts the screener loop.
func (s *Screener) Run(ctx context.Context) error {
	s.logger.Info().Msg("Starting MOEX/Binance commodity spread screener")

	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	// Initial scan
	spreads, err := s.scan(ctx)
	if err != nil {
		s.logger.Error().Err(err).Msg("Initial scan failed")
	}

	// Send startup message to notifier after initial scan (so we have current spreads)
	if s.notifier != nil && len(spreads) > 0 {
		startupMsg := FormatStartupMessage(s.instruments, spreads)
		if err := s.notifier.Send(startupMsg); err != nil {
			s.logger.Error().Err(err).Msg("Failed to send startup message")
		}
	}

	for {
		select {
		case <-ctx.Done():
			s.logger.Info().Msg("Screener stopped")
			return ctx.Err()
		case <-ticker.C:
			if _, err := s.scan(ctx); err != nil {
				s.logger.Error().Err(err).Msg("Scan failed")
			}
		}
	}
}

// scan performs a single scan of all instruments and returns the spread data.
func (s *Screener) scan(ctx context.Context) ([]SpreadData, error) {
	s.logger.Info().Msg("Scanning commodity prices...")

	var spreads []SpreadData
	var allAlerts []SpreadAlert

	for _, instr := range s.instruments {
		spread, err := s.getSpread(ctx, instr)
		if err != nil {
			s.logger.Error().
				Err(err).
				Str("instrument", instr.Name).
				Msg("Failed to get spread")
			continue
		}

		spreads = append(spreads, spread)

		// Skip alert detection if no Binance price (MOEX-only instruments)
		if spread.BinancePrice == 0 {
			continue
		}

		// Use MOEXSymbol as unique key so contracts with the same commodity name (e.g. GDM6 vs GDU6) track history independently
		historyKey := instr.MOEXSymbol

		// Record spread in history
		s.spreadDetector.RecordSpread(historyKey, spread)

		// Detect changes and generate alerts
		alerts := s.spreadDetector.DetectChanges(historyKey, spread)
		allAlerts = append(allAlerts, alerts...)
	}

	s.printSpreads(spreads)

	// Log all alerts after printing spreads
	if len(allAlerts) > 0 {
		s.spreadDetector.LogAlerts(allAlerts)

		// Send alerts to notifier (e.g. Telegram)
		if s.notifier != nil {
			s.sendAlertsToNotifier(allAlerts, spreads)
		}
	}

	return spreads, nil
}

// sendAlertsToNotifier sends alerts to the configured notifier.
func (s *Screener) sendAlertsToNotifier(alerts []SpreadAlert, spreads []SpreadData) {
	// Create a map of instrument name to spread data for quick lookup
	spreadMap := make(map[string]SpreadData)
	for _, spread := range spreads {
		spreadMap[spread.Name] = spread
	}

	for _, alert := range alerts {
		spread, ok := spreadMap[alert.InstrumentName]
		if !ok {
			s.logger.Warn().Str("instrument", alert.InstrumentName).Msg("No spread data found for alert")
			continue
		}

		message := FormatAlertMessage(alert, spread)
		if err := s.notifier.Send(message); err != nil {
			s.logger.Error().Err(err).Str("instrument", alert.InstrumentName).Msg("Failed to send alert")
		}
	}
}

// getSpread calculates the spread for a single instrument.
func (s *Screener) getSpread(ctx context.Context, instr InstrumentPair) (SpreadData, error) {
	var spread SpreadData
	spread.Name = instr.Name
	spread.MOEXSymbol = instr.MOEXSymbol
	spread.BinanceSymbol = instr.BinanceSymbol
	spread.Timestamp = time.Now()

	// Get MOEX price
	moexTicker, err := s.moexClient.GetFuturesTicker(ctx, instr.MOEXSymbol)
	if err != nil {
		return spread, fmt.Errorf("failed to get MOEX price for %s: %w", instr.Name, err)
	}
	moexPriceOriginal := moexTicker.LastPrice

	// Convert MOEX price to USD if needed
	moexPriceUSD := moexPriceOriginal
	if instr.MOEXCurrency != "" && instr.MOEXCurrency != "USD" {
		rate, err := s.rateProvider.GetRate(ctx, instr.MOEXCurrency, "USD")
		if err != nil {
			return spread, fmt.Errorf("failed to get exchange rate %s->USD: %w", instr.MOEXCurrency, err)
		}
		moexPriceUSD = moexPriceOriginal * rate
	}

	// Apply unit conversion multiplier if specified (e.g., grams to troy ounces)
	if instr.UnitConversionMultiplier > 0 {
		moexPriceUSD = moexPriceUSD * instr.UnitConversionMultiplier
	}
	spread.MOEXPrice = moexPriceUSD

	// Get Binance price if available
	if instr.BinanceSymbol != "" {
		binanceTicker, err := s.binanceClient.GetTickerPrice(ctx, instr.BinanceSymbol)
		if err != nil {
			return spread, fmt.Errorf("failed to get Binance price for %s: %w", instr.Name, err)
		}

		binancePrice, err := strconv.ParseFloat(binanceTicker.Price, 64)
		if err != nil {
			return spread, fmt.Errorf("failed to parse Binance price: %w", err)
		}
		spread.BinancePrice = binancePrice

		// Calculate spread
		spread.Spread = spread.MOEXPrice - spread.BinancePrice
		if spread.BinancePrice != 0 {
			spread.SpreadPercent = (spread.Spread / spread.BinancePrice) * 100
		}

		// Determine arbitrage direction
		moexName := s.moexClient.GetExchangeName()
		binanceName := s.binanceClient.GetExchangeName()

		if spread.Spread > 0 {
			// MOEX price is higher, buy on Binance, sell on MOEX
			spread.BuyExchange = binanceName
			spread.SellExchange = moexName
		} else if spread.Spread < 0 {
			// Binance price is higher, buy on MOEX, sell on Binance
			spread.BuyExchange = moexName
			spread.SellExchange = binanceName
		}
	}

	return spread, nil
}

// printSpreads prints the spread data to console.
func (s *Screener) printSpreads(spreads []SpreadData) {
	fmt.Println("\n" + strings.Repeat("=", 130))
	fmt.Printf("%-12s %-12s %12s %-12s %12s %12s %10s   %-30s\n",
		"COMMODITY", "MOEX", "MOEX (USD)", "BINANCE", "BINANCE", "SPREAD", "SPREAD %", "ARBITRAGE")
	fmt.Printf("%-12s %-12s %12s %-12s %12s %12s %10s   %-30s\n",
		"", "SYMBOL", "", "SYMBOL", "(USD)", "", "", "")
	fmt.Println(strings.Repeat("-", 130))

	for _, spread := range spreads {
		if spread.BinancePrice > 0 {
			// Show full comparison with arbitrage direction
			arbitrageInfo := fmt.Sprintf("Buy %s → Sell %s", spread.BuyExchange, spread.SellExchange)
			fmt.Printf("%-12s %-12s %12.2f %-12s %12.2f %12.2f %9.2f%%   %-30s\n",
				spread.Name,
				spread.MOEXSymbol,
				spread.MOEXPrice,
				spread.BinanceSymbol,
				spread.BinancePrice,
				spread.Spread,
				spread.SpreadPercent,
				arbitrageInfo,
			)
		} else {
			// Show only MOEX price (no Binance data)
			fmt.Printf("%-12s %-12s %12.2f %-12s %12s %12s %10s   %-30s\n",
				spread.Name,
				spread.MOEXSymbol,
				spread.MOEXPrice,
				"-",
				"-",
				"-",
				"-",
				"(MOEX only)",
			)
		}
	}

	fmt.Println(strings.Repeat("=", 130))
	fmt.Printf("Time: %s\n\n", time.Now().Format("2006-01-02 15:04:05"))
}
