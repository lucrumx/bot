package sidewaysbot

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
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
		PositionSizeUSDT:  100,
		TakeProfitPct:     2.0,
		StopLossPct:       1.5,
		EntryZonePct:      0.25,
		MaxPositions:      3,
		Leverage:          1,
		MinOrderValueUSDT: 5.0,
	}
}

func testInstruments() map[string]exchange.Instrument {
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
	detector := NewSidewaysDetector(defaultCfg(), NewCandleStore(10), zerolog.Nop())

	e := NewEngine(defaultCfg(), client, testInstruments(), detector, pm, store, zerolog.Nop())

	// inject sideways state: range 90–110
	detector.states["BTCUSDT"] = SidewaysState{
		IsSideways: true,
		LowerBB:    decimal.NewFromInt(90),
		UpperBB:    decimal.NewFromInt(110),
		MidBB:      decimal.NewFromInt(100),
	}

	// price=91 is in lower zone (zone = 0.25 * (110-90)/2 = 2.5 → lower zone [90, 92.5])
	e.ProcessTrade(context.Background(), exchange.Trade{Symbol: "BTCUSDT", Price: 91.0, Volume: 0.1, Ts: 1})

	assert.Equal(t, 1, client.createCalled)
	require.Len(t, store.created, 1)
	assert.Equal(t, "LONG", store.created[0].Side)
	assert.Equal(t, models.SidewaysPositionStatusOpen, store.created[0].Status)
}

func TestEngine_OpenShortOnUpperEntry(t *testing.T) {
	client := &mockTradeClient{}
	store := &mockPositionStore{}
	pm := NewPositionManager(3)
	detector := NewSidewaysDetector(defaultCfg(), NewCandleStore(10), zerolog.Nop())

	e := NewEngine(defaultCfg(), client, testInstruments(), detector, pm, store, zerolog.Nop())
	detector.states["BTCUSDT"] = SidewaysState{
		IsSideways: true,
		LowerBB:    decimal.NewFromInt(90),
		UpperBB:    decimal.NewFromInt(110),
		MidBB:      decimal.NewFromInt(100),
	}

	// price=109 is in upper zone ([107.5, 110])
	e.ProcessTrade(context.Background(), exchange.Trade{Symbol: "BTCUSDT", Price: 109.0, Volume: 0.1, Ts: 1})

	require.Len(t, store.created, 1)
	assert.Equal(t, "SHORT", store.created[0].Side)
}

func TestEngine_NoEntryWhenMaxPositionsReached(t *testing.T) {
	client := &mockTradeClient{}
	store := &mockPositionStore{}
	pm := NewPositionManager(0) // max=0 → always full
	detector := NewSidewaysDetector(defaultCfg(), NewCandleStore(10), zerolog.Nop())

	e := NewEngine(defaultCfg(), client, testInstruments(), detector, pm, store, zerolog.Nop())
	detector.states["BTCUSDT"] = SidewaysState{IsSideways: true, LowerBB: decimal.NewFromInt(90), UpperBB: decimal.NewFromInt(110), MidBB: decimal.NewFromInt(100)}

	e.ProcessTrade(context.Background(), exchange.Trade{Symbol: "BTCUSDT", Price: 91.0, Volume: 0.1, Ts: 1})
	assert.Equal(t, 0, client.createCalled)
}

func TestEngine_SyncPositions_DetectsClose(t *testing.T) {
	// TP/SL are now handled by the exchange. SyncPositions detects when a position
	// has been closed (disappeared from exchange position list) and updates the DB.
	client := &mockTradeClient{}
	store := &mockPositionStore{}
	pm := NewPositionManager(3)
	detector := NewSidewaysDetector(defaultCfg(), NewCandleStore(10), zerolog.Nop())

	e := NewEngine(defaultCfg(), client, testInstruments(), detector, pm, store, zerolog.Nop())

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

	// Simulate exchange returning no open positions (position was closed by TP/SL).
	e.SyncPositions([]exchange.Position{})

	require.Len(t, store.updated, 1)
	assert.Equal(t, dbID, store.updated[0])
	_, stillOpen := pm.Find("BTCUSDT")
	assert.False(t, stillOpen)
	// No manual close order needed — exchange handled it.
	assert.Equal(t, 0, client.closeCalled)
}

func TestEngine_SyncPositions_KeepsOpenPosition(t *testing.T) {
	// If exchange still reports the position open, SyncPositions does nothing.
	client := &mockTradeClient{}
	store := &mockPositionStore{}
	pm := NewPositionManager(3)
	detector := NewSidewaysDetector(defaultCfg(), NewCandleStore(10), zerolog.Nop())

	e := NewEngine(defaultCfg(), client, testInstruments(), detector, pm, store, zerolog.Nop())
	dbID := uuid.New()
	pm.Add(&ActivePosition{Symbol: "BTCUSDT", Side: "LONG", OrderSide: models.OrderSideBuy,
		TP: decimal.NewFromInt(110), SL: decimal.NewFromInt(88), Quantity: decimal.NewFromFloat(0.001), DBRecordID: dbID})

	// Exchange still reports the position open.
	e.SyncPositions([]exchange.Position{
		{Symbol: "BTCUSDT", Side: "LONG", Size: decimal.NewFromFloat(0.001)},
	})

	assert.Empty(t, store.updated)
	_, stillOpen := pm.Find("BTCUSDT")
	assert.True(t, stillOpen)
}
