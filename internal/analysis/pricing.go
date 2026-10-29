package analysis

import (
	"context"
	"time"
)

// PriceQuote is a conservative upper bound for one model call.
// Amounts are integer micro-USD. Token ceilings do not replace the money cap.
type PriceQuote struct {
	PricingVersion  string
	Model           string
	ProviderScope   []string
	ValidUntil      time.Time
	InputCeiling    int
	OutputCeiling   int
	UpperCostMicros int64
}

// PriceSource prices a request before any provider HTTP call.
type PriceSource interface {
	Quote(ctx context.Context, req Request) (PriceQuote, error)
}

// quoteCovers reports whether q is a hard-cap price for req at now.
// An empty money cap, a stale quote, or a model outside ProviderScope is refused.
func quoteCovers(req Request, q PriceQuote, now time.Time) bool {
	if q.PricingVersion == "" || q.UpperCostMicros <= 0 {
		return false
	}
	if q.InputCeiling <= 0 || q.OutputCeiling <= 0 {
		return false
	}
	if q.ValidUntil.IsZero() || !q.ValidUntil.After(now) {
		return false
	}
	if req.Model == "" || req.MaxTokens <= 0 || req.MaxTokens > q.OutputCeiling {
		return false
	}
	if len(q.ProviderScope) == 0 || !scopeContains(q.ProviderScope, req.Model) {
		return false
	}
	if q.Model != "" && !scopeContains(q.ProviderScope, q.Model) {
		return false
	}
	return true
}

func scopeContains(scope []string, model string) bool {
	for _, item := range scope {
		if item == model {
			return true
		}
	}
	return false
}
