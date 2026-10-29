package analysis

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"time"
)

const (
	defaultMaxTransientRetries = 2
	defaultMaxSchemaRepairs    = 1
	providerCodeInFlightBudget = "insufficient_credits_in_flight"
)

// ErrRetryExhausted means transient retries were used and the call still failed.
var ErrRetryExhausted = errors.New("retry exhausted")

// RetryPolicy owns bounded retries and one schema repair for ModelClient calls.
// Transport adapters must not implement their own retry loops.
type RetryPolicy struct {
	MaxTransientRetries int
	MaxSchemaRepairs    int
	sleep               func(context.Context, time.Duration) error
	jitter              func(time.Duration) time.Duration
}

// DefaultRetryPolicy returns product limits: two transient retries and one repair.
func DefaultRetryPolicy() RetryPolicy {
	p := RetryPolicy{
		MaxTransientRetries: defaultMaxTransientRetries,
		MaxSchemaRepairs:    defaultMaxSchemaRepairs,
	}
	p.sleep = defaultSleep
	p.jitter = defaultJitter
	return p
}

// ExecutionResult is the outcome of one logical model operation through ModelGate.
type ExecutionResult struct {
	Response   Response
	Complete   bool
	Gaps       []string
	AttemptIDs []string
}

// ValidateFunc checks model JSON content after a successful HTTP call.
type ValidateFunc func(content string) error

// Execute calls client.Analyze with a fresh AttemptID for every try.
// Each attempt consumes its own ModelGate reservation.
func (p RetryPolicy) Execute(ctx context.Context, client ModelClient, req Request, validate ValidateFunc) (ExecutionResult, error) {
	if client == nil {
		return ExecutionResult{}, errors.New("model client is required")
	}
	p = p.withDefaults()

	baseAttempt := req.AttemptID
	if baseAttempt == "" {
		baseAttempt = "attempt"
	}

	var (
		transientRetries int
		schemaRepairs    int
		seq              int
		lastGood         Response
		hasGood          bool
		out              ExecutionResult
		callReq          = req
	)

	for {
		if err := ctx.Err(); err != nil {
			if hasGood {
				return partialResult(lastGood, out.AttemptIDs, []string{gapFromContext(err)})
			}
			return ExecutionResult{Complete: false, Gaps: []string{gapFromContext(err)}, AttemptIDs: out.AttemptIDs}, err
		}

		callReq.AttemptID = attemptID(baseAttempt, seq)
		seq++
		out.AttemptIDs = append(out.AttemptIDs, callReq.AttemptID)

		resp, err := client.Analyze(ctx, callReq)
		if err != nil {
			if errors.Is(err, ErrBudgetExceeded) {
				return ExecutionResult{
					Complete:   false,
					Gaps:       []string{"budget_exhausted"},
					AttemptIDs: out.AttemptIDs,
				}, nil
			}
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				if hasGood {
					return partialResult(lastGood, out.AttemptIDs, []string{gapFromContext(err)})
				}
				return ExecutionResult{Complete: false, Gaps: []string{gapFromContext(err)}, AttemptIDs: out.AttemptIDs}, err
			}
			pe, ok := providerFailure(err)
			if ok {
				retry, waitAfter := retryableProvider(pe)
				if !retry {
					return ExecutionResult{AttemptIDs: out.AttemptIDs}, err
				}
				if transientRetries >= p.MaxTransientRetries {
					return ExecutionResult{
						Complete:   false,
						Gaps:       []string{"retry_exhausted"},
						AttemptIDs: out.AttemptIDs,
					}, ErrRetryExhausted
				}
				delay := p.jitter(25 * time.Millisecond)
				if waitAfter {
					if after, ok := retryAfterDuration(err); ok {
						delay += after
					}
				}
				if serr := p.sleep(ctx, delay); serr != nil {
					if hasGood {
						return partialResult(lastGood, out.AttemptIDs, []string{gapFromContext(serr)})
					}
					return ExecutionResult{Complete: false, Gaps: []string{gapFromContext(serr)}, AttemptIDs: out.AttemptIDs}, serr
				}
				transientRetries++
				continue
			}
			return ExecutionResult{AttemptIDs: out.AttemptIDs}, err
		}

		if validate == nil {
			return ExecutionResult{Response: resp, Complete: true, AttemptIDs: out.AttemptIDs}, nil
		}
		if verr := validate(resp.Content); verr != nil {
			if schemaRepairs >= p.MaxSchemaRepairs {
				return ExecutionResult{
					Response:   resp,
					Complete:   false,
					Gaps:       []string{"schema_invalid"},
					AttemptIDs: out.AttemptIDs,
				}, verr
			}
			schemaRepairs++
			callReq = withRepairUserMessage(callReq)
			continue
		}
		lastGood = resp
		hasGood = true
		if err := ctx.Err(); err != nil {
			return partialResult(resp, out.AttemptIDs, []string{gapFromContext(err)})
		}
		return ExecutionResult{Response: resp, Complete: true, AttemptIDs: out.AttemptIDs}, nil
	}
}

