// Package moex API client
package moex

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

const baseURL = "https://iss.moex.com/iss"

// APIClient is an api client for the MOEX API.
type APIClient struct {
	httpClient *http.Client
}

// NewMOEXApiClient creates a new instance of ApiClient.
func NewMOEXApiClient() *APIClient {
	return &APIClient{
		httpClient: &http.Client{},
	}
}

// ISS возвращает данные в column-oriented виде: {"candles": {"columns": [...], "data": [[...], [...]]}}
type block struct {
	Columns []string `json:"columns"`
	Data    [][]any  `json:"data"`
}

func (c *APIClient) get(ctx context.Context, path string, q url.Values) (*map[string]block, error) {
	q.Set("iss.meta", "off")
	u := fmt.Sprintf("%s%s.json?%s", baseURL, path, q.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	var out map[string]block

	if resp.StatusCode != http.StatusOK {
		return &out, fmt.Errorf("unexpected status: %s", resp.Status)
	}

	err = json.NewDecoder(resp.Body).Decode(&out)
	if err != nil {
		return &out, err
	}
	return &out, err
}
