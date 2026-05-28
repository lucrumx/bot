# Sideways Bot — Design Spec

**Date:** 2026-05-28  
**Status:** Approved

## Overview

A trading bot for ByBit perpetual futures that detects range-bound (sideways) markets, enters positions near channel boundaries, and exits at configurable take-profit or stop-loss levels.

---

## Architecture

Two independent goroutines connected by a shared `SidewaysState` map and a signal channel:

- **DataGoroutine** — manages WS trade stream → CandleAggregator → SidewaysDetector
- **EngineGoroutine** — monitors trade ticks for entry signals and open position TP/SL

```
Bootstrap:
  GetInstruments → filter → GetKlines (worker pool) → CandleStore
  SubscribeTrades (all filtered symbols, ~4-5 WS connections)

Per trade tick:
  ┌─ CandleAggregator → [on candle close] → SidewaysDetector → SidewaysState[symbol]
  └─ Engine:
       if SidewaysState[symbol].IsSideways && price in entry_zone && no open pos && under max_positions
           → open market order → persist SidewaysPosition → PositionManager.Add()
       if open position for symbol
           → check price vs TP/SL → close market order → update DB status
```

---

## Package Structure

```
cmd/sidewaysbot/main.go

internal/exchange/client/bybit/
  get_klines.go                  // GET /v5/market/kline (new)

internal/exchange/sidewaysbot/
  bot.go                         // Bot struct, Run(), bootstrap, graceful shutdown
  candle_aggregator.go           // Trade ticks → OHLCV; flush on N-minute boundary
  candle_store.go                // Thread-safe rolling window of N candles per symbol
  sideways_detector.go           // BB + ATR → SidewaysState{IsSideways, Upper, Lower, Mid}
  indicators.go                  // Pure functions: BollingerBands(), ATR()
  engine.go                      // Entry signal handling + TP/SL monitoring
  position_manager.go            // Thread-safe in-memory active positions
  position_repo.go               // GORM repo: Create, UpdateStatus, FindOpen
  signal.go                      // Signal{Symbol, Side, EntryPrice, TP, SL}

internal/models/
  sideways_position.go           // GORM model SidewaysPosition

internal/storage/migrations/
  YYYYMMDDHHMMSS_create_sideways_positions.sql  // goose UP/DOWN migration
```

---

## Data Flow Detail

### Bootstrap (sequential, then parallel)

