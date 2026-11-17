package analysis

import (
	"context"
	"errors"
)

// ErrCapability means the model or endpoint cannot serve the request.
// Callers must not downgrade the model or the endpoint.
var ErrCapability = errors.New("model capability")

// ErrIncomplete means the provider returned a truncated or invalid analysis.
var ErrIncomplete = errors.New("incomplete analysis")

// ErrNotSent means Analyze failed before any provider HTTP call.
// ModelGate releases the reservation with SettlementNotSent.
var ErrNotSent = errors.New("call not sent")

// ModelClient is the consumer port for one analysis call.
// The production implementation is openrouter.Client. Test fakes stay in _test.go.
type ModelClient interface {
	Analyze(ctx context.Context, req Request) (Response, error)
}

// Request is one analysis call. The API key is not part of this value.
type Request struct {
	AnalysisID string
	AttemptID  string
	Model      string
	Messages   []Message
	MaxTokens  int
	Schema     []byte
}

// Message is one chat turn.
type Message struct {
	Role    string
	Content string
}

// Response is a normalized provider result.
// Cost.Known false means the cost is unknown, not zero.
type Response struct {
	GenerationID   string
	RequestedModel string
	ActualModel    string
	FinishReason   string
	Content        string
	Usage          Usage
	Cost           Cost
}

// Usage holds token counts when the provider reported them.
type Usage struct {
	PromptTokens     int
	CompletionTokens int
	Known            bool
}

// Cost holds a provider cost. Amount is empty when Known is false.
type Cost struct {
	Amount string
	Known  bool
}

// ProviderError is a provider failure, including an error object on HTTP 200.
type ProviderError struct {
	Status  int
	Code    string
	Message string
}

func (e *ProviderError) Error() string {
	if e == nil {
		return ""
	}
	if e.Code == "" {
		return e.Message
	}
	return e.Code + ": " + e.Message
}
