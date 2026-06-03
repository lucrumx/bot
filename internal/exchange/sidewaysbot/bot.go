// Package sidewaysbot implements the sideways trading strategy.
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
	case cfg.KlineLimit < 30:
		logger.Fatal().Int("kline_limit", cfg.KlineLimit).
			Msg("❌ kline_limit must be >= 30 — too few candles for reliable BB and slope calculation")
	case cfg.MaxPositions <= 0:
		logger.Fatal().Int("max_positions", cfg.MaxPositions).Msg("❌ max_positions must be > 0")
	case cfg.BBWidthThreshold <= 0:
		logger.Fatal().Float64("bb_width_threshold", cfg.BBWidthThreshold).Msg("❌ bb_width_threshold must be > 0")
	case cfg.BBWidthThreshold >= 1.0:
		logger.Fatal().Float64("bb_width_threshold", cfg.BBWidthThreshold).
			Msg("❌ bb_width_threshold is a ratio, not a percent (0.05 = 5%) — value ≥ 1.0 would flag every market as sideways")
	case cfg.MinOrderValueUSDT <= 0:
		logger.Fatal().Float64("min_order_value_usdt", cfg.MinOrderValueUSDT).Msg("❌ min_order_value_usdt must be > 0")
	case cfg.PositionSizeUSDT <= 0:
		logger.Fatal().Float64("position_size_usdt", cfg.PositionSizeUSDT).Msg("❌ position_size_usdt must be > 0")
	case cfg.PositionSizeUSDT < cfg.MinOrderValueUSDT:
		logger.Fatal().
			Float64("position_size_usdt", cfg.PositionSizeUSDT).
			Float64("min_order_value_usdt", cfg.MinOrderValueUSDT).
			Msg("❌ position_size_usdt must be >= min_order_value_usdt — otherwise every order is rejected for insufficient notional")
	case cfg.MinTurnover24hUSDT <= 0:
		logger.Fatal().Float64("min_turnover_24h_usdt", cfg.MinTurnover24hUSDT).
			Msg("❌ min_turnover_24h_usdt must be > 0 — zero disables the liquidity filter and allows illiquid symbols")
	case cfg.TakeProfitPct <= 0 || cfg.TakeProfitPct >= 100:
		logger.Fatal().Float64("take_profit_pct", cfg.TakeProfitPct).Msg("❌ take_profit_pct must be in (0, 100)")
	case cfg.Leverage <= 0:
		logger.Fatal().Int64("leverage", cfg.Leverage).Msg("❌ leverage must be > 0")
	case cfg.EntryZonePct <= 0 || cfg.EntryZonePct >= 1.0:
		logger.Fatal().Float64("entry_zone_pct", cfg.EntryZonePct).Msg("❌ entry_zone_pct must be in (0, 1.0)")
	case cfg.StopLossPct <= 0 || cfg.StopLossPct >= 100:
		logger.Fatal().Float64("stop_loss_pct", cfg.StopLossPct).Msg("❌ stop_loss_pct must be in (0, 100)")
	case cfg.OrderErrorCooldown < 0:
		logger.Fatal().Int("order_error_cooldown", cfg.OrderErrorCooldown).Msg("❌ order_error_cooldown must be >= 0")
	case cfg.MinListingAgeDays < 0:
		logger.Fatal().Int("min_listing_age_days", cfg.MinListingAgeDays).
			Msg("❌ min_listing_age_days must be >= 0 — negative value sets the cutoff in the future, filtering out all instruments")
	case cfg.PositionPollIntervalSec <= 0:
		logger.Fatal().Int("position_poll_interval_sec", cfg.PositionPollIntervalSec).
			Msg("❌ position_poll_interval_sec must be > 0")
	case cfg.ADXPeriod > 0 && cfg.KlineLimit < 3*cfg.ADXPeriod:
		// Need 3*period candles so the final Wilder smoothing loop gets at least `period`
		// iterations — otherwise ADX is just an un-smoothed average that understates trend
		// strength and may miss trending markets entirely.
		logger.Fatal().
			Int("kline_limit", cfg.KlineLimit).Int("adx_period", cfg.ADXPeriod).
			Msgf("❌ kline_limit must be >= 3*adx_period (%d) for a properly warmed ADX", 3*cfg.ADXPeriod)
	case cfg.ADXPeriod > 0 && cfg.ADXThreshold <= 0:
		logger.Fatal().Float64("adx_threshold", cfg.ADXThreshold).Msg("❌ adx_threshold must be > 0 when adx_period is set")
	case cfg.BreakoutLookback < 0:
		logger.Fatal().Int("breakout_lookback", cfg.BreakoutLookback).Msg("❌ breakout_lookback must be >= 0")
	case cfg.BreakoutLookback > cfg.KlineLimit/4:
		logger.Fatal().
			Int("breakout_lookback", cfg.BreakoutLookback).Int("kline_limit", cfg.KlineLimit).
			Msgf("❌ breakout_lookback must be <= kline_limit/4 (%d) — larger values scan too many BB-window candles and almost always suppress sideways signals", cfg.KlineLimit/4)
	case cfg.BreakoutThresholdPct < 0 || cfg.BreakoutThresholdPct >= 100:
		logger.Fatal().Float64("breakout_threshold_pct", cfg.BreakoutThresholdPct).
			Msg("❌ breakout_threshold_pct must be in [0, 100)")
	case cfg.BreakoutThresholdPct > 0 && cfg.BreakoutLookback == 0:
		logger.Fatal().Float64("breakout_threshold_pct", cfg.BreakoutThresholdPct).
			Msg("❌ breakout_threshold_pct > 0 requires breakout_lookback > 0 — wick check is gated on lookback")
	case cfg.ShortTermSlopePct > 0 && cfg.BreakoutLookback == 0:
		logger.Fatal().Float64("short_term_slope_pct", cfg.ShortTermSlopePct).
			Msg("❌ short_term_slope_pct requires breakout_lookback > 0 (it uses that window)")
	case cfg.ShortTermSlopePct > 0 && cfg.BreakoutLookback < 4:
		logger.Fatal().Int("breakout_lookback", cfg.BreakoutLookback).
			Msg("❌ short_term_slope_pct requires breakout_lookback >= 4 (smaSlopePct needs at least 4 candles)")
	case cfg.ShortTermSlopePct < 0:
		logger.Fatal().Float64("short_term_slope_pct", cfg.ShortTermSlopePct).Msg("❌ short_term_slope_pct must be >= 0")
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

	failed := b.setLeverageAll(ctx, symbols)
	for _, sym := range failed {
		delete(filtered, sym)
	}
	if len(filtered) == 0 {
		b.logger.Fatal().Msg("❌ no symbols remain after leverage setup — all symbols failed leverage")
		return
	}
	symbols = symbols[:0]
	for sym := range filtered {
		symbols = append(symbols, sym)
	}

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

	b.logger.Info().
		Int("poll_interval_sec", b.cfg.PositionPollIntervalSec).
		Msg("🚀 running")

	go b.pollPositions(ctx)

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

