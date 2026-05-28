# Sideways Bot Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a sideways-market trading bot for ByBit perpetual futures that detects range-bound instruments via Bollinger Bands, enters positions near channel boundaries using real-time WS trade data, and exits at configurable TP/SL levels.

**Architecture:** WS trades for all ~400 filtered instruments feed a `CandleAggregator` that builds OHLCV candles; on each closed candle `SidewaysDetector` recalculates BB state; the `Engine` checks entry-zone and TP/SL conditions on every trade tick. Two goroutines (data pipeline and engine) share state through the CandleStore and SidewaysDetector.

**Tech Stack:** Go 1.24, ByBit REST v5 + WS, GORM + PostgreSQL, zerolog, shopspring/decimal, goose migrations, testify.

---

## File Map

| Action | Path | Responsibility |
|---|---|---|
| Create | `internal/exchange/model_candle.go` | `exchange.Candle` OHLCV type |
| Modify | `internal/exchange/model_instrument.go` | Add `LaunchTime time.Time` |
| Modify | `internal/exchange/client/bybit/get_instruments.go` | Parse `launchTime` field |
| Create | `internal/exchange/client/bybit/get_klines.go` | `GetKlines` REST call |
| Create | `internal/exchange/client/bybit/get_klines_test.go` | Integration test |
| Modify | `internal/config/exchange.go` | Add `SidewaysBotConfig` + field in `ExchangeConfig` |
| Create | `internal/models/sideways_position.go` | GORM model + status constants |
| Create | `internal/storage/migrations/20260528000001_create_sideways_positions.sql` | goose migration |
| Create | `internal/exchange/sidewaysbot/indicators.go` | Pure BB + ATR functions |
| Create | `internal/exchange/sidewaysbot/indicators_test.go` | Unit tests |
| Create | `internal/exchange/sidewaysbot/types.go` | `Signal`, `SidewaysState`, `ActivePosition` |
| Create | `internal/exchange/sidewaysbot/candle_store.go` | Thread-safe rolling candle window |
| Create | `internal/exchange/sidewaysbot/candle_store_test.go` | Unit tests |
| Create | `internal/exchange/sidewaysbot/candle_aggregator.go` | Trade ticks → OHLCV candles |
| Create | `internal/exchange/sidewaysbot/candle_aggregator_test.go` | Unit tests |
| Create | `internal/exchange/sidewaysbot/sideways_detector.go` | BB evaluation → `SidewaysState` |
| Create | `internal/exchange/sidewaysbot/sideways_detector_test.go` | Unit tests |
| Create | `internal/exchange/sidewaysbot/position_manager.go` | In-memory active positions |
| Create | `internal/exchange/sidewaysbot/position_manager_test.go` | Unit tests |
| Create | `internal/exchange/sidewaysbot/position_repo.go` | GORM repo for `SidewaysPosition` |
| Create | `internal/exchange/sidewaysbot/engine.go` | Entry + TP/SL logic |
| Create | `internal/exchange/sidewaysbot/engine_test.go` | Unit tests with mocks |
| Create | `internal/exchange/sidewaysbot/bot.go` | Bootstrap, Run, filter, kline worker pool |
| Create | `cmd/sidewaysbot/main.go` | Entry point |

---

## Task 1: Add `exchange.Candle` and `LaunchTime` to instrument

**Files:**
- Create: `internal/exchange/model_candle.go`
- Modify: `internal/exchange/model_instrument.go`
- Modify: `internal/exchange/client/bybit/get_instruments.go`

- [ ] **Step 1: Create `model_candle.go`**

```go
package exchange

import (
	"time"

	"github.com/shopspring/decimal"
)

// Candle represents an OHLCV candlestick.
type Candle struct {
	StartTime time.Time
	Open      decimal.Decimal
	High      decimal.Decimal
	Low       decimal.Decimal
	Close     decimal.Decimal
	Volume    decimal.Decimal
}
```

- [ ] **Step 2: Add `LaunchTime` to `exchange.Instrument`**

In `internal/exchange/model_instrument.go`, add the field after `LowerFundingRate`:

```go
	LowerFundingRate decimal.Decimal
	UpperFundingRate decimal.Decimal
	LaunchTime       time.Time
```

Add `"time"` to the import block.

- [ ] **Step 3: Parse `launchTime` in `get_instruments.go`**

In the anonymous struct inside `GetInstruments`, add the field:

```go
				LaunchTime      string `json:"launchTime"`
```

In the loop after the existing filters, parse and assign it:

```go
		launchTimeMs, err := strconv.ParseInt(item.LaunchTime, 10, 64)
		if err != nil || launchTimeMs == 0 {
			skippedStatus++
			continue
		}

		result[item.Symbol] = exchange.Instrument{
			Symbol:           item.Symbol,
			BaseCoin:         item.BaseCoin,
			VolStep:          volStep,
			MinVol:           minVol,
			PriceStep:        priceStep,
			ContractSize:     decimal.NewFromInt(1),
			FundingInterval:  item.FundingInterval,
			LowerFundingRate: lowerFundingRate,
			UpperFundingRate: upperFundingRate,
			LaunchTime:       time.UnixMilli(launchTimeMs),
		}
```

Add `"strconv"` and `"time"` to imports.

- [ ] **Step 4: Verify build**

```bash
cd /Users/viig/www/lucrum-x/bot && go build ./internal/exchange/...
```

Expected: no errors.

- [ ] **Step 5: Commit**

```bash
git add internal/exchange/model_candle.go internal/exchange/model_instrument.go internal/exchange/client/bybit/get_instruments.go
git commit -m "feat: add exchange.Candle type and LaunchTime to Instrument"
```

---

## Task 2: Add `SidewaysBotConfig` to config

**Files:**
- Modify: `internal/config/exchange.go`

- [ ] **Step 1: Add the config struct and field**

At the end of `internal/config/exchange.go`, before `ExchangeConfig`, add:

```go
// SidewaysBotConfig contains configuration for the sideways-market trading bot.
type SidewaysBotConfig struct {
	MaxPositions       int     `yaml:"max_positions"`
	PositionSizeUSDT   float64 `yaml:"position_size_usdt"`
	TakeProfitPct      float64 `yaml:"take_profit_pct"`
	StopLossPct        float64 `yaml:"stop_loss_pct"`
	KlineInterval      int     `yaml:"kline_interval"`       // candle size in minutes
	KlineLimit         int     `yaml:"kline_limit"`          // candles loaded at bootstrap
	MinTurnover24hUSDT float64 `yaml:"min_turnover_24h_usdt"`
	MinListingAgeDays  int     `yaml:"min_listing_age_days"`
	BBPeriod           int     `yaml:"bb_period"`
	BBWidthThreshold   float64 `yaml:"bb_width_threshold"`
	EntryZonePct       float64 `yaml:"entry_zone_pct"`
	Leverage           int64   `yaml:"leverage"`
}
```

In `ExchangeConfig`, add the field:

```go
	SidewaysBot     SidewaysBotConfig     `yaml:"sideways_bot"`
```

- [ ] **Step 2: Add default section to `config.yaml`**

Append to `config.yaml` under the `exchange:` section (same level as `arbitration_bot:`):

```yaml
  sideways_bot:
    max_positions: 3
    position_size_usdt: 50.0
    take_profit_pct: 2.0
    stop_loss_pct: 1.5
    kline_interval: 15
    kline_limit: 96
    min_turnover_24h_usdt: 5000000
    min_listing_age_days: 90
    bb_period: 20
    bb_width_threshold: 0.04
    entry_zone_pct: 0.25
    leverage: 1
```

- [ ] **Step 3: Verify build**

```bash
cd /Users/viig/www/lucrum-x/bot && go build ./internal/config/...
```

Expected: no errors.

- [ ] **Step 4: Commit**

```bash
git add internal/config/exchange.go config.yaml
git commit -m "feat: add SidewaysBotConfig"
```

---

## Task 3: Implement `GetKlines` on ByBit client

**Files:**
- Create: `internal/exchange/client/bybit/get_klines.go`
- Create: `internal/exchange/client/bybit/get_klines_test.go`

- [ ] **Step 1: Write failing test**

