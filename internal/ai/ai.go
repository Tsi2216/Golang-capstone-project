package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// Client classifies customer complaint text into operational triage categories.
type Client interface {
	Triage(ctx context.Context, text string) (category string, err error)
	TokensTotal() int64
}

// StubClient provides deterministic offline triage when AI_ENABLED is false.
type StubClient struct {
	tokens atomic.Int64
}

// NewStubClient creates an offline complaint triage client.
func NewStubClient() *StubClient {
	return &StubClient{}
}

// Triage classifies complaint text into a bounded category set.
func (c *StubClient) Triage(_ context.Context, text string) (string, error) {
	lower := strings.ToLower(text)
	c.tokens.Add(int64(len(strings.Fields(text)) + 12))

	switch {
	case strings.Contains(lower, "late") || strings.Contains(lower, "slow") || strings.Contains(lower, "cold"):
		return "late_delivery", nil
	case strings.Contains(lower, "wrong") || strings.Contains(lower, "missing"):
		return "wrong_item", nil
	case strings.Contains(lower, "charge") || strings.Contains(lower, "fee") || strings.Contains(lower, "price"):
		return "billing", nil
	case strings.Contains(lower, "spill") || strings.Contains(lower, "taste") || strings.Contains(lower, "quality"):
		return "food_quality", nil
	default:
		return "general", nil
	}
}

// TokensTotal returns accumulated triage token usage.
func (c *StubClient) TokensTotal() int64 {
	return c.tokens.Load()
}

// HTTPClient calls an OpenAI-compatible endpoint when AI_ENABLED=true.
type HTTPClient struct {
	endpoint string
	apiKey   string
	http     *http.Client
	tokens   atomic.Int64
}

// NewHTTPClient creates an API-backed triage client; apiKey must be non-empty.
func NewHTTPClient(endpoint, apiKey string) (*HTTPClient, error) {
	if strings.TrimSpace(apiKey) == "" {
		return nil, errors.New("AI_API_KEY is required when AI_ENABLED=true")
	}
	if endpoint == "" {
		endpoint = "https://api.openai.com/v1/chat/completions"
	}
	return &HTTPClient{
		endpoint: endpoint,
		apiKey:   apiKey,
		http:     &http.Client{Timeout: 5 * time.Second},
	}, nil
}

// Triage sends the complaint text for classification and returns a safe category.
func (c *HTTPClient) Triage(ctx context.Context, text string) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"model": "gpt-4o-mini",
		"messages": []map[string]string{
			{"role": "system", "content": "Classify food delivery complaint into one word: late_delivery, wrong_item, billing, food_quality, or general."},
			{"role": "user", "content": text},
		},
		"max_tokens": 16,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", errors.New("ai provider returned error status")
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			TotalTokens int64 `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", err
	}
	c.tokens.Add(parsed.Usage.TotalTokens)
	if len(parsed.Choices) == 0 {
		return "general", nil
	}
	cat := strings.TrimSpace(strings.ToLower(parsed.Choices[0].Message.Content))
	switch cat {
	case "late_delivery", "wrong_item", "billing", "food_quality", "general":
		return cat, nil
	default:
		return "general", nil
	}
}

// TokensTotal returns accumulated provider token usage.
func (c *HTTPClient) TokensTotal() int64 {
	return c.tokens.Load()
}
