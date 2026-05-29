package sidewaysbot

import (
	"context"
	"fmt"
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

// ProcessTrade checks entry and TP/SL for a single trade tick.
func (e *Engine) ProcessTrade(ctx context.Context, trade exchange.Trade) {
	price := decimal.NewFromFloat(trade.Price)
	if !price.IsPositive() {
		return // discard malformed tick
	}

	if pos, ok := e.positions.Find(trade.Symbol); ok {
		e.checkTPSL(ctx, pos, price)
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

	one := decimal.NewFromInt(1)
	if price.LessThanOrEqual(state.LowerBB.Add(zone)) {
		tp := price.Mul(one.Add(tpBuf))
		if tp.GreaterThan(state.UpperBB) {
			tp = state.UpperBB
		}
		sl := state.LowerBB.Mul(one.Sub(slBuf))
		// Reject if LowerBB <= 0 (high-volatility micro-cap): sl would be zero or negative,
		// meaning checkTPSL `price <= sl` can never fire — effectively a stop-less position.
		// Also enforce sl < entry < tp invariant (rejects flash dips below LowerBB).
		if !sl.IsPositive() || !sl.LessThan(price) || !tp.GreaterThan(price) {
			return "", decimal.Zero, decimal.Zero, false
		}
		return "LONG", tp, sl, true
	}
	if price.GreaterThanOrEqual(state.UpperBB.Sub(zone)) {
		tp := price.Mul(one.Sub(tpBuf))
		if tp.LessThan(state.LowerBB) {
			tp = state.LowerBB
		}
		sl := state.UpperBB.Mul(one.Add(slBuf))
		// Invariant: tp < entry < sl for SHORT.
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
		ID:       uuid.New(),
		Symbol:   symbol,
		Market:   models.OrderMarketLinear,
		Side:     orderSide,
		Type:     models.OrderTypeMarket,
		Quantity: qty,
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
		}
		e.blacklistSymbol(symbol)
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
		}
		_ = e.repo.UpdateClosed(dbPos.ID, decimal.Zero, models.SidewaysPositionStatusClosedUnknown, emergencyOrder2.ID)
		e.blacklistSymbol(symbol)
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

func (e *Engine) checkTPSL(ctx context.Context, pos *ActivePosition, price decimal.Decimal) {
	var hit string
	switch pos.Side {
	case "LONG":
		if price.GreaterThanOrEqual(pos.TP) {
			hit = models.SidewaysPositionStatusClosedTP
		} else if price.LessThanOrEqual(pos.SL) {
			hit = models.SidewaysPositionStatusClosedSL
		}
	case "SHORT":
		if price.LessThanOrEqual(pos.TP) {
			hit = models.SidewaysPositionStatusClosedTP
		} else if price.GreaterThanOrEqual(pos.SL) {
			hit = models.SidewaysPositionStatusClosedSL
		}
	}
	if hit == "" {
		return
	}
	e.closePosition(ctx, pos, price, hit)
}

func (e *Engine) closePosition(ctx context.Context, pos *ActivePosition, price decimal.Decimal, status string) {
	closeOrder := &models.Order{
		ID:       uuid.New(),
		Symbol:   pos.Symbol,
		Market:   models.OrderMarketLinear,
		Side:     pos.OrderSide,
		Type:     models.OrderTypeMarket,
		Quantity: pos.Quantity,
	}

	if err := e.client.CloseOrder(ctx, closeOrder); err != nil {
		e.logger.Error().Err(err).Str("symbol", pos.Symbol).Msg("sidewaysbot: close order failed, retrying")
		closeOrder.ID = uuid.New()
		if err2 := e.client.CloseOrder(ctx, closeOrder); err2 != nil {
			e.logger.Error().Err(err2).Str("symbol", pos.Symbol).
				Str("db_id", pos.DBRecordID.String()).
				Msg("❌ close order retry failed — marking DB as CLOSED_UNKNOWN and blacklisting for manual check")
			// Mark DB as CLOSED_UNKNOWN so the record doesn't stay OPEN forever.
			// The first attempt may have succeeded on the exchange but the HTTP response was lost.
			if dbErr := e.repo.UpdateClosed(pos.DBRecordID, price, models.SidewaysPositionStatusClosedUnknown, closeOrder.ID); dbErr != nil {
				e.logger.Error().Err(dbErr).Str("db_id", pos.DBRecordID.String()).
					Msg("❌ CRITICAL: DB record stuck OPEN — both close attempts and DB update failed, manual fix required")
			}
			e.positions.Remove(pos.Symbol)
			e.blacklistSymbol(pos.Symbol)
			return
		}
	}

	if err := e.repo.UpdateClosed(pos.DBRecordID, price, status, closeOrder.ID); err != nil {
		// Exchange position is closed but DB record remains OPEN.
		// Remove from memory anyway (prevents re-triggering TP/SL), but log prominently.
		e.logger.Error().Err(err).
			Str("symbol", pos.Symbol).
			Str("db_id", pos.DBRecordID.String()).
			Msg("❌ WARN: DB not updated after close — record stays OPEN in DB, manual fix needed")
	}

	e.positions.Remove(pos.Symbol)

	// Block re-entry until at least one new candle closes and updates BB state.
	// Without this, the next tick fires entrySignal with stale BB, potentially
	// re-opening a position inches above/below the just-hit SL — a loss multiplier.
	e.blacklistSymbolFor(pos.Symbol, time.Duration(e.cfg.KlineInterval)*time.Minute)

	closeIcon := "💰"
	if status == models.SidewaysPositionStatusClosedSL {
		closeIcon = "🛑"
	}
	e.logger.Info().
		Str("symbol", pos.Symbol).
		Str("side", pos.Side).
		Str("status", status).
		Str("close_price", price.StringFixed(6)).
		Str("tp", pos.TP.StringFixed(6)).
		Str("sl", pos.SL.StringFixed(6)).
		Msg(closeIcon + " position closed")
}