func (p RetryPolicy) withDefaults() RetryPolicy {
	if p.MaxTransientRetries <= 0 {
		p.MaxTransientRetries = defaultMaxTransientRetries
	}
	if p.MaxSchemaRepairs < 0 {
		p.MaxSchemaRepairs = defaultMaxSchemaRepairs
	}
	if p.sleep == nil {
		p.sleep = defaultSleep
	}
	if p.jitter == nil {
		p.jitter = defaultJitter
	}
	return p
}

func partialResult(resp Response, attempts []string, gaps []string) (ExecutionResult, error) {
	return ExecutionResult{
		Response:   resp,
		Complete:   false,
		Gaps:       gaps,
		AttemptIDs: attempts,
	}, nil
}

func attemptID(base string, seq int) string {
	if seq == 0 {
		return base
	}
	return fmt.Sprintf("%s-r%d", base, seq)
}

func withRepairUserMessage(req Request) Request {
	req.Messages = append(append([]Message(nil), req.Messages...), Message{
		Role:    "user",
		Content: "Repair the JSON so it matches the required schema exactly.",
	})
	return req
}

// ProviderErrorWithRetryAfter attaches Retry-After semantics to a provider failure.
type ProviderErrorWithRetryAfter struct {
	ProviderError
	RetryAfterDuration time.Duration
}

func (e *ProviderErrorWithRetryAfter) Error() string {
	return e.ProviderError.Error()
}

func (e *ProviderErrorWithRetryAfter) RetryAfter() time.Duration {
	return e.RetryAfterDuration
}

func providerFailure(err error) (*ProviderError, bool) {
	var pe *ProviderError
	if errors.As(err, &pe) && pe != nil {
		return pe, true
	}
	var wrapped *ProviderErrorWithRetryAfter
	if errors.As(err, &wrapped) && wrapped != nil {
		return &wrapped.ProviderError, true
	}
	return nil, false
}

func retryableProvider(pe *ProviderError) (retry bool, waitForRetryAfter bool) {
	if pe == nil {
		return false, false
	}
	switch pe.Status {
	case 401, 403, 400:
		return false, false
	case 402:
		return pe.Code == providerCodeInFlightBudget, true
	case 429:
		return true, true
	default:
		if pe.Status >= 500 && pe.Status < 600 {
			return true, false
		}
	}
	return false, false
}

type retryAfterCarrier interface {
	error
	RetryAfter() time.Duration
}

func retryAfterDuration(err error) (time.Duration, bool) {
	var carrier retryAfterCarrier
	if errors.As(err, &carrier) {
		d := carrier.RetryAfter()
		if d < 0 {
			return 0, false
		}
		return d, true
	}
	return 0, false
}

func gapFromContext(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "deadline_exceeded"
	}
	if errors.Is(err, context.Canceled) {
		return "context_canceled"
	}
	return "context_ended"
}

func defaultSleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func defaultJitter(base time.Duration) time.Duration {
	if base <= 0 {
		return 0
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(base)))
	if err != nil {
		return base / 2
	}
	return time.Duration(n.Int64())
}
