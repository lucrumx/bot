package sidewaysbot

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"

	"github.com/lucrumx/bot/internal/config"
	"github.com/lucrumx/bot/internal/exchange"
	"github.com/lucrumx/bot/internal/models"
)

// TradeClient defines the order operations used by the Engine.
type TradeClient interface {
	CreateOrder(ctx context.Context, order *models.Order) error
	CloseOrder(ctx context.Context, order *models.Order) error
}

// positionStore abstracts DB persistence for testability.
type positionStore interface {
	Create(pos *models.SidewaysPosition) error
	UpdateClosed(id uuid.UUID, closePrice decimal.Decimal, status string, closeOrderID uuid.UUID) error
}

// Engine processes trade ticks: detects entry opportunities and monitors TP/SL.
type Engine struct {
	cfg         config.SidewaysBotConfig
	client      TradeClient
	instruments map[string]exchange.Instrument
	detector    *SidewaysDetector
	positions   *PositionManager
	repo        positionStore
	logger      zerolog.Logger

	blMu      sync.Mutex
	blacklist map[string]time.Time // symbol → blacklisted until
}

// NewEngine creates an Engine.
func NewEngine(
	cfg config.SidewaysBotConfig,
	client TradeClient,
	instruments map[string]exchange.Instrument,
	detector *SidewaysDetector,
	positions *PositionManager,
	repo positionStore,
	logger zerolog.Logger,
) *Engine {
	return &Engine{
		cfg:         cfg,
		client:      client,
		instruments: instruments,
		detector:    detector,
		positions:   positions,
		repo:        repo,
		logger:      logger,
		blacklist:   make(map[string]time.Time),
	}
}

// ProcessTrade checks for new entry opportunities on each trade tick.
// TP/SL are handled natively by the exchange; position closes are detected via polling.
func (e *Engine) ProcessTrade(ctx context.Context, trade exchange.Trade) {
	// Guard before decimal.NewFromFloat: NaN/Inf panic the process.
	if trade.Price <= 0 || math.IsNaN(trade.Price) || math.IsInf(trade.Price, 0) {
		return
	}
	price := decimal.NewFromFloat(trade.Price)

	// If a position is open for this symbol, exchange handles TP/SL — skip entry logic.
	if _, ok := e.positions.Find(trade.Symbol); ok {
		return
	}

	if e.isBlacklisted(trade.Symbol) {
		return
	}

	state, ok := e.detector.State(trade.Symbol)
	if !ok || !state.IsSideways || e.positions.Full() {
		return
	}

	side, tp, sl, ok := e.entrySignal(state, price)
	if !ok {
		return
	}
	e.openPosition(ctx, trade.Symbol, side, price, tp, sl, state)
}

func (e *Engine) isBlacklisted(symbol string) bool {
	e.blMu.Lock()
	defer e.blMu.Unlock()
	until, ok := e.blacklist[symbol]
	if !ok {
		return false
	}
	if time.Now().After(until) {
		delete(e.blacklist, symbol)
		return false
	}
	return true
}

func (e *Engine) blacklistSymbol(symbol string) {
	cooldown := e.cfg.OrderErrorCooldown
	if cooldown == 0 {
		cooldown = 300
	}
	e.blMu.Lock()
	e.blacklist[symbol] = time.Now().Add(time.Duration(cooldown) * time.Second)
	e.blMu.Unlock()
	e.logger.Warn().
		Str("symbol", symbol).
		Int("cooldown_sec", cooldown).
		Msg("🚫 symbol blacklisted after order error")
}

// blacklistSymbolFor blocks re-entry for the given duration.
// Used after a normal close (TP/SL) to prevent immediate re-entry on stale BB state.
func (e *Engine) blacklistSymbolFor(symbol string, d time.Duration) {
	e.blMu.Lock()
	e.blacklist[symbol] = time.Now().Add(d)
	e.blMu.Unlock()
}

