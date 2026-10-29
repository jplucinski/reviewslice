package analysis

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jedrz/changegraph/internal/source"
)

// Service extracts facts through a ModelClient.
// In production the client is the result of NewModelGate.
type Service struct {
	client ModelClient
}

// NewService returns an extractor bound to client.
func NewService(client ModelClient) *Service {
	return &Service{client: client}
}

// ExtractFacts merges deterministic facts from pkg with the model response.
// Source facts are kept. The model cannot remove them or replace their values.
func (s *Service) ExtractFacts(ctx context.Context, pkg ContextPackage) (source.FactBatch, error) {
	if err := ctx.Err(); err != nil {
		return source.FactBatch{}, err
	}
	if s == nil || s.client == nil {
		return source.FactBatch{}, fmt.Errorf("model client is required")
	}
	resp, err := s.client.Analyze(ctx, extractionRequest(pkg))
	if err != nil {
		return source.FactBatch{}, err
	}
	if resp.FinishReason != "" && resp.FinishReason != "stop" {
		return source.FactBatch{}, ErrIncomplete
	}
	model, err := parseModelFacts(resp.Content)
	if err != nil {
		return source.FactBatch{}, err
	}
	return mergeExtracted(pkg, model), nil
}

func extractionRequest(pkg ContextPackage) Request {
	body, err := json.Marshal(struct {
		Snapshot any           `json:"snapshot"`
		Facts    []source.Fact `json:"facts"`
		Sources  []SourceSlice `json:"sources"`
	}{
		Snapshot: pkg.Snapshot,
		Facts:    pkg.Facts.Facts,
		Sources:  pkg.Sources,
	})
	if err != nil {
		body = []byte("{}")
	}
	maxTokens := pkg.Manifest.Tokens.OutputReserve
	if maxTokens == 0 {
		maxTokens = 3000
	}
	return Request{
		AnalysisID: string(pkg.Snapshot.RepoID),
		MaxTokens:  maxTokens,
		Schema:     factBatchSchema,
		Messages: []Message{
			{Role: "system", Content: extractSystem},
			{Role: "user", Content: string(body)},
		},
	}
}

const extractSystem = "Return a schema 1.0 fact batch. Keep deterministic facts. Changed methods use side HEAD. Removed calls use side BASE. A fact without a source ref is unknown. Do not add evidence."

var factBatchSchema = []byte(`{"type":"object","required":["schemaVersion","facts"],"properties":{"schemaVersion":{"const":"1.0"},"facts":{"type":"array"}}}`)

func parseModelFacts(content string) (source.FactBatch, error) {
	if content == "" {
		return source.FactBatch{}, fmt.Errorf("%w: empty content", ErrIncomplete)
	}
	var batch source.FactBatch
	if err := json.Unmarshal([]byte(content), &batch); err != nil {
		return source.FactBatch{}, fmt.Errorf("%w: %v", ErrIncomplete, err)
	}
	return batch, nil
}
