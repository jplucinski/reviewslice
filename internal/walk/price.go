package walk

import (
	"context"
	"time"

	"github.com/jedrz/changegraph/internal/analysis"
)

// annotationAttempts is how many holds must fit under one product limit:
// two packets, one schema repair, and one spare so integer division stays under the cap.
const annotationAttempts = 4

// CeilingSource prices one annotation call.
// UpperCostMicros is LimitMicros divided by annotationAttempts, so a later packet
// and a schema repair can reserve while an earlier hold is still open.
// The product limit stays on the ledger and still caps the total.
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
	ceiling := s.LimitMicros / annotationAttempts
	if ceiling < 1 {
		ceiling = 1
	}
	return analysis.PriceQuote{
		PricingVersion:  "ceiling-1",
		Model:           s.Model,
		ProviderScope:   []string{s.Model},
		ValidUntil:      now.Add(time.Minute),
		InputCeiling:    in,
		OutputCeiling:   s.OutputTokens,
		UpperCostMicros: ceiling,
	}, nil
}

// AnnotationTokens is 2000 unless the caller already read CHANGEGRAPH_MODEL_MAX_TOKENS.
func AnnotationTokens(fromEnv int, envSet bool) int {
	if envSet {
		return fromEnv
	}
	return 2000
}