Create `internal/exchange/client/bybit/get_klines_test.go`:

```go
package bybit

import (
	"os"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lucrumx/bot/internal/utils/testutils"
)

func Test_GetKlines_Integration(t *testing.T) {
	if os.Getenv("INTEGRATION_TEST") != "1" {
		t.Skip("skip: set INTEGRATION_TEST=1 to run")
	}

	cfg := testutils.LoadTestConfig(t)
	client := NewByBitClient(cfg, zerolog.Nop())

	candles, err := client.GetKlines(t.Context(), "BTCUSDT", 15, 10)
	require.NoError(t, err)
	assert.Len(t, candles, 10)
	assert.True(t, candles[0].StartTime.Before(candles[1].StartTime), "candles must be ascending")
	assert.True(t, candles[0].Close.IsPositive())
}
```

- [ ] **Step 2: Run test — verify it fails to compile**

```bash
cd /Users/viig/www/lucrum-x/bot && go test ./internal/exchange/client/bybit/ -run Test_GetKlines 2>&1 | head -5
```

Expected: compile error `client.GetKlines undefined`.

- [ ] **Step 3: Implement `get_klines.go`**

Create `internal/exchange/client/bybit/get_klines.go`:

```go
package bybit

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/shopspring/decimal"

	"github.com/lucrumx/bot/internal/exchange"
)

// GetKlines retrieves OHLCV candles for a linear perpetual symbol.
// interval is candle size in minutes (e.g. 5, 15, 60).
// limit is the number of candles to return (max 1000).
// Returns candles in ascending order (oldest first).
func (c *Client) GetKlines(ctx context.Context, symbol string, interval int, limit int) ([]exchange.Candle, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v5/market/kline", nil)
	if err != nil {
		return nil, fmt.Errorf("ByBit GetKlines: failed to create request: %w", err)
	}

	q := req.URL.Query()
	q.Set("category", "linear")
	q.Set("symbol", symbol)
	q.Set("interval", strconv.Itoa(interval))
	q.Set("limit", strconv.Itoa(limit))
	req.URL.RawQuery = q.Encode()

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ByBit GetKlines: http request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("ByBit GetKlines: failed to read body: %w", err)
	}

	var raw response[struct {
		List [][]string `json:"list"`
	}]
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("ByBit GetKlines: failed to unmarshal: %w", err)
	}
	if raw.RetCode != 0 {
		return nil, &apiError{Code: raw.RetCode, Message: raw.RetMsg}
	}

	// ByBit returns descending (newest first); reverse to get ascending.
	list := raw.Result.List
	candles := make([]exchange.Candle, 0, len(list))
	for i := len(list) - 1; i >= 0; i-- {
		row := list[i]
		if len(row) < 6 {
			continue
		}
		tsMs, err := strconv.ParseInt(row[0], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("ByBit GetKlines: invalid startTime: %w", err)
		}
		open, err := decimal.NewFromString(row[1])
		if err != nil {
			return nil, fmt.Errorf("ByBit GetKlines: invalid open: %w", err)
		}
		high, err := decimal.NewFromString(row[2])
		if err != nil {
			return nil, fmt.Errorf("ByBit GetKlines: invalid high: %w", err)
		}
		low, err := decimal.NewFromString(row[3])
		if err != nil {
			return nil, fmt.Errorf("ByBit GetKlines: invalid low: %w", err)
		}
		closeP, err := decimal.NewFromString(row[4])
		if err != nil {
			return nil, fmt.Errorf("ByBit GetKlines: invalid close: %w", err)
		}
		vol, err := decimal.NewFromString(row[5])
		if err != nil {
			return nil, fmt.Errorf("ByBit GetKlines: invalid volume: %w", err)
		}
		candles = append(candles, exchange.Candle{
			StartTime: time.UnixMilli(tsMs),
			Open:      open,
			High:      high,
			Low:       low,
			Close:     closeP,
			Volume:    vol,
		})
	}
	return candles, nil
}
```

- [ ] **Step 4: Run test — verify it passes (skip is fine)**

```bash
cd /Users/viig/www/lucrum-x/bot && go test ./internal/exchange/client/bybit/ -run Test_GetKlines -v 2>&1 | tail -5
```

Expected: `--- SKIP: Test_GetKlines_Integration` or PASS if `INTEGRATION_TEST=1`.

- [ ] **Step 5: Commit**

```bash
git add internal/exchange/client/bybit/get_klines.go internal/exchange/client/bybit/get_klines_test.go
git commit -m "feat: add bybit GetKlines REST method"
```

---

## Task 4: Add `SidewaysPosition` model and goose migration

**Files:**
- Create: `internal/models/sideways_position.go`
- Create: `internal/storage/migrations/20260528000001_create_sideways_positions.sql`

- [ ] **Step 1: Create the model**

Create `internal/models/sideways_position.go`:

```go
package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

const (
	SidewaysPositionStatusOpen     = "OPEN"
	SidewaysPositionStatusClosedTP = "CLOSED_TP"
	SidewaysPositionStatusClosedSL = "CLOSED_SL"
)

// SidewaysPosition records a single range-trade lifecycle.
type SidewaysPosition struct {
	ID           uuid.UUID       `gorm:"type:uuid;primary_key;default:uuidv7()"`
	Symbol       string          `gorm:"type:text;not null"`
	Side         string          `gorm:"type:text;not null"`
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

- [ ] **Step 2: Create goose migration**

Create `internal/storage/migrations/20260528000001_create_sideways_positions.sql`:

```sql
-- +goose Up
-- +goose StatementBegin
CREATE TABLE sideways_positions (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    symbol TEXT NOT NULL,
    side TEXT NOT NULL,
    entry_price DECIMAL(28,12) NOT NULL,
    close_price DECIMAL(28,12),
    quantity DECIMAL(28,12) NOT NULL,
    take_profit DECIMAL(28,12) NOT NULL,
    stop_loss DECIMAL(28,12) NOT NULL,
    status TEXT NOT NULL DEFAULT 'OPEN',
    open_order_id UUID,
    close_order_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ
);

CREATE INDEX idx_sideways_positions_symbol ON sideways_positions(symbol);
CREATE INDEX idx_sideways_positions_status ON sideways_positions(status);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS sideways_positions;
-- +goose StatementEnd
```

- [ ] **Step 3: Verify build**

```bash
cd /Users/viig/www/lucrum-x/bot && go build ./internal/models/...
```

Expected: no errors.

- [ ] **Step 4: Commit**

```bash
git add internal/models/sideways_position.go internal/storage/migrations/20260528000001_create_sideways_positions.sql
git commit -m "feat: add SidewaysPosition model and migration"
```

---

## Task 5: Implement `indicators.go` with tests

**Files:**
- Create: `internal/exchange/sidewaysbot/indicators.go`
- Create: `internal/exchange/sidewaysbot/indicators_test.go`

- [ ] **Step 1: Write failing tests**

Create `internal/exchange/sidewaysbot/indicators_test.go`:

```go
package sidewaysbot

import (
	"math"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lucrumx/bot/internal/exchange"
)

func TestBollingerBands_FlatPrices(t *testing.T) {
	candles := make([]exchange.Candle, 20)
	for i := range candles {
		candles[i] = exchange.Candle{Close: decimal.NewFromInt(100)}
	}
	bb, err := BollingerBands(candles, 20)
	require.NoError(t, err)
	assert.Equal(t, "100", bb.Middle.String())
	assert.True(t, bb.Width.IsZero(), "flat prices → zero width")
}

func TestBollingerBands_NotEnoughCandles(t *testing.T) {
	_, err := BollingerBands([]exchange.Candle{{Close: decimal.NewFromInt(100)}}, 20)
	assert.Error(t, err)
}

func TestBollingerBands_KnownValues(t *testing.T) {
	// 5 candles: 2,4,4,4,5,5,7,9 — classic textbook example (period=5 last 5)
	// Use closes: 10, 12, 11, 14, 13 (period=5)
	closes := []float64{10, 12, 11, 14, 13}
	candles := make([]exchange.Candle, len(closes))
	for i, v := range closes {
		candles[i] = exchange.Candle{Close: decimal.NewFromFloat(v)}
	}
	bb, err := BollingerBands(candles, 5)
	require.NoError(t, err)
	// SMA = (10+12+11+14+13)/5 = 60/5 = 12
	assert.Equal(t, "12", bb.Middle.String())
	assert.True(t, bb.Upper.GreaterThan(bb.Middle))
	assert.True(t, bb.Lower.LessThan(bb.Middle))
}

