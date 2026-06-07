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
	"github.com/lucrumx/bot/internal/exchange/client/finam"
	"github.com/lucrumx/bot/internal/notifier"
)

// InstrumentPair represents a commodity instrument on both MOEX (via Finam) and Binance.
type InstrumentPair struct {
	Name                     string  // Human-readable name (e.g., "Gold", "Silver")
	FinamSymbol              string  // Finam symbol (e.g., "GDM6@RTSX")
	MOEXSymbol               string  // MOEX ticker for display (e.g., "GDM6")
	BinanceSymbol            string  // Binance futures symbol (e.g., "XAUUSDT"), empty if not available
	UnitConversionMultiplier float64 // Multiplier to convert MOEX units to Binance units
	ChangeThresholdPercent   float64 // Min spread change (pp) to trigger an alert
}

// Screener monitors commodity price spreads between MOEX (via Finam) and Binance.
type Screener struct {
	finamClient    *finam.APIClient
	binanceClient  *binance.Client
	spreadDetector *SpreadDetector
	notifier       notifier.Notifier
	instruments    []InstrumentPair
	interval       time.Duration
	logger         zerolog.Logger
}

// NewScreener creates a new screener.
func NewScreener(instruments []InstrumentPair, interval time.Duration, finamSecretKey string, logger zerolog.Logger) *Screener {
	return &Screener{
		finamClient:    finam.NewAPIClient(finamSecretKey),
		binanceClient:  binance.NewClient(),
		spreadDetector: NewSpreadDetector(logger),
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
	BuyExchange   string
	SellExchange  string
	Timestamp     time.Time
}

// Run starts the screener loop.
func (s *Screener) Run(ctx context.Context) error {
	s.logger.Info().Msg("Starting MOEX/Binance commodity spread screener")

	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	// Initial scan: also checks if spread is already above threshold at startup
	spreads, err := s.scan(ctx)
	if err != nil {
		s.logger.Error().Err(err).Msg("Initial scan failed")
	}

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
			s.logger.Error().Err(err).Str("instrument", instr.Name).Msg("Failed to get spread")
			continue
		}

		spreads = append(spreads, spread)

		if spread.BinancePrice == 0 {
			continue
		}

		displayName := instr.Name + " " + instr.MOEXSymbol
		alerts := s.spreadDetector.Check(instr.MOEXSymbol, displayName, spread, instr.ChangeThresholdPercent)
		allAlerts = append(allAlerts, alerts...)
	}

	s.printSpreads(spreads)

	if len(allAlerts) > 0 {
		s.spreadDetector.LogAlerts(allAlerts)

		if s.notifier != nil {
			s.sendAlertsToNotifier(allAlerts, spreads)
		}
	}

	return spreads, nil
}

// sendAlertsToNotifier sends alerts to the configured notifier.
func (s *Screener) sendAlertsToNotifier(alerts []SpreadAlert, spreads []SpreadData) {
	spreadMap := make(map[string]SpreadData)
	for _, spread := range spreads {
		spreadMap[spread.MOEXSymbol] = spread
	}

	for _, alert := range alerts {
		spread, ok := spreadMap[alert.MOEXSymbol]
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

	quote, err := s.finamClient.GetLatestQuote(ctx, instr.FinamSymbol)
	if err != nil {
		return spread, fmt.Errorf("failed to get Finam price for %s: %w", instr.Name, err)
	}

	moexPrice := quote.LastPrice
	if instr.UnitConversionMultiplier > 0 {
		moexPrice *= instr.UnitConversionMultiplier
	}
	spread.MOEXPrice = moexPrice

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
		spread.Spread = spread.MOEXPrice - spread.BinancePrice
		if spread.BinancePrice != 0 {
			spread.SpreadPercent = (spread.MOEXPrice/spread.BinancePrice - 1) * 100
		}

		if spread.Spread > 0 {
			spread.BuyExchange = s.binanceClient.GetExchangeName()
			spread.SellExchange = "MOEX"
		} else if spread.Spread < 0 {
			spread.BuyExchange = "MOEX"
			spread.SellExchange = s.binanceClient.GetExchangeName()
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
			arbitrageInfo := fmt.Sprintf("Buy %s → Sell %s", spread.BuyExchange, spread.SellExchange)
			fmt.Printf("%-12s %-12s %12.2f %-12s %12.2f %12.2f %9.2f%%   %-30s\n",
				spread.Name, spread.MOEXSymbol, spread.MOEXPrice,
				spread.BinanceSymbol, spread.BinancePrice,
				spread.Spread, spread.SpreadPercent, arbitrageInfo)
		} else {
			fmt.Printf("%-12s %-12s %12.2f %-12s %12s %12s %10s   %-30s\n",
				spread.Name, spread.MOEXSymbol, spread.MOEXPrice,
				"-", "-", "-", "-", "(MOEX only)")
		}
	}

	fmt.Println(strings.Repeat("=", 130))
	fmt.Printf("Time: %s\n\n", time.Now().Format("2006-01-02 15:04:05"))
}