1. `bybit.Client.GetInstruments(ctx)` → filter:
   - `turnover24h >= min_turnover_24h_usdt`
   - `listingAge >= min_listing_age_days` (derived from instrument's `launchTime` field — requires adding `LaunchTime` to `exchange.Instrument` and ByBit mapper)
2. `GetKlines(ctx, symbol, kline_interval, kline_limit)` for all filtered symbols via worker pool (10 concurrent, ~1 req/100ms to stay within ByBit public rate limit of ~120 req/min). Errors per symbol are logged and skipped.
3. `CandleStore.Seed(symbol, candles)` for each result.
4. `bybit.Client.SubscribeTrades(ctx, allSymbols, CategoryLinear)` — WSManager handles multiplexing into ~4–5 connections.

### Per Trade Tick — CandleAggregator

```
trade arrives for symbol S at time T
  current_candle[S] exists?
    if T crosses N-minute boundary:
      flush current_candle[S] → CandleStore.Append(S, candle)
      SidewaysDetector.Evaluate(S, CandleStore.Last(S, bb_period+1))
        → compute BB(period=bb_period): upper, lower, mid
        → bb_width = (upper - lower) / mid
        → IsSideways = bb_width <= bb_width_threshold
        → SidewaysState[S] = {IsSideways, Upper=upper, Lower=lower, Mid=mid}
      start new current_candle[S] with this trade
    else:
      update current_candle[S]: High=max, Low=min, Close=price, Volume+=qty
```

### Per Trade Tick — Engine

**Entry check** (only if `SidewaysState[S].IsSideways == true`):
```
half_range = (Upper - Lower) / 2
zone_size  = half_range * entry_zone_pct

Long signal:  price <= Lower + zone_size  → side=LONG,  TP=Upper, SL=Lower*(1-sl_buf)
Short signal: price >= Upper - zone_size  → side=SHORT, TP=Lower, SL=Upper*(1+sl_buf)

sl_buf = stop_loss_pct / 100 (price beyond the BB boundary)

Guard conditions:
  - PositionManager.Count() < max_positions
  - PositionManager.HasOpen(symbol) == false
```

On signal: place market order via `bybit.Client.CreateOrder` → on success: `SidewaysPosition` inserted to DB with `Status=OPEN`, added to `PositionManager`.

**TP/SL check** (for every open position):
```
pos = PositionManager.FindBySymbol(symbol)
if pos != nil:
  LONG:  price >= pos.TakeProfit → close (CLOSED_TP)
         price <= pos.StopLoss   → close (CLOSED_SL)
  SHORT: price <= pos.TakeProfit → close (CLOSED_TP)
         price >= pos.StopLoss   → close (CLOSED_SL)
```

On close: place market CloseOrder → update `SidewaysPosition.Status` + `ClosePrice` in DB → `PositionManager.Remove(symbol)`.

---

## Configuration

New section in `config.yaml`:

```yaml
sideways_bot:
  max_positions:          3       # max concurrent open positions
  position_size_usdt:     50.0    # fixed USDT per position
  take_profit_pct:        2.0     # % gain to close with profit
  stop_loss_pct:          1.5     # % beyond BB boundary to trigger stop (e.g. for LONG: SL = Lower * (1 - 0.015))
  kline_interval:         "15"    # candle size in minutes (5 / 15 / 60)
  kline_limit:            96      # candles to load at bootstrap
  min_turnover_24h_usdt:  5000000 # filter: min 24h volume in USDT
  min_listing_age_days:   90      # filter: min days since listing
  bb_period:              20      # Bollinger Bands period
  bb_width_threshold:     0.04    # (upper-lower)/mid <= this → sideways
  entry_zone_pct:         0.25    # enter if price within bottom/top 25% of range
  leverage:               1       # leverage to set on ByBit before opening
```

Config struct added as `SidewaysBotConfig` field in `config.ExchangeConfig` (or top-level `Config`).

---

## Database Model

```go
// SidewaysPosition records a single range-trade lifecycle.
type SidewaysPosition struct {
    ID           uuid.UUID       `gorm:"type:uuid;primary_key;default:uuidv7()"`
    Symbol       string          `gorm:"type:text;not null"`
    Side         string          `gorm:"type:text;not null"`       // LONG / SHORT
    EntryPrice   decimal.Decimal `gorm:"type:decimal(28,12);not null"`
    ClosePrice   decimal.Decimal `gorm:"type:decimal(28,12)"`
    Quantity     decimal.Decimal `gorm:"type:decimal(28,12);not null"`
    TakeProfit   decimal.Decimal `gorm:"type:decimal(28,12);not null"`
    StopLoss     decimal.Decimal `gorm:"type:decimal(28,12);not null"`
    Status       string          `gorm:"type:text;not null;default:'OPEN'"`
    OpenOrderID  uuid.UUID       `gorm:"type:uuid"`
    CloseOrderID uuid.UUID       `gorm:"type:uuid"`
    CreatedAt    time.Time       `gorm:"type:timestamptz;default:now()"`
    UpdatedAt    time.Time       `gorm:"type:timestamptz"`
}
```

Status values: `OPEN`, `CLOSED_TP`, `CLOSED_SL`.

Migration: goose SQL file in `internal/storage/migrations/`.

---

## Error Handling

| Scenario | Behaviour |
|---|---|
| GetKlines fails for symbol | Log warn, skip symbol, continue bootstrap |
| WS disconnect | WSManager reconnects; CandleStore history preserved; current incomplete candle discarded |
| Duplicate signal (position already open) | PositionManager guard prevents double-entry |
| CreateOrder fails | Log error, no position created, symbol eligible for next signal |
| CloseOrder fails | Retry once; on second failure log error with `HasErrors=true` on Order record |
| Config `max_positions` reached | Signals suppressed until a position closes |

---

## What Is NOT in Scope

- Limit order entry/exit (market orders only)
- Dynamic candle-aggregation catch-up after WS reconnect (current candle resets)
- Notification/alerting (no Telegram integration)
- HTTP API / dashboard for this bot
- Multi-exchange support (ByBit only)
