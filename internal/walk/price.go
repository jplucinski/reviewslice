package walk

import (
	"context"
	"time"

	"github.com/jedrz/changegraph/internal/analysis"
)

// CeilingSource prices one annotation call at the configured micro-USD ceiling.
// A zero ceiling refuses before HTTP.
type CeilingSource struct {
	Model        string
	LimitMicros  int64
	OutputTokens int
	InputChars   int
	Now          time.Time
}

// Quote returns the hard cap for this model. LimitMicros must be positive.
func (s CeilingSource) Quote(ctx context.Context, req analysis.Request) (analysis.PriceQuote, error) {
	if err := ctx.Err(); err != nil {
		return analysis.PriceQuote{}, err
	}
	if s.LimitMicros <= 0 || s.OutputTokens <= 0 || s.Model == "" {
		return analysis.PriceQuote{}, analysis.ErrPricingUnavailable
	}
	in := s.InputChars
	if in <= 0 {
		in = 1
	}
	now := s.Now
	if now.IsZero() {
		now = time.Now()
	}
	return analysis.PriceQuote{
		PricingVersion:  "ceiling-1",
		Model:           s.Model,
		ProviderScope:   []string{s.Model},
		ValidUntil:      now.Add(time.Minute),
		InputCeiling:    in,
		OutputCeiling:   s.OutputTokens,
		UpperCostMicros: s.LimitMicros,
	}, nil
}

// AnnotationTokens is 2000 unless the caller already read CHANGEGRAPH_MODEL_MAX_TOKENS.
func AnnotationTokens(fromEnv int, envSet bool) int {
	if envSet {
		return fromEnv
	}
	return 2000
}