func (b *Bot) pollPositions(ctx context.Context) {
	ticker := time.NewTicker(time.Duration(b.cfg.PositionPollIntervalSec) * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			positions, err := b.client.GetPositions(ctx, exchange.CategoryLinear)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				b.logger.Warn().Err(err).Msg("⚠️ position poll failed")
				continue
			}
			b.engine.SyncPositions(positions)
		}
	}
}

func (b *Bot) filterInstruments(
	instruments map[string]exchange.Instrument,
	turnover map[string]decimal.Decimal,
) map[string]exchange.Instrument {
	minAge := time.Now().AddDate(0, 0, -b.cfg.MinListingAgeDays)
	minTurnover := decimal.NewFromFloat(b.cfg.MinTurnover24hUSDT)

	excluded := make(map[string]struct{}, len(b.cfg.ExcludeSymbols))
	for _, sym := range b.cfg.ExcludeSymbols {
		excluded[sym] = struct{}{}
	}

	result := make(map[string]exchange.Instrument)
	for sym, inst := range instruments {
		if _, skip := excluded[sym]; skip {
			continue
		}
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

func (b *Bot) setLeverageAll(ctx context.Context, symbols []string) []string {
	var failed []string
	for _, sym := range symbols {
		if ctx.Err() != nil {
			return failed
		}
		if err := b.client.SetLeverage(ctx, sym, b.cfg.Leverage); err != nil {
			b.logger.Error().Err(err).Str("symbol", sym).
				Msg("❌ set leverage failed — excluding symbol to avoid trading at unconfirmed leverage")
			failed = append(failed, sym)
		}
	}
	return failed
}

func (b *Bot) bootstrapKlines(ctx context.Context, symbols []string) {
	const maxWorkers = 5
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
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			wg.Done() // this iteration's Add was already called
			wg.Wait()
			close(stop)
			done.Wait()
			return
		}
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
		case <-time.After(120 * time.Millisecond): // ~8 req/sec, stays under Bybit's 10 req/s limit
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
