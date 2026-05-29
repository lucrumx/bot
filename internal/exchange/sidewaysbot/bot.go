package sidewaysbot

import (
	"context"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"github.com/lucrumx/bot/internal/config"
	"github.com/lucrumx/bot/internal/exchange"
	"github.com/lucrumx/bot/internal/exchange/client/bybit"
)

// Bot wires all components and runs the sideways trading strategy.
type Bot struct {
	cfg        config.SidewaysBotConfig
	client     *bybit.Client
	db         *gorm.DB
	logger     zerolog.Logger
	store      *CandleStore
	aggregator *CandleAggregator
	detector   *SidewaysDetector
	engine     *Engine
}

// NewBot constructs all components. Calls logger.Fatal if the config is invalid.
func NewBot(cfg config.SidewaysBotConfig, client *bybit.Client, db *gorm.DB, logger zerolog.Logger) *Bot {
	switch {
	case cfg.KlineInterval <= 0:
		logger.Fatal().Int("kline_interval", cfg.KlineInterval).Msg("❌ kline_interval must be > 0")
	case cfg.KlineLimit <= 0:
		logger.Fatal().Int("kline_limit", cfg.KlineLimit).Msg("❌ kline_limit must be > 0")
	case cfg.MaxPositions <= 0:
		logger.Fatal().Int("max_positions", cfg.MaxPositions).Msg("❌ max_positions must be > 0")
	case cfg.BBWidthThreshold <= 0:
		logger.Fatal().Float64("bb_width_threshold", cfg.BBWidthThreshold).Msg("❌ bb_width_threshold must be > 0")
	case cfg.MinOrderValueUSDT <= 0:
		logger.Fatal().Float64("min_order_value_usdt", cfg.MinOrderValueUSDT).Msg("❌ min_order_value_usdt must be > 0")
	case cfg.PositionSizeUSDT <= 0:
		logger.Fatal().Float64("position_size_usdt", cfg.PositionSizeUSDT).Msg("❌ position_size_usdt must be > 0")
	case cfg.TakeProfitPct <= 0:
		logger.Fatal().Float64("take_profit_pct", cfg.TakeProfitPct).Msg("❌ take_profit_pct must be > 0")
	case cfg.Leverage <= 0:
		logger.Fatal().Int64("leverage", cfg.Leverage).Msg("❌ leverage must be > 0")
	case cfg.EntryZonePct <= 0 || cfg.EntryZonePct >= 1.0:
		logger.Fatal().Float64("entry_zone_pct", cfg.EntryZonePct).Msg("❌ entry_zone_pct must be in (0, 1.0)")
	case cfg.StopLossPct <= 0 || cfg.StopLossPct >= 100:
		logger.Fatal().Float64("stop_loss_pct", cfg.StopLossPct).Msg("❌ stop_loss_pct must be in (0, 100)")
	case cfg.OrderErrorCooldown < 0:
		logger.Fatal().Int("order_error_cooldown", cfg.OrderErrorCooldown).Msg("❌ order_error_cooldown must be >= 0")
	}

	store := NewCandleStore(cfg.KlineLimit + 10)
	detector := NewSidewaysDetector(cfg, store, logger)
	aggregator := NewCandleAggregator(
		time.Duration(cfg.KlineInterval)*time.Minute,
		func(symbol string, candle exchange.Candle) {
			store.Append(symbol, candle)
			detector.Evaluate(symbol)
		},
	)
	return &Bot{cfg: cfg, client: client, db: db, logger: logger,
		store: store, aggregator: aggregator, detector: detector}
}

