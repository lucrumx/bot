package sidewaysbot

import (
	"context"
	"fmt"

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
	}
}

// ProcessTrade checks entry and TP/SL for a single trade tick.
func (e *Engine) ProcessTrade(ctx context.Context, trade exchange.Trade) {
	price := decimal.NewFromFloat(trade.Price)

	if pos, ok := e.positions.Find(trade.Symbol); ok {
		e.checkTPSL(ctx, pos, price)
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
	e.openPosition(ctx, trade.Symbol, side, price, tp, sl)
}

func (e *Engine) entrySignal(state SidewaysState, price decimal.Decimal) (string, decimal.Decimal, decimal.Decimal, bool) {
	halfRange := state.UpperBB.Sub(state.LowerBB).Div(decimal.NewFromInt(2))
	zone := halfRange.Mul(decimal.NewFromFloat(e.cfg.EntryZonePct))
	tpBuf := decimal.NewFromFloat(e.cfg.TakeProfitPct / 100)
	slBuf := decimal.NewFromFloat(e.cfg.StopLossPct / 100)

	one := decimal.NewFromInt(1)
	if price.LessThanOrEqual(state.LowerBB.Add(zone)) {
		tp := price.Mul(one.Add(tpBuf))
		sl := state.LowerBB.Mul(one.Sub(slBuf))
		return "LONG", tp, sl, true
	}
	if price.GreaterThanOrEqual(state.UpperBB.Sub(zone)) {
		tp := price.Mul(one.Sub(tpBuf))
		sl := state.UpperBB.Mul(one.Add(slBuf))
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
	// step is in contracts (VolStep * ContractSize gives coin-equivalent step).
	// For ByBit linear perps ContractSize=1, but use it explicitly for correctness.
	step := inst.VolStep.Mul(contractSize)
	rawCoins := decimal.NewFromFloat(e.cfg.PositionSizeUSDT).Div(price)
	qty := rawCoins.Div(step).Floor().Mul(step)
	if qty.LessThan(inst.MinVol) {
		return decimal.Zero, fmt.Errorf("qty %s < minVol %s for %s", qty, inst.MinVol, symbol)
	}
	return qty, nil
}

func (e *Engine) openPosition(ctx context.Context, symbol, side string, price, tp, sl decimal.Decimal) {
	qty, err := e.calcQty(symbol, price)
	if err != nil {
		e.logger.Error().Err(err).Str("symbol", symbol).Msg("sidewaysbot: cannot calculate qty")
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
		e.logger.Error().Err(err).Str("symbol", symbol).Msg("sidewaysbot: failed to open position")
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
		e.logger.Error().Err(err).Str("symbol", symbol).Msg("sidewaysbot: failed to persist position, skipping")
		return
	}

	e.positions.Add(&ActivePosition{
		Symbol:     symbol,
		Side:       side,
		OrderSide:  orderSide,
		TP:         tp,
		SL:         sl,
		Quantity:   qty,
		DBRecordID: dbPos.ID,
	})

	e.logger.Info().
		Str("symbol", symbol).Str("side", side).
		Str("price", price.String()).Str("tp", tp.String()).Str("sl", sl.String()).
		Msg("sidewaysbot: position opened")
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
		// New ID so ByBit doesn't reject as duplicate orderLinkId if the first attempt
		// actually reached the exchange but the HTTP response was lost.
		closeOrder.ID = uuid.New()
		if err2 := e.client.CloseOrder(ctx, closeOrder); err2 != nil {
			e.logger.Error().Err(err2).Str("symbol", pos.Symbol).Msg("sidewaysbot: close order retry failed")
			return
		}
	}

	if err := e.repo.UpdateClosed(pos.DBRecordID, price, status, closeOrder.ID); err != nil {
		e.logger.Error().Err(err).Str("symbol", pos.Symbol).Msg("sidewaysbot: failed to update closed position")
	}

	e.positions.Remove(pos.Symbol)

	e.logger.Info().
		Str("symbol", pos.Symbol).Str("status", status).Str("price", price.String()).
		Msg("sidewaysbot: position closed")
}
