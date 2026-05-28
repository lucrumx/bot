package bybit

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// SetLeverage sets buy and sell leverage for a linear perpetual symbol.
// ByBit requires both sides to be set in one-way mode.
func (c *Client) SetLeverage(ctx context.Context, symbol string, leverage int64) error {
	leverageStr := strconv.FormatInt(leverage, 10)
	payload := map[string]interface{}{
		"category":      "linear",
		"symbol":        symbol,
		"buyLeverage":   leverageStr,
		"sellLeverage":  leverageStr,
	}

	apiKey := c.cfg.Exchange.ByBit.APIKey
	recvWindow := strconv.FormatInt(c.cfg.Exchange.ByBit.RecvWindow, 10)

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("ByBit SetLeverage: failed to marshal request: %w", err)
	}
	bodyStr := string(bodyBytes)
	timestamp := strconv.FormatInt(time.Now().UnixMilli(), 10)
	signStr := timestamp + apiKey + recvWindow + bodyStr

	h := hmac.New(sha256.New, []byte(c.cfg.Exchange.ByBit.APISecret))
	h.Write([]byte(signStr))
	signature := hex.EncodeToString(h.Sum(nil))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v5/position/set-leverage", bytes.NewBuffer(bodyBytes))
	if err != nil {
		return fmt.Errorf("ByBit SetLeverage: failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-BAPI-API-KEY", apiKey)
	req.Header.Set("X-BAPI-TIMESTAMP", timestamp)
	req.Header.Set("X-BAPI-RECV-WINDOW", recvWindow)
	req.Header.Set("X-BAPI-SIGN", signature)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("ByBit SetLeverage: http request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("ByBit SetLeverage: failed to read body: %w", err)
	}

	var raw response[struct{}]
	if err := json.Unmarshal(body, &raw); err != nil {
		return fmt.Errorf("ByBit SetLeverage: failed to unmarshal: %w", err)
	}

	// ByBit returns retCode=110043 if leverage is already set to the same value — not an error.
	if raw.RetCode != 0 && raw.RetCode != 110043 {
		return fmt.Errorf("ByBit SetLeverage: code=%d msg=%s", raw.RetCode, raw.RetMsg)
	}

	return nil
}
