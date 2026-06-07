// Package finam provides a client for the Finam Trade REST API.
package finam

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

const (
	baseURL        = "https://api.finam.ru"
	requestTimeout = 10 * time.Second
)

// APIClient is a REST client for the Finam Trade API.
// It manages JWT session tokens automatically, refreshing on expiry.
type APIClient struct {
	secretKey  string
	token      string
	mu         sync.Mutex
	httpClient *http.Client
}

// NewAPIClient creates a new Finam API client.
func NewAPIClient(secretKey string) *APIClient {
	return &APIClient{
		secretKey:  secretKey,
		httpClient: &http.Client{Timeout: requestTimeout},
	}
}

// GetExchangeName returns the exchange name.
func (c *APIClient) GetExchangeName() string {
	return "MOEX"
}

// authenticate obtains a new JWT session token using the secret key.
func (c *APIClient) authenticate(ctx context.Context) error {
	body, err := json.Marshal(map[string]string{"secret": c.secretKey})
	if err != nil {
		return fmt.Errorf("marshal auth body: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/sessions", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create auth request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("auth request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("auth failed with status: %s", resp.Status)
	}

	var result struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return fmt.Errorf("decode auth response: %w", err)
	}
	if result.Token == "" {
		return fmt.Errorf("auth response missing token")
	}

	c.token = result.Token
	return nil
}

// get performs an authenticated GET request, refreshing the token on 401.
func (c *APIClient) get(ctx context.Context, path string) (*http.Response, error) {
	c.mu.Lock()
	if c.token == "" {
		if err := c.authenticate(ctx); err != nil {
			c.mu.Unlock()
			return nil, err
		}
	}
	token := c.token
	c.mu.Unlock()

	resp, err := c.doGet(ctx, path, token)
	if err != nil {
		return nil, err
	}

	// Re-authenticate on token expiry
	if resp.StatusCode == http.StatusUnauthorized {
		_ = resp.Body.Close()

		c.mu.Lock()
		if err := c.authenticate(ctx); err != nil {
			c.mu.Unlock()
			return nil, fmt.Errorf("re-authenticate: %w", err)
		}
		token = c.token
		c.mu.Unlock()

		return c.doGet(ctx, path, token)
	}

	return resp, nil
}

func (c *APIClient) doGet(ctx context.Context, path, token string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+path, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request %s: %w", path, err)
	}
	return resp, nil
}