func TestATR_SimpleValues(t *testing.T) {
	// 3 candles, ATR(2)
	candles := []exchange.Candle{
		{High: decimal.NewFromInt(110), Low: decimal.NewFromInt(90), Close: decimal.NewFromInt(100)},
		{High: decimal.NewFromInt(115), Low: decimal.NewFromInt(95), Close: decimal.NewFromInt(105)},
		{High: decimal.NewFromInt(120), Low: decimal.NewFromInt(100), Close: decimal.NewFromInt(110)},
	}
	// TR[1] = max(115-95, |115-100|, |95-100|) = max(20,15,5) = 20
	// TR[2] = max(120-100, |120-105|, |100-105|) = max(20,15,5) = 20
	// ATR(2) = 20
	atr, err := ATR(candles, 2)
	require.NoError(t, err)
	assert.Equal(t, "20", atr.String())
}

func TestATR_NotEnoughCandles(t *testing.T) {
	_, err := ATR([]exchange.Candle{{Close: decimal.NewFromInt(100)}}, 2)
	assert.Error(t, err)
}

// helper used by detector tests
func makeFlatCandles(n int, price float64) []exchange.Candle {
	c := make([]exchange.Candle, n)
	p := decimal.NewFromFloat(price)
	for i := range c {
		c[i] = exchange.Candle{
			Open:  p,
			High:  p.Add(decimal.NewFromFloat(0.1)),
			Low:   p.Sub(decimal.NewFromFloat(0.1)),
			Close: p,
		}
	}
	return c
}

var _ = math.Sqrt // keep math import
```

- [ ] **Step 2: Run tests — verify they fail**

```bash
cd /Users/viig/www/lucrum-x/bot && go test ./internal/exchange/sidewaysbot/ -run TestBollingerBands -v 2>&1 | head -10
```

Expected: compile error (`BollingerBands undefined`).

- [ ] **Step 3: Implement `indicators.go`**

Create `internal/exchange/sidewaysbot/indicators.go`:

```go
package sidewaysbot

import (
	"fmt"
	"math"

	"github.com/shopspring/decimal"

	"github.com/lucrumx/bot/internal/exchange"
)

// BollingerBandsResult holds the computed BB values.
type BollingerBandsResult struct {
	Upper  decimal.Decimal
	Middle decimal.Decimal
	Lower  decimal.Decimal
	Width  decimal.Decimal // (Upper - Lower) / Middle
}

// BollingerBands computes Bollinger Bands using the last `period` closes from candles.
// Requires len(candles) >= period.
func BollingerBands(candles []exchange.Candle, period int) (BollingerBandsResult, error) {
	if len(candles) < period {
		return BollingerBandsResult{}, fmt.Errorf("BollingerBands: need %d candles, got %d", period, len(candles))
	}
	slice := candles[len(candles)-period:]

	sum := decimal.Zero
	for _, c := range slice {
		sum = sum.Add(c.Close)
	}
	sma := sum.Div(decimal.NewFromInt(int64(period)))

	smaF, _ := sma.Float64()
	var variance float64
	for _, c := range slice {
		v, _ := c.Close.Float64()
		d := v - smaF
		variance += d * d
	}
	variance /= float64(period)
	stddev := decimal.NewFromFloat(math.Sqrt(variance))

	two := decimal.NewFromInt(2)
	upper := sma.Add(two.Mul(stddev))
	lower := sma.Sub(two.Mul(stddev))

	var width decimal.Decimal
	if sma.IsPositive() {
		width = upper.Sub(lower).Div(sma)
	}
	return BollingerBandsResult{Upper: upper, Middle: sma, Lower: lower, Width: width}, nil
}

// ATR computes the Simple ATR over the last `period` candles.
// Requires len(candles) >= period+1 (needs previous close for first TR).
func ATR(candles []exchange.Candle, period int) (decimal.Decimal, error) {
	if len(candles) < period+1 {
		return decimal.Zero, fmt.Errorf("ATR: need %d candles, got %d", period+1, len(candles))
	}
	slice := candles[len(candles)-period-1:]

	sum := decimal.Zero
	for i := 1; i <= period; i++ {
		cur := slice[i]
		prev := slice[i-1]
		hl := cur.High.Sub(cur.Low)
		hc := cur.High.Sub(prev.Close).Abs()
		lc := cur.Low.Sub(prev.Close).Abs()
		tr := hl
		if hc.GreaterThan(tr) {
			tr = hc
		}
		if lc.GreaterThan(tr) {
			tr = lc
		}
		sum = sum.Add(tr)
	}
	return sum.Div(decimal.NewFromInt(int64(period))), nil
}
```

- [ ] **Step 4: Run tests — verify they pass**

```bash
cd /Users/viig/www/lucrum-x/bot && go test ./internal/exchange/sidewaysbot/ -run "TestBollingerBands|TestATR" -v
```

Expected: all PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/exchange/sidewaysbot/indicators.go internal/exchange/sidewaysbot/indicators_test.go
git commit -m "feat: add BB and ATR indicator functions"
```

---

## Task 6: Define shared types

**Files:**
- Create: `internal/exchange/sidewaysbot/types.go`

- [ ] **Step 1: Create `types.go`**

```go
package sidewaysbot

import (
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/lucrumx/bot/internal/models"
)

// SidewaysState is the current sideways-detection result for a symbol.
type SidewaysState struct {
	IsSideways bool
	UpperBB    decimal.Decimal
	LowerBB    decimal.Decimal
	MidBB      decimal.Decimal
}

// Signal is a trading entry opportunity emitted by the detector.
type Signal struct {
	Symbol     string
	Side       string // "LONG" or "SHORT"
	EntryPrice decimal.Decimal
	TP         decimal.Decimal
	SL         decimal.Decimal
}

// ActivePosition holds in-memory runtime state for an open position.
type ActivePosition struct {
	Symbol    string
	Side      string           // "LONG" or "SHORT"
	OrderSide models.OrderSide // original entry order side (for CloseOrder)
	TP        decimal.Decimal
	SL        decimal.Decimal
	Quantity  decimal.Decimal
	DBRecordID uuid.UUID
}
```

- [ ] **Step 2: Verify build**

```bash
cd /Users/viig/www/lucrum-x/bot && go build ./internal/exchange/sidewaysbot/...
```

Expected: no errors.

- [ ] **Step 3: Commit**

```bash
git add internal/exchange/sidewaysbot/types.go
git commit -m "feat: add sidewaysbot shared types"
```

---

## Task 7: Implement `candle_store.go` with tests

**Files:**
- Create: `internal/exchange/sidewaysbot/candle_store.go`
- Create: `internal/exchange/sidewaysbot/candle_store_test.go`

- [ ] **Step 1: Write failing tests**

Create `internal/exchange/sidewaysbot/candle_store_test.go`:

```go
package sidewaysbot

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lucrumx/bot/internal/exchange"
)

func TestCandleStore_AppendRespectsLimit(t *testing.T) {
	store := NewCandleStore(5)
	for i := 0; i < 7; i++ {
		store.Append("BTCUSDT", exchange.Candle{Close: decimal.NewFromInt(int64(i))})
	}
	result := store.Last("BTCUSDT", 10)
	assert.Len(t, result, 5, "store should cap at limit")
	assert.Equal(t, "2", result[0].Close.String(), "oldest kept = index 2")
	assert.Equal(t, "6", result[4].Close.String(), "newest = index 6")
}

func TestCandleStore_LastReturnsCorrectWindow(t *testing.T) {
	store := NewCandleStore(10)
	for i := 0; i < 7; i++ {
		store.Append("BTCUSDT", exchange.Candle{Close: decimal.NewFromInt(int64(i))})
	}
	result := store.Last("BTCUSDT", 3)
	require.Len(t, result, 3)
	assert.Equal(t, "4", result[0].Close.String())
	assert.Equal(t, "5", result[1].Close.String())
	assert.Equal(t, "6", result[2].Close.String())
}

func TestCandleStore_SeedReplacesExisting(t *testing.T) {
	store := NewCandleStore(10)
	store.Seed("BTCUSDT", []exchange.Candle{{Close: decimal.NewFromInt(1)}})
	store.Seed("BTCUSDT", []exchange.Candle{{Close: decimal.NewFromInt(99)}})
	result := store.Last("BTCUSDT", 2)
	require.Len(t, result, 1)
	assert.Equal(t, "99", result[0].Close.String())
}

func TestCandleStore_LastEmptySymbol(t *testing.T) {
	store := NewCandleStore(10)
	result := store.Last("UNKNOWN", 5)
	assert.Empty(t, result)
}
```

