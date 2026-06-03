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
