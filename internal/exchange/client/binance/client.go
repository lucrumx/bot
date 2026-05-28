// Package binance provides a minimal client for Binance Futures API.
package binance

import (
	"net/http"
	"time"
)

const (
	// BaseURL is the base URL for Binance Futures API
	BaseURL = "https://fapi.binance.com"
)

// Client represents a Binance Futures API client.
type Client struct {
	exchangeName string
	baseURL      string
	http         *http.Client
}

// NewClient creates a new Binance Futures client.
func NewClient() *Client {
	return &Client{
		exchangeName: "Binance",
		baseURL:      BaseURL,
		http: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

// GetExchangeName returns the exchange name.
func (c *Client) GetExchangeName() string {
	return c.exchangeName
}
