package openrouter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/jedrz/changegraph/internal/analysis"
)

const defaultEndpoint = "https://openrouter.ai/api/v1/chat/completions"

// Config is the OpenRouter transport configuration.
// APIKey is sent only as an Authorization header.
type Config struct {
	APIKey           string
	Model            string
	Endpoint         string
	MaxResponseBytes int
}

// Client is the production analysis.ModelClient.
type Client struct {
	apiKey   string
	model    string
	endpoint string
	maxBytes int
	http     *http.Client
}

// New builds a client. client carries the timeout. A nil client is rejected.
// Endpoint defaults to OpenRouter. Overrides must be openrouter.ai or a loopback stub.
func New(cfg Config, client *http.Client) (*Client, error) {
	if client == nil {
		return nil, errors.New("http client is required")
	}
	if cfg.APIKey == "" || cfg.Model == "" {
		return nil, errors.New("api key and model are required")
	}
	endpoint := cfg.Endpoint
	if endpoint == "" {
		endpoint = defaultEndpoint
	}
	if err := allowEndpoint(endpoint); err != nil {
		return nil, err
	}
	maxBytes := cfg.MaxResponseBytes
	if maxBytes <= 0 {
		maxBytes = 1 << 20
	}
	return &Client{
		apiKey:   cfg.APIKey,
		model:    cfg.Model,
		endpoint: endpoint,
		maxBytes: maxBytes,
		http:     client,
	}, nil
}

// Analyze performs one completion. It does not retry.
func (c *Client) Analyze(ctx context.Context, req analysis.Request) (analysis.Response, error) {
	if err := ctx.Err(); err != nil {
		return analysis.Response{}, err
	}
	model := req.Model
	if model == "" {
		model = c.model
	}
	if model != c.model {
		return analysis.Response{}, analysis.ErrCapability
	}
	if len(req.Messages) == 0 {
		return analysis.Response{}, errors.New("messages are required")
	}
	schema := req.Schema
	if len(schema) == 0 {
		schema = []byte(`{"type":"object"}`)
	}
	payload := chatRequest{
		Model:     model,
		Messages:  mapMessages(req.Messages),
		MaxTokens: req.MaxTokens,
		Stream:    false,
		ResponseFormat: responseFormat{
			Type: "json_schema",
			JSONSchema: schemaBody{
				Name:   "analysis",
				Strict: true,
				Schema: schema,
			},
		},
		Provider: providerPrefs{RequireParameters: true},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return analysis.Response{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(raw))
	if err != nil {
		return analysis.Response{}, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(httpReq)
	if err != nil {
		return analysis.Response{}, err
	}
	defer resp.Body.Close()
	body, err := readLimited(resp.Body, c.maxBytes)
	if err != nil {
		return analysis.Response{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return analysis.Response{}, providerFrom(resp.StatusCode, body)
	}
	var decoded chatResponse
	if err := json.Unmarshal(body, &decoded); err != nil {
		return analysis.Response{}, err
	}
	if decoded.Error != nil {
		return analysis.Response{}, &analysis.ProviderError{
			Status:  http.StatusOK,
			Code:    decoded.Error.Code,
			Message: decoded.Error.Message,
		}
	}
	if decoded.Model != model {
		return analysis.Response{}, analysis.ErrCapability
	}
	if len(decoded.Choices) == 0 || decoded.Choices[0].FinishReason != "stop" {
		return analysis.Response{}, analysis.ErrIncomplete
	}
	content := decoded.Choices[0].Message.Content
	if !json.Valid([]byte(content)) {
		return analysis.Response{}, analysis.ErrIncomplete
	}
	out := analysis.Response{
		GenerationID:   decoded.ID,
		RequestedModel: model,
		ActualModel:    decoded.Model,
		FinishReason:   decoded.Choices[0].FinishReason,
		Content:        content,
	}
	if decoded.Usage != nil {
		out.Usage = analysis.Usage{
			PromptTokens:     decoded.Usage.PromptTokens,
			CompletionTokens: decoded.Usage.CompletionTokens,
			Known:            true,
		}
		if decoded.Usage.Cost != nil {
			out.Cost = analysis.Cost{Amount: decoded.Usage.Cost.String(), Known: true}
		}
	}
	return out, nil
}

func allowEndpoint(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return analysis.ErrCapability
	}
	switch u.Hostname() {
	case "openrouter.ai":
		if u.Scheme != "https" {
			return analysis.ErrCapability
		}
	case "127.0.0.1", "localhost":
		if u.Scheme != "http" && u.Scheme != "https" {
			return analysis.ErrCapability
		}
	default:
		return analysis.ErrCapability
	}
	return nil
}

func mapMessages(in []analysis.Message) []chatMessage {
	out := make([]chatMessage, len(in))
	for i, m := range in {
		out[i] = chatMessage{Role: m.Role, Content: m.Content}
	}
	return out
}

func readLimited(r io.Reader, n int) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, int64(n)+1))
	if err != nil {
		return nil, err
	}
	if len(b) > n {
		return nil, errors.New("response body limit")
	}
	return b, nil
}

func providerFrom(status int, body []byte) error {
	var wrap struct {
		Error *apiError `json:"error"`
	}
	if json.Unmarshal(body, &wrap) == nil && wrap.Error != nil {
		return &analysis.ProviderError{Status: status, Code: wrap.Error.Code, Message: wrap.Error.Message}
	}
	return &analysis.ProviderError{Status: status, Message: strings.TrimSpace(string(body))}
}

type chatRequest struct {
	Model          string         `json:"model"`
	Messages       []chatMessage  `json:"messages"`
	MaxTokens      int            `json:"max_tokens,omitempty"`
	Stream         bool           `json:"stream"`
	ResponseFormat responseFormat `json:"response_format"`
	Provider       providerPrefs  `json:"provider"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type responseFormat struct {
	Type       string     `json:"type"`
	JSONSchema schemaBody `json:"json_schema"`
}

type schemaBody struct {
	Name   string          `json:"name"`
	Strict bool            `json:"strict"`
	Schema json.RawMessage `json:"schema"`
}

type providerPrefs struct {
	RequireParameters bool `json:"require_parameters"`
}

type chatResponse struct {
	ID      string       `json:"id"`
	Model   string       `json:"model"`
	Choices []chatChoice `json:"choices"`
	Usage   *usageDTO    `json:"usage"`
	Error   *apiError    `json:"error"`
}

type chatChoice struct {
	FinishReason string      `json:"finish_reason"`
	Message      chatMessage `json:"message"`
}

type usageDTO struct {
	PromptTokens     int          `json:"prompt_tokens"`
	CompletionTokens int          `json:"completion_tokens"`
	Cost             *json.Number `json:"cost"`
}

type apiError struct {
	Message string `json:"message"`
	Code    string `json:"code"`
}