func (e *Engine) entrySignal(state SidewaysState, price decimal.Decimal) (string, decimal.Decimal, decimal.Decimal, bool) {
	halfRange := state.UpperBB.Sub(state.LowerBB).Div(decimal.NewFromInt(2))
	zone := halfRange.Mul(decimal.NewFromFloat(e.cfg.EntryZonePct))
	tpBuf := decimal.NewFromFloat(e.cfg.TakeProfitPct / 100)
	slBuf := decimal.NewFromFloat(e.cfg.StopLossPct / 100)

	// Divide pct by leverage so that take_profit_pct and stop_loss_pct refer to
	// capital loss/gain, not raw price movement.
	// E.g. stop_loss_pct=1.5, leverage=10 → price moves 0.15% → capital loses 1.5%.
	lev := decimal.NewFromInt(e.cfg.Leverage)
	tpPricePct := tpBuf.Div(lev)
	slPricePct := slBuf.Div(lev)

	one := decimal.NewFromInt(1)
	if price.LessThanOrEqual(state.LowerBB.Add(zone)) {
		tp := price.Mul(one.Add(tpPricePct))
		sl := price.Mul(one.Sub(slPricePct))
		if !sl.IsPositive() || !sl.LessThan(price) || !tp.GreaterThan(price) {
			return "", decimal.Zero, decimal.Zero, false
		}
		return "LONG", tp, sl, true
	}
	if price.GreaterThanOrEqual(state.UpperBB.Sub(zone)) {
		tp := price.Mul(one.Sub(tpPricePct))
		sl := price.Mul(one.Add(slPricePct))
		if !sl.GreaterThan(price) || !tp.LessThan(price) {
			return "", decimal.Zero, decimal.Zero, false
		}
		return "SHORT", tp, sl, true
	}
	return "", decimal.Zero, decimal.Zero, false
}

func (e *Engine) calcQty(symbol string, price decimal.Decimal) (decimal.Decimal, error) {
	inst, ok := e.instruments[symbol]
	if !ok {
		return decimal.Zero, fmt.Errorf("no instrument data for %s", symbol)
	}
	contractSize := inst.ContractSize
	if !contractSize.IsPositive() {
		contractSize = decimal.NewFromInt(1)
	}
	step := inst.VolStep.Mul(contractSize)
	if !step.IsPositive() {
		return decimal.Zero, fmt.Errorf("invalid VolStep %s for %s — cannot size position", inst.VolStep, symbol)
	}
	if !inst.MinVol.IsPositive() {
		return decimal.Zero, fmt.Errorf("invalid MinVol %s for %s — cannot size position", inst.MinVol, symbol)
	}
	rawCoins := decimal.NewFromFloat(e.cfg.PositionSizeUSDT).Div(price)
	qty := rawCoins.Div(step).Floor().Mul(step)
	if qty.LessThan(inst.MinVol) {
		return decimal.Zero, fmt.Errorf("qty %s < minVol %s for %s", qty, inst.MinVol, symbol)
	}
	minNotional := decimal.NewFromFloat(e.cfg.MinOrderValueUSDT)
	if notional := qty.Mul(price); notional.LessThan(minNotional) {
		return decimal.Zero, fmt.Errorf(
			"notional %s USDT < minimum %.0f USDT for %s (increase position_size_usdt)",
			notional.StringFixed(2), e.cfg.MinOrderValueUSDT, symbol,
		)
	}
	return qty, nil
}

