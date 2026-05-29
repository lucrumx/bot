package bingx

import (
	"context"

	"github.com/lucrumx/bot/internal/exchange"
)

// GetPositions is not implemented for BingX.
func (c *Client) GetPositions(_ context.Context, _ exchange.Category) ([]exchange.Position, error) {
	return nil, nil
}