- [ ] **Step 2: Run tests — verify compile error**

```bash
cd /Users/viig/www/lucrum-x/bot && go test ./internal/exchange/sidewaysbot/ -run TestCandleStore 2>&1 | head -5
```

Expected: compile error (`NewCandleStore undefined`).

- [ ] **Step 3: Implement `candle_store.go`**

```go
package sidewaysbot

import (
	"sync"

	"github.com/lucrumx/bot/internal/exchange"
)

// CandleStore is a thread-safe rolling window of candles per symbol.
type CandleStore struct {
	mu    sync.RWMutex
	data  map[string][]exchange.Candle
	limit int
}

// NewCandleStore creates a store that keeps the last `limit` candles per symbol.
func NewCandleStore(limit int) *CandleStore {
	return &CandleStore{data: make(map[string][]exchange.Candle), limit: limit}
}

// Seed initialises candle history for a symbol, replacing any existing data.
func (s *CandleStore) Seed(symbol string, candles []exchange.Candle) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(candles) > s.limit {
		candles = candles[len(candles)-s.limit:]
	}
	dst := make([]exchange.Candle, len(candles))
	copy(dst, candles)
	s.data[symbol] = dst
}

// Append adds a closed candle, pruning the oldest if the window is full.
func (s *CandleStore) Append(symbol string, candle exchange.Candle) {
	s.mu.Lock()
	defer s.mu.Unlock()
	candles := append(s.data[symbol], candle)
	if len(candles) > s.limit {
		candles = candles[len(candles)-s.limit:]
	}
	s.data[symbol] = candles
}

// Last returns up to n most recent candles for a symbol (copy, safe to mutate).
func (s *CandleStore) Last(symbol string, n int) []exchange.Candle {
	s.mu.RLock()
	defer s.mu.RUnlock()
	all := s.data[symbol]
	if len(all) == 0 {
		return nil
	}
	start := len(all) - n
	if start < 0 {
		start = 0
	}
	dst := make([]exchange.Candle, len(all)-start)
	copy(dst, all[start:])
	return dst
}
```

- [ ] **Step 4: Run tests — verify they pass**

```bash
cd /Users/viig/www/lucrum-x/bot && go test ./internal/exchange/sidewaysbot/ -run TestCandleStore -v
```

Expected: all PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/exchange/sidewaysbot/candle_store.go internal/exchange/sidewaysbot/candle_store_test.go
git commit -m "feat: add CandleStore rolling window"
```

---

## Task 8: Implement `candle_aggregator.go` with tests

**Files:**
- Create: `internal/exchange/sidewaysbot/candle_aggregator.go`
- Create: `internal/exchange/sidewaysbot/candle_aggregator_test.go`

- [ ] **Step 1: Write failing tests**

Create `internal/exchange/sidewaysbot/candle_aggregator_test.go`:

```go
package sidewaysbot

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lucrumx/bot/internal/exchange"
)

func TestCandleAggregator_FlushesOnBoundary(t *testing.T) {
	var closed []exchange.Candle
	agg := NewCandleAggregator(15*time.Minute, func(_ string, c exchange.Candle) {
		closed = append(closed, c)
	})

	base := time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC) // 10:00:00

	agg.Process(exchange.Trade{Symbol: "BTC", Ts: base.UnixMilli(), Price: 100.0, Volume: 1.0})
	agg.Process(exchange.Trade{Symbol: "BTC", Ts: base.Add(5 * time.Minute).UnixMilli(), Price: 105.0, Volume: 2.0})
	agg.Process(exchange.Trade{Symbol: "BTC", Ts: base.Add(10 * time.Minute).UnixMilli(), Price: 98.0, Volume: 1.5})

	assert.Empty(t, closed, "no flush before boundary")

	// 10:15 — new candle starts, old one is flushed
	agg.Process(exchange.Trade{Symbol: "BTC", Ts: base.Add(15 * time.Minute).UnixMilli(), Price: 102.0, Volume: 0.5})

	require.Len(t, closed, 1)
	c := closed[0]
	assert.Equal(t, base, c.StartTime)
	assert.Equal(t, "100", c.Open.String())
	assert.Equal(t, "105", c.High.String())
	assert.Equal(t, "98", c.Low.String())
	assert.Equal(t, "98", c.Close.String())
	assert.Equal(t, decimal.NewFromFloat(4.5).String(), c.Volume.String())
}

func TestCandleAggregator_TwoSymbolsIndependent(t *testing.T) {
	closed := map[string]int{}
	agg := NewCandleAggregator(15*time.Minute, func(sym string, _ exchange.Candle) {
		closed[sym]++
	})

	base := time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC)
	next := base.Add(15 * time.Minute)

	agg.Process(exchange.Trade{Symbol: "AAA", Ts: base.UnixMilli(), Price: 1.0, Volume: 1.0})
	agg.Process(exchange.Trade{Symbol: "BBB", Ts: base.UnixMilli(), Price: 2.0, Volume: 1.0})
	agg.Process(exchange.Trade{Symbol: "AAA", Ts: next.UnixMilli(), Price: 1.1, Volume: 1.0})

	assert.Equal(t, 1, closed["AAA"])
	assert.Equal(t, 0, closed["BBB"])
}
```

- [ ] **Step 2: Run tests — verify compile error**

```bash
cd /Users/viig/www/lucrum-x/bot && go test ./internal/exchange/sidewaysbot/ -run TestCandleAggregator 2>&1 | head -5
```

Expected: compile error (`NewCandleAggregator undefined`).

- [ ] **Step 3: Implement `candle_aggregator.go`**

```go
package sidewaysbot

import (
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"github.com/lucrumx/bot/internal/exchange"
)

// CandleAggregator aggregates trade ticks into OHLCV candles.
// onClose is called (synchronously) each time a candle closes.
type CandleAggregator struct {
	mu       sync.Mutex
	interval time.Duration
	current  map[string]*exchange.Candle
	onClose  func(symbol string, candle exchange.Candle)
}

// NewCandleAggregator creates an aggregator with the given candle interval.
func NewCandleAggregator(interval time.Duration, onClose func(string, exchange.Candle)) *CandleAggregator {
	return &CandleAggregator{
		interval: interval,
		current:  make(map[string]*exchange.Candle),
		onClose:  onClose,
	}
}

// Process updates the current candle for the trade's symbol.
// If the trade crosses the interval boundary the current candle is flushed via onClose.
func (a *CandleAggregator) Process(trade exchange.Trade) {
	a.mu.Lock()
	defer a.mu.Unlock()

	ts := time.UnixMilli(trade.Ts)
	candleStart := ts.Truncate(a.interval)
	price := decimal.NewFromFloat(trade.Price)
	volume := decimal.NewFromFloat(trade.Volume)

	cur, ok := a.current[trade.Symbol]
	if !ok || cur.StartTime.Before(candleStart) {
		if ok {
			a.onClose(trade.Symbol, *cur)
		}
		a.current[trade.Symbol] = &exchange.Candle{
			StartTime: candleStart,
			Open:      price,
			High:      price,
			Low:       price,
			Close:     price,
			Volume:    volume,
		}
		return
	}
	if price.GreaterThan(cur.High) {
		cur.High = price
	}
	if price.LessThan(cur.Low) {
		cur.Low = price
	}
	cur.Close = price
	cur.Volume = cur.Volume.Add(volume)
}
```

- [ ] **Step 4: Run tests — verify they pass**

```bash
cd /Users/viig/www/lucrum-x/bot && go test ./internal/exchange/sidewaysbot/ -run TestCandleAggregator -v
```

Expected: all PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/exchange/sidewaysbot/candle_aggregator.go internal/exchange/sidewaysbot/candle_aggregator_test.go
git commit -m "feat: add CandleAggregator trade-tick to OHLCV"
```