// Run bootstraps and starts the main loop. Blocks until ctx is cancelled.
func (b *Bot) Run(ctx context.Context) {
	b.logger.Info().Msg("⏳ loading instruments")

	instruments, err := b.client.GetInstruments(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		b.logger.Fatal().Err(err).Msg("❌ failed to load instruments")
	}

	tickers, err := b.client.GetTickers(ctx, []string{}, exchange.CategoryLinear)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		b.logger.Fatal().Err(err).Msg("❌ failed to load tickers")
	}
	turnoverMap := make(map[string]decimal.Decimal, len(tickers))
	for _, t := range tickers {
		turnoverMap[t.Symbol] = t.Turnover24h
	}

	filtered := b.filterInstruments(instruments, turnoverMap)
	b.logger.Info().Int("count", len(filtered)).Msg("📋 instruments after filter")
	if len(filtered) == 0 {
		b.logger.Fatal().Msg("❌ no instruments passed filter — check min_turnover_24h_usdt and min_listing_age_days in config")
		return
	}

	symbols := make([]string, 0, len(filtered))
	for sym := range filtered {
		symbols = append(symbols, sym)
	}

	b.setLeverageAll(ctx, symbols)
	b.bootstrapKlines(ctx, symbols)

	positions := NewPositionManager(b.cfg.MaxPositions)
	repo := NewPositionRepo(b.db)
	b.engine = NewEngine(b.cfg, b.client, filtered, b.detector, positions, repo, b.logger)

	trades, err := b.client.SubscribeTrades(ctx, symbols, exchange.CategoryLinear)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		b.logger.Fatal().Err(err).Msg("❌ failed to subscribe to trades")
	}

	b.logger.Info().Msg("🚀 running")
	for {
		select {
		case <-ctx.Done():
			b.logger.Info().Msg("👋 shutdown")
			return
		case trade, ok := <-trades:
			if !ok {
				b.logger.Warn().Msg("⚠️ trades channel closed")
				return
			}
			b.aggregator.Process(trade)
			b.engine.ProcessTrade(ctx, trade)
		}
	}
}

func (b *Bot) filterInstruments(
	instruments map[string]exchange.Instrument,
	turnover map[string]decimal.Decimal,
) map[string]exchange.Instrument {
	minAge := time.Now().AddDate(0, 0, -b.cfg.MinListingAgeDays)
	minTurnover := decimal.NewFromFloat(b.cfg.MinTurnover24hUSDT)
	result := make(map[string]exchange.Instrument)
	for sym, inst := range instruments {
		if inst.LaunchTime.IsZero() || inst.LaunchTime.After(minAge) {
			continue
		}
		if t, ok := turnover[sym]; !ok || t.LessThan(minTurnover) {
			continue
		}
		result[sym] = inst
	}
	return result
}

func (b *Bot) setLeverageAll(ctx context.Context, symbols []string) {
	for _, sym := range symbols {
		if ctx.Err() != nil {
			return
		}
		if err := b.client.SetLeverage(ctx, sym, b.cfg.Leverage); err != nil {
			b.logger.Warn().Err(err).Str("symbol", sym).Msg("⚠️ set leverage failed")
		}
	}
}

func (b *Bot) bootstrapKlines(ctx context.Context, symbols []string) {
	const maxWorkers = 10
	total := len(symbols)
	sem := make(chan struct{}, maxWorkers)
	var wg sync.WaitGroup
	var done sync.WaitGroup // for progress counter
	var mu sync.Mutex
	completed := 0

	b.logger.Info().Int("symbols", total).Int("candles_per_symbol", b.cfg.KlineLimit).
		Int("interval_min", b.cfg.KlineInterval).
		Msg("⏳ bootstrapping klines")

	stop := make(chan struct{})
	done.Add(1)
	go func() {
		defer done.Done()
		for {
			select {
			case <-stop:
				return
			case <-time.After(500 * time.Millisecond):
			}
			mu.Lock()
			n := completed
			mu.Unlock()
			if n >= total {
				return
			}
			if n > 0 && n%50 == 0 {
				b.logger.Info().Msgf("⏳ kline bootstrap progress %d/%d", n, total)
			}
		}
	}()

	for _, sym := range symbols {
		wg.Add(1)
		sem <- struct{}{}
		go func(s string) {
			defer wg.Done()
			defer func() { <-sem }()
			defer func() {
				mu.Lock()
				completed++
				mu.Unlock()
			}()
			candles, err := b.client.GetKlines(ctx, s, b.cfg.KlineInterval, b.cfg.KlineLimit)
			if err != nil {
				b.logger.Warn().Err(err).Str("symbol", s).Msg("⚠️ kline bootstrap failed")
				return
			}
			b.store.Seed(s, candles)
			b.detector.Evaluate(s)
		}(sym)
		select {
		case <-ctx.Done():
			wg.Wait()
			close(stop)
			done.Wait()
			return
		case <-time.After(60 * time.Millisecond): // ~10 req/sec
		}
	}
	wg.Wait()
	close(stop)
	done.Wait()

	// Count how many symbols already look sideways after bootstrap.
	sidewaysCount := 0
	for _, sym := range symbols {
		if s, ok := b.detector.State(sym); ok && s.IsSideways {
			sidewaysCount++
		}
	}
	b.logger.Info().
		Int("total", total).
		Int("sideways_found", sidewaysCount).
		Msg("✅ bootstrap complete")
}
