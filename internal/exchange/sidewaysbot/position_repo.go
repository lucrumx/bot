package sidewaysbot

import (
	"fmt"
	"time"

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

// UpdateClosed sets close_price, status, close_order_id for the given id.
func (r *PositionRepo) UpdateClosed(id uuid.UUID, closePrice decimal.Decimal, status string, closeOrderID uuid.UUID) error {
	result := r.db.Model(&models.SidewaysPosition{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"close_price":    closePrice,
			"status":         status,
			"close_order_id": closeOrderID,
			"updated_at":     time.Now(),
		})
	if result.Error != nil {
		return fmt.Errorf("PositionRepo.UpdateClosed: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("PositionRepo.UpdateClosed: no row found for id %s", id)
	}
	return nil
}