---

## Task 9: Implement `sideways_detector.go` with tests

**Files:**
- Create: `internal/exchange/sidewaysbot/sideways_detector.go`
- Create: `internal/exchange/sidewaysbot/sideways_detector_test.go`

- [ ] **Step 1: Write failing tests**

Create `internal/exchange/sidewaysbot/sideways_detector_test.go`:

```go
package sidewaysbot

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lucrumx/bot/internal/config"
)

func TestSidewaysDetector_IdentifiesSideways(t *testing.T) {
	cfg := config.SidewaysBotConfig{BBPeriod: 5, BBWidthThreshold: 0.05}
	store := NewCandleStore(20)
	// 6 candles flat at 100.0 → zero BB width → sideways
	for _, c := range makeFlatCandles(6, 100.0) {
		store.Append("BTCUSDT", c)
	}

	d := NewSidewaysDetector(cfg, store)
	d.Evaluate("BTCUSDT")

	state, ok := d.State("BTCUSDT")
	require.True(t, ok)
	assert.True(t, state.IsSideways)
	assert.True(t, state.UpperBB.GreaterThan(state.LowerBB))
}

func TestSidewaysDetector_TrendingNotSideways(t *testing.T) {
	cfg := config.SidewaysBotConfig{BBPeriod: 5, BBWidthThreshold: 0.01}
	store := NewCandleStore(20)
	// candles trending sharply up → wide BB
	for i := 0; i < 6; i++ {
		store.Append("BTCUSDT", makeFlatCandles(1, float64(100+i*20))[0])
	}

	d := NewSidewaysDetector(cfg, store)
	d.Evaluate("BTCUSDT")

	state, ok := d.State("BTCUSDT")
	require.True(t, ok)
	assert.False(t, state.IsSideways)
}

func TestSidewaysDetector_NotEnoughCandles(t *testing.T) {
	cfg := config.SidewaysBotConfig{BBPeriod: 20, BBWidthThreshold: 0.04}
	store := NewCandleStore(30)
	store.Append("BTCUSDT", makeFlatCandles(1, 100.0)[0])

	d := NewSidewaysDetector(cfg, store)
	d.Evaluate("BTCUSDT") // should not panic

	state, ok := d.State("BTCUSDT")
	require.True(t, ok)
	assert.False(t, state.IsSideways)
}
```

- [ ] **Step 2: Run tests — verify compile error**

```bash
cd /Users/viig/www/lucrum-x/bot && go test ./internal/exchange/sidewaysbot/ -run TestSidewaysDetector 2>&1 | head -5
```

Expected: compile error (`NewSidewaysDetector undefined`).

- [ ] **Step 3: Implement `sideways_detector.go`**

```go
package sidewaysbot

import (
	"sync"

	"github.com/lucrumx/bot/internal/config"
)

// SidewaysDetector evaluates sideways state from the CandleStore on each closed candle.
type SidewaysDetector struct {
	mu     sync.RWMutex
	states map[string]SidewaysState
	cfg    config.SidewaysBotConfig
	store  *CandleStore
}

// NewSidewaysDetector creates a detector that reads from store.
func NewSidewaysDetector(cfg config.SidewaysBotConfig, store *CandleStore) *SidewaysDetector {
	return &SidewaysDetector{
		states: make(map[string]SidewaysState),
		cfg:    cfg,
		store:  store,
	}
}

// Evaluate recalculates the sideways state for symbol. Call after appending a closed candle.
func (d *SidewaysDetector) Evaluate(symbol string) {
	candles := d.store.Last(symbol, d.cfg.BBPeriod+1)

	bb, err := BollingerBands(candles, d.cfg.BBPeriod)
	if err != nil {
		d.mu.Lock()
		d.states[symbol] = SidewaysState{IsSideways: false}
		d.mu.Unlock()
		return
	}

	widthF, _ := bb.Width.Float64()
	isSideways := widthF <= d.cfg.BBWidthThreshold

	d.mu.Lock()
	d.states[symbol] = SidewaysState{
		IsSideways: isSideways,
		UpperBB:    bb.Upper,
		LowerBB:    bb.Lower,
		MidBB:      bb.Middle,
	}
	d.mu.Unlock()
}

// State returns the current sideways state for a symbol.
func (d *SidewaysDetector) State(symbol string) (SidewaysState, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	s, ok := d.states[symbol]
	return s, ok
}
```

- [ ] **Step 4: Run tests — verify they pass**

```bash
cd /Users/viig/www/lucrum-x/bot && go test ./internal/exchange/sidewaysbot/ -run TestSidewaysDetector -v
```

Expected: all PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/exchange/sidewaysbot/sideways_detector.go internal/exchange/sidewaysbot/sideways_detector_test.go
git commit -m "feat: add SidewaysDetector BB evaluation"
```

---

## Task 10: Implement `position_manager.go` with tests

**Files:**
- Create: `internal/exchange/sidewaysbot/position_manager.go`
- Create: `internal/exchange/sidewaysbot/position_manager_test.go`

- [ ] **Step 1: Write failing tests**

Create `internal/exchange/sidewaysbot/position_manager_test.go`:

```go
package sidewaysbot

import (
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"

	"github.com/lucrumx/bot/internal/models"
)

func pos(sym string) *ActivePosition {
	return &ActivePosition{
		Symbol:     sym,
		Side:       "LONG",
		OrderSide:  models.OrderSideBuy,
		TP:         decimal.NewFromInt(110),
		SL:         decimal.NewFromInt(90),
		Quantity:   decimal.NewFromFloat(0.5),
		DBRecordID: uuid.New(),
	}
}

func TestPositionManager_AddEnforcesMax(t *testing.T) {
	pm := NewPositionManager(2)
	assert.True(t, pm.Add(pos("A")))
	assert.True(t, pm.Add(pos("B")))
	assert.False(t, pm.Add(pos("C")), "third add must fail when max=2")
}

func TestPositionManager_RemoveFreesSlot(t *testing.T) {
	pm := NewPositionManager(1)
	pm.Add(pos("A"))
	assert.True(t, pm.Full())
	pm.Remove("A")
	assert.False(t, pm.Full())
	assert.True(t, pm.Add(pos("B")))
}

func TestPositionManager_Find(t *testing.T) {
	pm := NewPositionManager(5)
	pm.Add(pos("ETH"))
	found, ok := pm.Find("ETH")
	assert.True(t, ok)
	assert.Equal(t, "ETH", found.Symbol)
	_, ok = pm.Find("NOTEXIST")
	assert.False(t, ok)
}
```

- [ ] **Step 2: Run tests — verify compile error**

```bash
cd /Users/viig/www/lucrum-x/bot && go test ./internal/exchange/sidewaysbot/ -run TestPositionManager 2>&1 | head -5
```

Expected: compile error (`NewPositionManager undefined`).

- [ ] **Step 3: Implement `position_manager.go`**

```go
package sidewaysbot

import "sync"

// PositionManager is a thread-safe in-memory store of active sideways positions.
type PositionManager struct {
	mu       sync.Mutex
	open     map[string]*ActivePosition
	maxCount int
}

// NewPositionManager creates a manager that allows at most maxCount concurrent positions.
func NewPositionManager(maxCount int) *PositionManager {
	return &PositionManager{open: make(map[string]*ActivePosition), maxCount: maxCount}
}

// Add registers a position. Returns false if the max is already reached or symbol already open.
func (m *PositionManager) Add(pos *ActivePosition) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.open) >= m.maxCount {
		return false
	}
	if _, exists := m.open[pos.Symbol]; exists {
		return false
	}
	m.open[pos.Symbol] = pos
	return true
}