func (e *Engine) openPosition(ctx context.Context, symbol, side string, price, tp, sl decimal.Decimal, state SidewaysState) {
	qty, err := e.calcQty(symbol, price)
	if err != nil {
		e.logger.Warn().Err(err).Str("symbol", symbol).Msg("⚠️ skipping entry — qty check failed")
		e.blacklistSymbol(symbol)
		return
	}

	orderSide := models.OrderSideBuy
	if side == "SHORT" {
		orderSide = models.OrderSideSell
	}

	order := &models.Order{
		ID:         uuid.New(),
		Symbol:     symbol,
		Market:     models.OrderMarketLinear,
		Side:       orderSide,
		Type:       models.OrderTypeMarket,
		Quantity:   qty,
		TakeProfit: tp,
		StopLoss:   sl,
	}

	if err := e.client.CreateOrder(ctx, order); err != nil {
		e.logger.Error().Err(err).Str("symbol", symbol).Msg("❌ failed to open position")
		e.blacklistSymbol(symbol)
		return
	}

	dbPos := &models.SidewaysPosition{
		ID:          uuid.New(),
		Symbol:      symbol,
		Side:        side,
		EntryPrice:  price,
		Quantity:    qty,
		TakeProfit:  tp,
		StopLoss:    sl,
		Status:      models.SidewaysPositionStatusOpen,
		OpenOrderID: order.ID,
	}
	if err := e.repo.Create(dbPos); err != nil {
		// CRITICAL: order is open on the exchange but we can't record it.
		// Emergency-close immediately to avoid an untracked position.
		e.logger.Error().Err(err).Str("symbol", symbol).
			Msg("❌ DB write failed after order placed — emergency closing position")
		emergencyOrder := &models.Order{
			ID:       uuid.New(),
			Symbol:   symbol,
			Market:   models.OrderMarketLinear,
			Side:     orderSide,
			Type:     models.OrderTypeMarket,
			Quantity: qty,
		}
		if closeErr := e.client.CloseOrder(ctx, emergencyOrder); closeErr != nil {
			e.logger.Error().Err(closeErr).Str("symbol", symbol).
				Msg("❌ CRITICAL: emergency close failed — manual intervention required")
			// Exchange state unknown: position may still be open.
			// Use 24h blacklist to prevent opening a second position on top of it
			// (same rationale as the closePosition retry-failure path).
			e.blacklistSymbolFor(symbol, 24*time.Hour)
		} else {
			e.blacklistSymbol(symbol)
		}
		return
	}

	if !e.positions.Add(&ActivePosition{
		Symbol:     symbol,
		Side:       side,
		OrderSide:  orderSide,
		TP:         tp,
		SL:         sl,
		Quantity:   qty,
		DBRecordID: dbPos.ID,
	}) {
		// Should not happen (Full()+Find() checked above), but emergency-close to avoid
		// an untracked open position with no TP/SL monitoring.
		e.logger.Error().Str("symbol", symbol).
			Msg("❌ position manager rejected add — emergency closing to avoid untracked position")
		emergencyOrder2 := &models.Order{
			ID: uuid.New(), Symbol: symbol, Market: models.OrderMarketLinear,
			Side: orderSide, Type: models.OrderTypeMarket, Quantity: qty,
		}
		if closeErr := e.client.CloseOrder(ctx, emergencyOrder2); closeErr != nil {
			e.logger.Error().Err(closeErr).Str("symbol", symbol).
				Msg("❌ CRITICAL: emergency close failed after Add rejected — manual intervention required")
			// Exchange state unknown — use 24h blacklist to prevent opening on top of the
			// existing position (same rationale as the closePosition retry-failure path).
			e.blacklistSymbolFor(symbol, 24*time.Hour)
		} else {
			e.blacklistSymbol(symbol)
		}
		if dbErr := e.repo.UpdateClosed(dbPos.ID, decimal.Zero, models.SidewaysPositionStatusClosedUnknown, emergencyOrder2.ID); dbErr != nil {
			e.logger.Error().Err(dbErr).Str("symbol", symbol).
				Msg("❌ CRITICAL: DB record stuck OPEN after Add rejection — manual fix required")
			// Close succeeded but DB is stuck OPEN. Upgrade to 24h blacklist:
			// re-entering after a short cooldown would create a second OPEN record.
			e.blacklistSymbolFor(symbol, 24*time.Hour)
		}
		return
	}

	icon := "📈"
	if side == "SHORT" {
		icon = "📉"
	}
	e.logger.Info().
		Str("symbol", symbol).
		Str("side", side).
		Str("entry_price", price.StringFixed(6)).
		Str("qty", qty.String()).
		Str("tp", tp.StringFixed(6)).
		Str("sl", sl.StringFixed(6)).
		Str("bb_lower", state.LowerBB.StringFixed(6)).
		Str("bb_upper", state.UpperBB.StringFixed(6)).
		Str("bb_width_pct", func() string {
			if !state.MidBB.IsPositive() {
				return "?"
			}
			return state.UpperBB.Sub(state.LowerBB).Div(state.MidBB).Mul(decimal.NewFromInt(100)).StringFixed(2)
		}()).
		Msg(icon + " position opened")
}

// SyncPositions compares in-memory open positions against the exchange list.
// Positions that have disappeared were closed by the exchange's native TP/SL orders.
// Called periodically from the bot's polling goroutine.
func (e *Engine) SyncPositions(exchangePositions []exchange.Position) {
	open := make(map[string]struct{}, len(exchangePositions))
	for _, p := range exchangePositions {
		open[p.Symbol] = struct{}{}
	}

	for _, pos := range e.positions.All() {
		if _, stillOpen := open[pos.Symbol]; stillOpen {
			continue
		}
		// Position was closed by the exchange (TP or SL hit).
		// We use CLOSED_UNKNOWN because the exact close price and order ID are
		// not available via position polling; the exchange's TP/SL order details
		// can be retrieved later via execution history if needed.
		e.logger.Info().
			Str("symbol", pos.Symbol).
			Str("side", pos.Side).
			Msg("🔄 position closed on exchange — detected via polling")

		if dbErr := e.repo.UpdateClosed(pos.DBRecordID, decimal.Zero, models.SidewaysPositionStatusClosedUnknown, uuid.Nil); dbErr != nil {
			e.logger.Error().Err(dbErr).Str("symbol", pos.Symbol).
				Msg("❌ failed to update DB after polling-detected close")
		}
		e.positions.Remove(pos.Symbol)
		e.blacklistSymbolFor(pos.Symbol, time.Duration(e.cfg.KlineInterval)*time.Minute)
	}
}
