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

	cfg, err := config.Load(logger)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to load config")
	}

	if cfg.Exchange.Finam.SecretKey == "" {
		log.Fatal().Msg("Finam secret key is not set (exchange.finam.secret_key)")
	}

	instruments := []moexbot.InstrumentPair{
		{
			Name:                     "Gold",
			FinamSymbol:              "GDM6@RTSX",
			MOEXSymbol:               "GDM6",
			BinanceSymbol:            "XAUUSDT",
			UnitConversionMultiplier: 1.0,
			ChangeThresholdPercent:   0.2,
		},
		{
			Name:                     "Gold",
			FinamSymbol:              "GDU6@RTSX",
			MOEXSymbol:               "GDU6",
			BinanceSymbol:            "XAUUSDT",
			UnitConversionMultiplier: 1.0,
			ChangeThresholdPercent:   0.2,
		},
		{
			Name:                     "Silver",
			FinamSymbol:              "SVM6@RTSX",
			MOEXSymbol:               "SVM6",
			BinanceSymbol:            "XAGUSDT",
			UnitConversionMultiplier: 1.0,
			ChangeThresholdPercent:   0.5,
		},
		{
			Name:                     "Silver",
			FinamSymbol:              "SVU6@RTSX",
			MOEXSymbol:               "SVU6",
			BinanceSymbol:            "XAGUSDT",
			UnitConversionMultiplier: 1.0,
			ChangeThresholdPercent:   0.5,
		},
		{
			Name:                     "Platinum",
			FinamSymbol:              "PTM6@RTSX",
			MOEXSymbol:               "PTM6",
			BinanceSymbol:            "XPTUSDT",
			UnitConversionMultiplier: 1.0,
			ChangeThresholdPercent:   0.3,
		},
		{
			Name:                     "Platinum",
			FinamSymbol:              "PTU6@RTSX",
			MOEXSymbol:               "PTU6",
			BinanceSymbol:            "XPTUSDT",
			UnitConversionMultiplier: 1.0,
			ChangeThresholdPercent:   0.3,
		},
		{
			Name:                     "Palladium",
			FinamSymbol:              "PDM6@RTSX",
			MOEXSymbol:               "PDM6",
			BinanceSymbol:            "XPDUSDT",
			UnitConversionMultiplier: 1.0,
			ChangeThresholdPercent:   0.3,
		},
		{
			Name:                     "Palladium",
			FinamSymbol:              "PDU6@RTSX",
			MOEXSymbol:               "PDU6",
			BinanceSymbol:            "XPDUSDT",
			UnitConversionMultiplier: 1.0,
			ChangeThresholdPercent:   0.3,
		},
	}

	screener := moexbot.NewScreener(instruments, 10*time.Second, cfg.Exchange.Finam.SecretKey, logger)

	if cfg.Notifications.Telegram.BotToken != "" && cfg.Notifications.Telegram.ChatID != "" {
		telegram := notifier.NewTelegramNotifier(cfg)
		screener.SetNotifier(telegram)
		logger.Info().Msg("Telegram notifications enabled")
	} else {
		logger.Warn().Msg("Telegram notifications disabled (set notifications.telegram in config)")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Info().Msg("MOEX/Binance commodity spread screener starting...")
	log.Info().Msg("Press Ctrl+C to stop")

	if err := screener.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		log.Fatal().Err(err).Msg("Screener failed")
	}

	log.Info().Msg("Screener stopped")
}