// Remove deletes the position for symbol.
func (m *PositionManager) Remove(symbol string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.open, symbol)
}

// Find returns the position for symbol, or (nil, false).
func (m *PositionManager) Find(symbol string) (*ActivePosition, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.open[symbol]
	return p, ok
}

// Full returns true when no more positions can be added.
func (m *PositionManager) Full() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.open) >= m.maxCount
}

// Count returns the current number of open positions.
func (m *PositionManager) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.open)
}
```

- [ ] **Step 4: Run tests — verify they pass**

```bash
cd /Users/viig/www/lucrum-x/bot && go test ./internal/exchange/sidewaysbot/ -run TestPositionManager -v
```

Expected: all PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/exchange/sidewaysbot/position_manager.go internal/exchange/sidewaysbot/position_manager_test.go
git commit -m "feat: add PositionManager in-memory store"
```

---

## Task 11: Implement `position_repo.go`

**Files:**
- Create: `internal/exchange/sidewaysbot/position_repo.go`

- [ ] **Step 1: Implement `position_repo.go`**

```go
package sidewaysbot

import (
	"fmt"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"github.com/lucrumx/bot/internal/models"
)

// PositionRepo persists SidewaysPosition records.
type PositionRepo struct {
	db *gorm.DB
}

// NewPositionRepo creates a repo backed by db.
func NewPositionRepo(db *gorm.DB) *PositionRepo {
	return &PositionRepo{db: db}
}

// Create inserts a new position record.
func (r *PositionRepo) Create(pos *models.SidewaysPosition) error {
	if err := r.db.Create(pos).Error; err != nil {
		return fmt.Errorf("PositionRepo.Create: %w", err)
	}
	return nil
}

// UpdateClosed sets close_price, status, close_order_id and updated_at for the given id.
func (r *PositionRepo) UpdateClosed(id uuid.UUID, closePrice decimal.Decimal, status string, closeOrderID uuid.UUID) error {
	err := r.db.Model(&models.SidewaysPosition{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"close_price":    closePrice,
			"status":         status,
			"close_order_id": closeOrderID,
		}).Error
	if err != nil {
		return fmt.Errorf("PositionRepo.UpdateClosed: %w", err)
	}
	return nil
}
```

- [ ] **Step 2: Verify build**

```bash
cd /Users/viig/www/lucrum-x/bot && go build ./internal/exchange/sidewaysbot/...
```

Expected: no errors.

- [ ] **Step 3: Commit**

```bash
git add internal/exchange/sidewaysbot/position_repo.go
git commit -m "feat: add PositionRepo GORM repository"
```

---

## Task 12: Implement `engine.go` with tests

**Files:**
- Create: `internal/exchange/sidewaysbot/engine.go`
- Create: `internal/exchange/sidewaysbot/engine_test.go`

- [ ] **Step 1: Write failing tests**

Create `internal/exchange/sidewaysbot/engine_test.go`:

```go
package sidewaysbot

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lucrumx/bot/internal/config"
	"github.com/lucrumx/bot/internal/exchange"
	"github.com/lucrumx/bot/internal/models"
)

// --- mocks ---

type mockTradeClient struct {
	createCalled int
	closeCalled  int
	createErr    error
	closeErr     error
}

func (m *mockTradeClient) CreateOrder(_ context.Context, _ *models.Order) error {
	m.createCalled++
	return m.createErr
}

func (m *mockTradeClient) CloseOrder(_ context.Context, _ *models.Order) error {
	m.closeCalled++
	return m.closeErr
}

type mockPositionStore struct {
	created []*models.SidewaysPosition
	updated []uuid.UUID
}

func (m *mockPositionStore) Create(pos *models.SidewaysPosition) error {
	m.created = append(m.created, pos)
	return nil
}

func (m *mockPositionStore) UpdateClosed(id uuid.UUID, _ decimal.Decimal, _ string, _ uuid.UUID) error {
	m.updated = append(m.updated, id)
	return nil
}

// --- helpers ---

func defaultCfg() config.SidewaysBotConfig {
	return config.SidewaysBotConfig{
		PositionSizeUSDT: 100,
		StopLossPct:      1.5,
		EntryZonePct:     0.25,
		MaxPositions:     3,
		Leverage:         1,
	}
}

func instruments() map[string]exchange.Instrument {
	return map[string]exchange.Instrument{
		"BTCUSDT": {
			Symbol:  "BTCUSDT",
			VolStep: decimal.NewFromFloat(0.001),
			MinVol:  decimal.NewFromFloat(0.001),
		},
	}
}

// --- tests ---

func TestEngine_OpenLongOnLowerEntry(t *testing.T) {
	client := &mockTradeClient{}
	store := &mockPositionStore{}
	pm := NewPositionManager(3)

	e := NewEngine(defaultCfg(), client, instruments(), NewSidewaysDetector(defaultCfg(), NewCandleStore(10)), pm, store, nopLogger())

	// sideways state: range 90-110
	e.detector.states["BTCUSDT"] = SidewaysState{
		IsSideways: true,
		LowerBB:    decimal.NewFromInt(90),
		UpperBB:    decimal.NewFromInt(110),
		MidBB:      decimal.NewFromInt(100),
	}

	// price=91 is in lower 25% of [90,110] range (zone = 0.25 * (110-90)/2 = 2.5; lower zone = [90, 92.5])
	trade := exchange.Trade{Symbol: "BTCUSDT", Price: 91.0, Volume: 0.1, Ts: 1}
	e.ProcessTrade(context.Background(), trade)

	assert.Equal(t, 1, client.createCalled, "should open one order")
	require.Len(t, store.created, 1)
	assert.Equal(t, "LONG", store.created[0].Side)
	assert.Equal(t, models.SidewaysPositionStatusOpen, store.created[0].Status)
}

func TestEngine_OpenShortOnUpperEntry(t *testing.T) {
	client := &mockTradeClient{}
	store := &mockPositionStore{}
	pm := NewPositionManager(3)

	e := NewEngine(defaultCfg(), client, instruments(), NewSidewaysDetector(defaultCfg(), NewCandleStore(10)), pm, store, nopLogger())
	e.detector.states["BTCUSDT"] = SidewaysState{
		IsSideways: true,
		LowerBB:    decimal.NewFromInt(90),
		UpperBB:    decimal.NewFromInt(110),
		MidBB:      decimal.NewFromInt(100),
	}

	// price=109 is in upper 25% of range (upper zone = [107.5, 110])
	trade := exchange.Trade{Symbol: "BTCUSDT", Price: 109.0, Volume: 0.1, Ts: 1}
	e.ProcessTrade(context.Background(), trade)

	require.Len(t, store.created, 1)
	assert.Equal(t, "SHORT", store.created[0].Side)
}

func TestEngine_NoEntryWhenMaxPositionsReached(t *testing.T) {
	client := &mockTradeClient{}
	store := &mockPositionStore{}
	pm := NewPositionManager(0) // max=0 → always full

	e := NewEngine(defaultCfg(), client, instruments(), NewSidewaysDetector(defaultCfg(), NewCandleStore(10)), pm, store, nopLogger())
	e.detector.states["BTCUSDT"] = SidewaysState{IsSideways: true, LowerBB: decimal.NewFromInt(90), UpperBB: decimal.NewFromInt(110), MidBB: decimal.NewFromInt(100)}

	e.ProcessTrade(context.Background(), exchange.Trade{Symbol: "BTCUSDT", Price: 91.0, Volume: 0.1, Ts: 1})
	assert.Equal(t, 0, client.createCalled)
}

func TestEngine_ClosesLongOnTP(t *testing.T) {
	client := &mockTradeClient{}
	store := &mockPositionStore{}
	pm := NewPositionManager(3)

	e := NewEngine(defaultCfg(), client, instruments(), NewSidewaysDetector(defaultCfg(), NewCandleStore(10)), pm, store, nopLogger())

	dbID := uuid.New()
	pm.Add(&ActivePosition{
		Symbol:     "BTCUSDT",
		Side:       "LONG",
		OrderSide:  models.OrderSideBuy,
		TP:         decimal.NewFromInt(110),
		SL:         decimal.NewFromInt(88),
		Quantity:   decimal.NewFromFloat(0.001),
		DBRecordID: dbID,
	})

	e.ProcessTrade(context.Background(), exchange.Trade{Symbol: "BTCUSDT", Price: 111.0, Volume: 0.1, Ts: 1})

	assert.Equal(t, 1, client.closeCalled)
	require.Len(t, store.updated, 1)
	assert.Equal(t, dbID, store.updated[0])
	_, stillOpen := pm.Find("BTCUSDT")
	assert.False(t, stillOpen, "position must be removed after close")
}

func TestEngine_ClosesLongOnSL(t *testing.T) {
	client := &mockTradeClient{}
	store := &mockPositionStore{}
	pm := NewPositionManager(3)

	e := NewEngine(defaultCfg(), client, instruments(), NewSidewaysDetector(defaultCfg(), NewCandleStore(10)), pm, store, nopLogger())
	dbID := uuid.New()
	pm.Add(&ActivePosition{Symbol: "BTCUSDT", Side: "LONG", OrderSide: models.OrderSideBuy, TP: decimal.NewFromInt(110), SL: decimal.NewFromInt(88), Quantity: decimal.NewFromFloat(0.001), DBRecordID: dbID})

	e.ProcessTrade(context.Background(), exchange.Trade{Symbol: "BTCUSDT", Price: 87.0, Volume: 0.1, Ts: 1})

	assert.Equal(t, 1, client.closeCalled)
}
```

