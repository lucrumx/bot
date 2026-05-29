// Package main implements the entry point for the MOEX/Binance commodity spread screener.
package main

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	"github.com/lucrumx/bot/internal/config"
	"github.com/lucrumx/bot/internal/exchange/moexbot"
	"github.com/lucrumx/bot/internal/notifier"
)

func main() {
	zerolog.TimeFieldFormat = zerolog.TimeFormatUnix
	logger := log.Output(zerolog.ConsoleWriter{Out: os.Stderr})

	// Define commodity instruments to monitor
	instruments := []moexbot.InstrumentPair{
		{
			Name:                     "Gold",
			MOEXSymbol:               "GDM6",    // Gold futures - June 2026
			MOEXCurrency:             "USD",     // Gold is quoted in USD on MOEX
			BinanceSymbol:            "XAUUSDT", // Gold/USDT perpetual
			UnitConversionMultiplier: 1.0,       // Same units (troy ounce)
		},
		{
			Name:                     "Gold",
			MOEXSymbol:               "GDU6",    // Gold futures - June 2026
			MOEXCurrency:             "USD",     // Gold is quoted in USD on MOEX
			BinanceSymbol:            "XAUUSDT", // Gold/USDT perpetual
			UnitConversionMultiplier: 1.0,       // Same units (troy ounce)
		},
		{
			Name:                     "Silver",
			MOEXSymbol:               "SVM6",    // Silver RUB futures (price per gram)
			MOEXCurrency:             "USD",     // Silver is quoted in RUB on MOEX
			BinanceSymbol:            "XAGUSDT", // Silver/USDT perpetual (price per troy ounce)
			UnitConversionMultiplier: 1.0,       // Convert grams to troy ounce (1 troy oz = 31.1034768 grams)
		},
		{
			Name:                     "Silver",
			MOEXSymbol:               "SVU6",    // Silver RUB futures (price per gram)
			MOEXCurrency:             "USD",     // Silver is quoted in RUB on MOEX
			BinanceSymbol:            "XAGUSDT", // Silver/USDT perpetual (price per troy ounce)
			UnitConversionMultiplier: 1.0,       // Convert grams to troy ounce (1 troy oz = 31.1034768 grams)
		},
		{
			Name:                     "Platinum",
			MOEXSymbol:               "PTM6",    // Platinum futures - June 2026
			MOEXCurrency:             "USD",     // Platinum is quoted in USD on MOEX
			BinanceSymbol:            "XPTUSDT", // Platinum/USDT perpetual
			UnitConversionMultiplier: 1.0,       // Same units (troy ounce)
		},
		{
			Name:                     "Platinum",
			MOEXSymbol:               "PTU6",    // Platinum futures - June 2026
			MOEXCurrency:             "USD",     // Platinum is quoted in USD on MOEX
			BinanceSymbol:            "XPTUSDT", // Platinum/USDT perpetual
			UnitConversionMultiplier: 1.0,       // Same units (troy ounce)
		},
		{
			Name:                     "Palladium",
			MOEXSymbol:               "PDM6",    // Palladium futures - June 2026
			MOEXCurrency:             "USD",     // Palladium is quoted in USD on MOEX
			BinanceSymbol:            "XPDUSDT", // Palladium/USDT perpetual
			UnitConversionMultiplier: 1.0,       // Same units (troy ounce)
		},
		{
			Name:                     "Palladium",
			MOEXSymbol:               "PDU6",    // Palladium futures - June 2026
			MOEXCurrency:             "USD",     // Palladium is quoted in USD on MOEX
			BinanceSymbol:            "XPDUSDT", // Palladium/USDT perpetual
			UnitConversionMultiplier: 1.0,       // Same units (troy ounce)
		},
	}

	// Configure spread change detection
	alertConfig := &moexbot.SpreadAlertConfig{
		ChangeThresholdPercent: 0.5, // Alert if spread changes by 0.5 percentage points
		TimeIntervals: []time.Duration{
			10 * time.Minute,
			30 * time.Minute,
			1 * time.Hour,
		},
		SpreadCloseThresholdPercent: 0.01, // Spread < 0.05% is considered closed
	}

	// Create screener with 30-second update interval and alert config
	screener := moexbot.NewScreener(instruments, 30*time.Second, alertConfig, logger)

	// Set up Telegram notifications if configured
	cfg, err := config.Load(logger)
	if err != nil {
		logger.Warn().Err(err).Msg("Failed to load config, Telegram notifications disabled")
	} else if cfg.Notifications.Telegram.BotToken != "" && cfg.Notifications.Telegram.ChatID != "" {
		telegram := notifier.NewTelegramNotifier(cfg)
		screener.SetNotifier(telegram)
		logger.Info().Msg("Telegram notifications enabled")
	} else {
		logger.Warn().Msg("Telegram notifications disabled (set TELEGRAM_BOT_TOKEN and TELEGRAM_CHAT_ID to enable)")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Info().Msg("MOEX/Binance commodity spread screener starting...")
	log.Info().Msg("Monitoring: Gold, Silver, Platinum, Palladium, Brent Oil")
	log.Info().Msg("Press Ctrl+C to stop")

	if err := screener.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		log.Fatal().Err(err).Msg("Screener failed")
	}

	log.Info().Msg("Screener stopped")
}
