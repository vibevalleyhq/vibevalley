package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

const deepSeekDefaultBaseURL = "https://api.deepseek.com"

// BalanceEntry describes a single currency balance reported by DeepSeek's /user/balance endpoint.
type BalanceEntry struct {
	Currency        string  `json:"currency"`
	TotalBalance    float64 `json:"total_balance"`
	GrantedBalance  float64 `json:"granted_balance"`
	ToppedUpBalance float64 `json:"topped_up_balance"`
}

// UnmarshalJSON accepts both numeric and string-encoded floating point balances.
func (b *BalanceEntry) UnmarshalJSON(data []byte) error {
	var raw struct {
		Currency        string          `json:"currency"`
		TotalBalance    json.RawMessage `json:"total_balance"`
		GrantedBalance  json.RawMessage `json:"granted_balance"`
		ToppedUpBalance json.RawMessage `json:"topped_up_balance"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	total, err := unmarshalFlexFloat(raw.TotalBalance, true)
	if err != nil {
		return fmt.Errorf("total_balance: %w", err)
	}
	granted, err := unmarshalFlexFloat(raw.GrantedBalance, false)
	if err != nil {
		return fmt.Errorf("granted_balance: %w", err)
	}
	toppedUp, err := unmarshalFlexFloat(raw.ToppedUpBalance, false)
	if err != nil {
		return fmt.Errorf("topped_up_balance: %w", err)
	}
	b.Currency = raw.Currency
	b.TotalBalance = total
	b.GrantedBalance = granted
	b.ToppedUpBalance = toppedUp
	return nil
}

func unmarshalFlexFloat(raw json.RawMessage, required bool) (float64, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		if required {
			return 0, errors.New("missing required float field")
		}
		return 0, nil
	}
	var n float64
	if err := json.Unmarshal(raw, &n); err == nil {
		return n, nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil {
			return 0, err
		}
		return parsed, nil
	}
	return 0, fmt.Errorf("expected number or numeric string, got %s", trimmed)
}

// AccountBalance is returned by DeepSeek's /user/balance endpoint.
type AccountBalance struct {
	IsAvailable  bool           `json:"is_available"`
	BalanceInfos []BalanceEntry `json:"balance_infos"`
}

// OpenAiClient wraps OpenAiCompatClient with the DeepSeek dialect and balance lookup.
type OpenAiClient struct {
	compat *OpenAiCompatClient
}

// NewDeepSeekClient constructs an OpenAiClient targeting https://api.deepseek.com.
func NewDeepSeekClient(key KeyFunc) *OpenAiClient {
	return NewOpenAiClient(deepSeekDefaultBaseURL, key)
}

// NewOpenAiClient constructs an OpenAiClient targeting baseURL using the DeepSeek dialect.
func NewOpenAiClient(baseURL string, key KeyFunc) *OpenAiClient {
	return &OpenAiClient{
		compat: NewOpenAiCompatClient(baseURL, DialectDeepSeek, key),
	}
}

// WithRetry configures the retry policy and returns c for chaining.
func (c *OpenAiClient) WithRetry(policy RetryPolicy) *OpenAiClient {
	c.compat.WithRetry(policy)
	return c
}

// WithHTTPClient overrides the underlying HTTP client and returns c for chaining.
func (c *OpenAiClient) WithHTTPClient(client *http.Client) *OpenAiClient {
	c.compat.WithHTTPClient(client)
	return c
}

// FetchBalance queries GET {baseURL}/user/balance with Bearer authentication.
func (c *OpenAiClient) FetchBalance(ctx context.Context) (*AccountBalance, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	key, err := c.compat.base.ResolveKey(ctx)
	if err != nil {
		return nil, err
	}
	url := c.compat.base.BaseURL + "/user/balance"
	headers := []HeaderPair{
		{Key: "Authorization", Value: "Bearer " + key},
	}
	var bal AccountBalance
	if err := c.compat.base.GetJSON(ctx, url, headers, &bal); err != nil {
		return nil, err
	}
	return &bal, nil
}

// Complete implements ModelClient by delegating to the underlying OpenAiCompatClient.
func (c *OpenAiClient) Complete(ctx context.Context, req *ChatRequest, on func(Delta)) (*Completion, error) {
	return c.compat.Complete(ctx, req, on)
}

// RequestBody encodes req as a DeepSeek wire JSON payload.
func RequestBody(req *ChatRequest) json.RawMessage {
	return CompatRequestBody(DialectDeepSeek, req)
}