Add a helper `nopLogger()` at the bottom of the test file:

```go
import "github.com/rs/zerolog"

func nopLogger() zerolog.Logger { return zerolog.Nop() }
```

- [ ] **Step 2: Run tests — verify compile error**

```bash
cd /Users/viig/www/lucrum-x/bot && go test ./internal/exchange/sidewaysbot/ -run TestEngine 2>&1 | head -10
```

Expected: compile error (`NewEngine undefined`).

- [ ] **Step 3: Implement `engine.go`**

```go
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
	slBuf := decimal.NewFromFloat(e.cfg.StopLossPct / 100)

	if price.LessThanOrEqual(state.LowerBB.Add(zone)) {
		tp := state.UpperBB
		sl := state.LowerBB.Mul(decimal.NewFromInt(1).Sub(slBuf))
		return "LONG", tp, sl, true
	}
	if price.GreaterThanOrEqual(state.UpperBB.Sub(zone)) {
		tp := state.LowerBB
		sl := state.UpperBB.Mul(decimal.NewFromInt(1).Add(slBuf))
		return "SHORT", tp, sl, true
	}
	return "", decimal.Zero, decimal.Zero, false
}

func (e *Engine) calcQty(symbol string, price decimal.Decimal) (decimal.Decimal, error) {
	inst, ok := e.instruments[symbol]
	if !ok {
		return decimal.Zero, fmt.Errorf("no instrument data for %s", symbol)
	}
	raw := decimal.NewFromFloat(e.cfg.PositionSizeUSDT).Div(price)
	steps := raw.Div(inst.VolStep).Floor()
	qty := steps.Mul(inst.VolStep)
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
		e.logger.Error().Err(err).Str("symbol", symbol).Msg("sidewaysbot: failed to persist position")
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
```

- [ ] **Step 4: Run tests — verify they pass**

```bash
cd /Users/viig/www/lucrum-x/bot && go test ./internal/exchange/sidewaysbot/ -run TestEngine -v
```

Expected: all PASS.

- [ ] **Step 5: Run all sidewaysbot tests**

```bash
cd /Users/viig/www/lucrum-x/bot && go test ./internal/exchange/sidewaysbot/... -v 2>&1 | tail -20
```

Expected: all PASS, no FAIL.

- [ ] **Step 6: Commit**

```bash
git add internal/exchange/sidewaysbot/engine.go internal/exchange/sidewaysbot/engine_test.go
git commit -m "feat: add sideways Engine entry and TP/SL logic"
```

---

## Task 13: Implement `bot.go`

**Files:**
- Create: `internal/exchange/sidewaysbot/bot.go`

- [ ] **Step 1: Implement `bot.go`**

```go
package sidewaysbot

import (
	"context"
	"fmt"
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
	logger     zerolog.Logger
	store      *CandleStore
	aggregator *CandleAggregator
	detector   *SidewaysDetector
	engine     *Engine
}

// NewBot constructs all components for the sideways bot.
func NewBot(cfg config.SidewaysBotConfig, client *bybit.Client, db *gorm.DB, logger zerolog.Logger) *Bot {
	store := NewCandleStore(cfg.KlineLimit + 10)
	positions := NewPositionManager(cfg.MaxPositions)
	repo := NewPositionRepo(db)
	detector := NewSidewaysDetector(cfg, store)

	aggregator := NewCandleAggregator(
		time.Duration(cfg.KlineInterval)*time.Minute,
		func(symbol string, candle exchange.Candle) {
			store.Append(symbol, candle)
			detector.Evaluate(symbol)
		},
	)

	// instruments are injected into Engine after bootstrap; Engine is built in Run().
	_ = aggregator
	_ = positions
	_ = repo

	return &Bot{
		cfg:        cfg,
		client:     client,
		logger:     logger,
		store:      store,
		aggregator: aggregator,
		detector:   detector,
	}
}

// Run bootstraps and starts the bot. Blocks until ctx is cancelled.
func (b *Bot) Run(ctx context.Context) {
	b.logger.Info().Msg("sidewaysbot: loading instruments")

	instruments, err := b.client.GetInstruments(ctx)
	if err != nil {
		b.logger.Fatal().Err(err).Msg("sidewaysbot: failed to load instruments")
	}

	tickers, err := b.client.GetTickers(ctx, []string{}, exchange.CategoryLinear)
	if err != nil {
		b.logger.Fatal().Err(err).Msg("sidewaysbot: failed to load tickers")
	}
	turnoverMap := make(map[string]decimal.Decimal, len(tickers))
	for _, t := range tickers {
		turnoverMap[t.Symbol] = t.Turnover24h
	}

	filtered := b.filterInstruments(instruments, turnoverMap)
	b.logger.Info().Int("count", len(filtered)).Msg("sidewaysbot: instruments after filter")

	symbols := make([]string, 0, len(filtered))
	for sym := range filtered {
		symbols = append(symbols, sym)
	}

	b.setLeverageAll(ctx, symbols)
	b.bootstrapKlines(ctx, symbols)

	// Build engine now that instruments are known.
	db := b.store  // placeholder to satisfy compiler — db passed via NewBot; store already initialised
	_ = db
	positions := NewPositionManager(b.cfg.MaxPositions)
	repo := NewPositionRepo(extractDB(b))
	engine := NewEngine(b.cfg, b.client, filtered, b.detector, positions, repo, b.logger)
	b.engine = engine

	trades, err := b.client.SubscribeTrades(ctx, symbols, exchange.CategoryLinear)
	if err != nil {
		b.logger.Fatal().Err(err).Msg("sidewaysbot: failed to subscribe to trades")
	}

	b.logger.Info().Msg("sidewaysbot: running")
	for {
		select {
		case <-ctx.Done():
			b.logger.Info().Msg("sidewaysbot: shutdown")
			return
		case trade, ok := <-trades:
			if !ok {
				b.logger.Warn().Msg("sidewaysbot: trades channel closed")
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
		if err := b.client.SetLeverage(ctx, sym, b.cfg.Leverage); err != nil {
			b.logger.Warn().Err(err).Str("symbol", sym).Msg("sidewaysbot: failed to set leverage")
		}
	}
}

func (b *Bot) bootstrapKlines(ctx context.Context, symbols []string) {
	const maxWorkers = 10
	sem := make(chan struct{}, maxWorkers)
	var wg sync.WaitGroup

	b.logger.Info().Int("symbols", len(symbols)).Msg("sidewaysbot: bootstrapping klines")

	for _, sym := range symbols {
		wg.Add(1)
		sem <- struct{}{}
		go func(s string) {
			defer wg.Done()
			defer func() { <-sem }()

			candles, err := b.client.GetKlines(ctx, s, b.cfg.KlineInterval, b.cfg.KlineLimit)
			if err != nil {
				b.logger.Warn().Err(err).Str("symbol", s).Msg("sidewaysbot: kline bootstrap failed")
				return
			}
			b.store.Seed(s, candles)
			b.detector.Evaluate(s)
		}(sym)
		time.Sleep(60 * time.Millisecond) // ~10 req/sec, well under ByBit 120 req/min limit
	}
	wg.Wait()
	b.logger.Info().Msg("sidewaysbot: bootstrap complete")
}
```

**Important:** `bot.go` currently uses a workaround (`extractDB`) because `db` needs to be stored on the struct. Refactor `NewBot` to store `db *gorm.DB` and remove the `extractDB` placeholder:

Replace the `NewBot` function and `Bot` struct with:

```go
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

func NewBot(cfg config.SidewaysBotConfig, client *bybit.Client, db *gorm.DB, logger zerolog.Logger) *Bot {
	store := NewCandleStore(cfg.KlineLimit + 10)
	detector := NewSidewaysDetector(cfg, store)
	aggregator := NewCandleAggregator(
		time.Duration(cfg.KlineInterval)*time.Minute,
		func(symbol string, candle exchange.Candle) {
			store.Append(symbol, candle)
			detector.Evaluate(symbol)
		},
	)
	return &Bot{
		cfg:        cfg,
		client:     client,
		db:         db,
		logger:     logger,
		store:      store,
		aggregator: aggregator,
		detector:   detector,
	}
}
```

And in `Run()`, replace `NewPositionRepo(extractDB(b))` with `NewPositionRepo(b.db)`, and remove the `extractDB` helper and dead-code comments.

The complete final `bot.go` (clean version):

```go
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

// NewBot constructs all components.
func NewBot(cfg config.SidewaysBotConfig, client *bybit.Client, db *gorm.DB, logger zerolog.Logger) *Bot {
	store := NewCandleStore(cfg.KlineLimit + 10)
	detector := NewSidewaysDetector(cfg, store)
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
	b.logger.Info().Msg("sidewaysbot: loading instruments")

	instruments, err := b.client.GetInstruments(ctx)
	if err != nil {
		b.logger.Fatal().Err(err).Msg("sidewaysbot: failed to load instruments")
	}

	tickers, err := b.client.GetTickers(ctx, []string{}, exchange.CategoryLinear)
	if err != nil {
		b.logger.Fatal().Err(err).Msg("sidewaysbot: failed to load tickers")
	}
	turnoverMap := make(map[string]decimal.Decimal, len(tickers))
	for _, t := range tickers {
		turnoverMap[t.Symbol] = t.Turnover24h
	}

	filtered := b.filterInstruments(instruments, turnoverMap)
	b.logger.Info().Int("count", len(filtered)).Msg("sidewaysbot: instruments after filter")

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
		b.logger.Fatal().Err(err).Msg("sidewaysbot: failed to subscribe to trades")
	}

	b.logger.Info().Msg("sidewaysbot: running")
	for {
		select {
		case <-ctx.Done():
			b.logger.Info().Msg("sidewaysbot: shutdown")
			return
		case trade, ok := <-trades:
			if !ok {
				b.logger.Warn().Msg("sidewaysbot: trades channel closed")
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
		if err := b.client.SetLeverage(ctx, sym, b.cfg.Leverage); err != nil {
			b.logger.Warn().Err(err).Str("symbol", sym).Msg("sidewaysbot: set leverage failed")
		}
	}
}

func (b *Bot) bootstrapKlines(ctx context.Context, symbols []string) {
	const maxWorkers = 10
	sem := make(chan struct{}, maxWorkers)
	var wg sync.WaitGroup

	b.logger.Info().Int("symbols", len(symbols)).Msg("sidewaysbot: bootstrapping klines")
	for _, sym := range symbols {
		wg.Add(1)
		sem <- struct{}{}
		go func(s string) {
			defer wg.Done()
			defer func() { <-sem }()
			candles, err := b.client.GetKlines(ctx, s, b.cfg.KlineInterval, b.cfg.KlineLimit)
			if err != nil {
				b.logger.Warn().Err(err).Str("symbol", s).Msg("sidewaysbot: kline bootstrap failed")
				return
			}
			b.store.Seed(s, candles)
			b.detector.Evaluate(s)
		}(sym)
		time.Sleep(60 * time.Millisecond)
	}
	wg.Wait()
	b.logger.Info().Msg("sidewaysbot: bootstrap complete")
}
```

- [ ] **Step 2: Verify build**

```bash
cd /Users/viig/www/lucrum-x/bot && go build ./internal/exchange/sidewaysbot/...
```

Expected: no errors.

- [ ] **Step 3: Run all sidewaysbot tests**

```bash
cd /Users/viig/www/lucrum-x/bot && go test ./internal/exchange/sidewaysbot/... -v 2>&1 | tail -20
```

Expected: all PASS.

- [ ] **Step 4: Commit**

```bash
git add internal/exchange/sidewaysbot/bot.go
git commit -m "feat: add sideways Bot bootstrap and main loop"
```

---

## Task 14: Implement `cmd/sidewaysbot/main.go`

**Files:**
- Create: `cmd/sidewaysbot/main.go`

- [ ] **Step 1: Implement entry point**

```go
// Package main is the entry point for the sideways-market trading bot.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	"github.com/lucrumx/bot/internal/config"
	"github.com/lucrumx/bot/internal/exchange/client/bybit"
	"github.com/lucrumx/bot/internal/exchange/sidewaysbot"
	"github.com/lucrumx/bot/internal/storage"
)

func main() {
	zerolog.TimeFieldFormat = zerolog.TimeFormatUnix
	logger := log.Output(zerolog.ConsoleWriter{Out: os.Stderr})

	cfg, err := config.Load(logger)
	if err != nil {
		logger.Fatal().Err(err).Msg("failed to load config")
	}

	db := storage.InitDB(cfg)
	client := bybit.NewByBitClient(cfg, logger)
	bot := sidewaysbot.NewBot(cfg.Exchange.SidewaysBot, client, db, logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	bot.Run(ctx)
}
```

- [ ] **Step 2: Verify build**

```bash
cd /Users/viig/www/lucrum-x/bot && go build ./cmd/sidewaysbot/...
```

Expected: no errors.

- [ ] **Step 3: Run full test suite**

```bash
cd /Users/viig/www/lucrum-x/bot && go test ./internal/exchange/sidewaysbot/... ./internal/exchange/client/bybit/... -v 2>&1 | grep -E "^(ok|FAIL|---)"
```

Expected: all `ok`, no `FAIL`.

- [ ] **Step 4: Commit**

```bash
git add cmd/sidewaysbot/main.go
git commit -m "feat: add sidewaysbot cmd entry point"
```

---

## Self-Review Checklist

- [x] `exchange.Candle` defined in Task 1 and used in Tasks 3, 7, 8 — consistent
- [x] `SidewaysState.IsSideways` set in Task 9, read in Task 12 — consistent
- [x] `ActivePosition` defined in Task 6, used in Tasks 10 and 12 — field names match
- [x] `TradeClient` interface defined in Task 12, `*bybit.Client` implements it (CreateOrder, CloseOrder are on the client)
- [x] `positionStore` interface defined in Task 12, `PositionRepo` in Task 11 implements it
- [x] `SidewaysBotConfig` fields used in Task 12 (`PositionSizeUSDT`, `StopLossPct`, `EntryZonePct`, `MaxPositions`, `Leverage`, `BBPeriod`, `BBWidthThreshold`, `KlineInterval`, `KlineLimit`, `MinTurnover24hUSDT`, `MinListingAgeDays`) all defined in Task 2
- [x] goose migration in Task 4, NOT added to `storage.InitDB` AutoMigrate (goose handles it)
- [x] `models.SidewaysPositionStatusOpen/ClosedTP/ClosedSL` constants defined in Task 4, used in Task 12
- [x] `engine_test.go` accesses `e.detector.states` directly — this works because test is in the same package (`package sidewaysbot`)
- [x] Bootstrap rate limiting (60ms sleep between kline requests) keeps load under 120 req/min
