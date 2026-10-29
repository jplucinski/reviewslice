package analysis

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestRetry(t *testing.T) {
	ctx := context.Background()
	baseReq := Request{
		AnalysisID: "an-retry",
		AttemptID:  "a0",
		Model:      "fixture-model",
		Messages:   []Message{{Role: "user", Content: "hello"}},
		MaxTokens:  100,
	}
	validJSON := func(content string) error {
		if content != `{"ok":true}` {
			return ErrIncomplete
		}
		return nil
	}

	t.Run("success_first_attempt", func(t *testing.T) {
		client := &retryScriptClient{steps: []scriptStep{{resp: Response{Content: `{"ok":true}`}}}}
		policy := testRetryPolicy()
		out, err := policy.Execute(ctx, client, baseReq, validJSON)
		if err != nil || !out.Complete {
			t.Fatalf("out=%+v err=%v", out, err)
		}
		if len(client.calls) != 1 || client.calls[0].AttemptID != "a0" {
			t.Fatalf("calls=%+v", client.calls)
		}
	})

	t.Run("retry_429_then_success", func(t *testing.T) {
		client := &retryScriptClient{steps: []scriptStep{
			{err: &ProviderErrorWithRetryAfter{
				ProviderError:      ProviderError{Status: 429, Code: "rate"},
				RetryAfterDuration: time.Millisecond,
			}},
			{resp: Response{Content: `{"ok":true}`}},
		}}
		policy := testRetryPolicy()
		out, err := policy.Execute(ctx, client, baseReq, validJSON)
		if err != nil || !out.Complete {
			t.Fatalf("out=%+v err=%v", out, err)
		}
		if len(client.calls) != 2 {
			t.Fatalf("calls=%d", len(client.calls))
		}
		if client.calls[0].AttemptID == client.calls[1].AttemptID {
			t.Fatalf("attempt ids not unique: %+v", client.calls)
		}
	})

	t.Run("retry_503_max_two", func(t *testing.T) {
		client := &retryScriptClient{steps: []scriptStep{
			{err: &ProviderError{Status: 503, Message: "unavailable"}},
			{err: &ProviderError{Status: 502, Message: "bad gateway"}},
			{err: &ProviderError{Status: 504, Message: "timeout"}},
		}}
		policy := testRetryPolicy()
		out, err := policy.Execute(ctx, client, baseReq, validJSON)
		if !errors.Is(err, ErrRetryExhausted) || out.Complete {
			t.Fatalf("out=%+v err=%v", out, err)
		}
		if len(client.calls) != 3 {
			t.Fatalf("calls=%d want 3", len(client.calls))
		}
	})

	t.Run("no_retry_auth", func(t *testing.T) {
		for _, status := range []int{401, 403} {
			status := status
			t.Run(httpStatusName(status), func(t *testing.T) {
				client := &retryScriptClient{steps: []scriptStep{{err: &ProviderError{Status: status}}}}
				policy := testRetryPolicy()
				_, err := policy.Execute(ctx, client, baseReq, validJSON)
				if err == nil {
					t.Fatal("expected error")
				}
				if len(client.calls) != 1 {
					t.Fatalf("calls=%d", len(client.calls))
				}
			})
		}
	})

	t.Run("no_retry_400", func(t *testing.T) {
		client := &retryScriptClient{steps: []scriptStep{{err: &ProviderError{Status: 400}}}}
		policy := testRetryPolicy()
		_, err := policy.Execute(ctx, client, baseReq, validJSON)
		if err == nil {
			t.Fatal("expected error")
		}
		if len(client.calls) != 1 {
			t.Fatalf("calls=%d", len(client.calls))
		}
	})

	t.Run("retry_402_in_flight_with_after", func(t *testing.T) {
		client := &retryScriptClient{steps: []scriptStep{
			{err: &ProviderErrorWithRetryAfter{
				ProviderError:      ProviderError{Status: 402, Code: providerCodeInFlightBudget},
				RetryAfterDuration: time.Millisecond,
			}},
			{resp: Response{Content: `{"ok":true}`}},
		}}
		policy := testRetryPolicy()
		out, err := policy.Execute(ctx, client, baseReq, validJSON)
		if err != nil || !out.Complete || len(client.calls) != 2 {
			t.Fatalf("out=%+v err=%v calls=%d", out, err, len(client.calls))
		}
	})

	t.Run("no_retry_402_without_in_flight_code", func(t *testing.T) {
		client := &retryScriptClient{steps: []scriptStep{{err: &ProviderError{Status: 402, Code: "insufficient_credits"}}}}
		policy := testRetryPolicy()
		_, err := policy.Execute(ctx, client, baseReq, validJSON)
		if err == nil {
			t.Fatal("expected error")
		}
		if len(client.calls) != 1 {
			t.Fatalf("calls=%d", len(client.calls))
		}
	})

	t.Run("schema_repair_once", func(t *testing.T) {
		client := &retryScriptClient{steps: []scriptStep{
			{resp: Response{Content: `{bad`}},
			{resp: Response{Content: `{"ok":true}`}},
		}}
		policy := testRetryPolicy()
		out, err := policy.Execute(ctx, client, baseReq, validJSON)
		if err != nil || !out.Complete || len(client.calls) != 2 {
			t.Fatalf("out=%+v err=%v calls=%d", out, err, len(client.calls))
		}
		if len(client.calls[1].Messages) <= len(baseReq.Messages) {
			t.Fatal("expected repair user message")
		}
	})

	t.Run("schema_repair_exhausted", func(t *testing.T) {
		client := &retryScriptClient{steps: []scriptStep{
			{resp: Response{Content: `{bad`}},
			{resp: Response{Content: `{still-bad`}},
		}}
		policy := testRetryPolicy()
		out, err := policy.Execute(ctx, client, baseReq, validJSON)
		if err == nil || out.Complete {
			t.Fatalf("out=%+v err=%v", out, err)
		}
		if len(client.calls) != 2 {
			t.Fatalf("calls=%d", len(client.calls))
		}
	})

	t.Run("budget_exhausted_not_complete", func(t *testing.T) {
		client := &retryScriptClient{steps: []scriptStep{{err: ErrBudgetExceeded}}}
		policy := testRetryPolicy()
		out, err := policy.Execute(ctx, client, baseReq, validJSON)
		if err != nil || out.Complete {
			t.Fatalf("out=%+v err=%v", out, err)
		}
		if len(out.Gaps) != 1 || out.Gaps[0] != "budget_exhausted" {
			t.Fatalf("gaps=%v", out.Gaps)
		}
	})

	t.Run("deadline_partial_after_valid_response", func(t *testing.T) {
		callCtx, cancel := context.WithCancel(ctx)
		client := &cancelOnCallClient{
			ctx:    callCtx,
			cancel: cancel,
			resp:   Response{Content: `{"ok":true}`},
		}
		policy := testRetryPolicy()
		out, err := policy.Execute(callCtx, client, baseReq, validJSON)
		if err != nil {
			t.Fatalf("err=%v", err)
		}
		if out.Complete || out.Response.Content != `{"ok":true}` || len(out.Gaps) == 0 {
			t.Fatalf("out=%+v", out)
		}
	})

	t.Run("deadline_on_sleep_after_429", func(t *testing.T) {
		client := &retryScriptClient{steps: []scriptStep{
			{err: &ProviderError{Status: 429}},
			{resp: Response{Content: `{"ok":true}`}},
		}}
		callCtx, cancel := context.WithCancel(ctx)
		policy := testRetryPolicy()
		policy.sleep = func(c context.Context, d time.Duration) error {
			cancel()
			return c.Err()
		}
		out, err := policy.Execute(callCtx, client, baseReq, validJSON)
		if err == nil {
			t.Fatalf("expected context error out=%+v", out)
		}
		if out.Complete {
			t.Fatalf("out=%+v", out)
		}
	})

	t.Run("model_gate_new_attempt_per_try", func(t *testing.T) {
		var hits int32
		inner := ModelClientFunc(func(ctx context.Context, req Request) (Response, error) {
			atomic.AddInt32(&hits, 1)
			if atomic.LoadInt32(&hits) == 1 {
				return Response{}, &ProviderError{Status: 503}
			}
			return Response{Content: "ok", Cost: Cost{Amount: "0.000050", Known: true}}, nil
		})
		ledger := newMemLedger()
		gate := openGate(t, inner, ledger, fixedQuote(70), 250)
		policy := testRetryPolicy()
		out, err := policy.Execute(ctx, gate, gateReq("an-gate", "try", "hello"), nil)
		if err != nil || !out.Complete || len(out.AttemptIDs) != 2 {
			t.Fatalf("out=%+v err=%v", out, err)
		}
		if hits != 2 {
			t.Fatalf("hits=%d", hits)
		}
		state, err := ledger.Get(ctx, "an-gate")
		if err != nil {
			t.Fatal(err)
		}
		if state.Spent != 50 {
			t.Fatalf("state=%+v", state)
		}
	})
}

func testRetryPolicy() RetryPolicy {
	p := DefaultRetryPolicy()
	p.sleep = func(ctx context.Context, d time.Duration) error { return nil }
	p.jitter = func(time.Duration) time.Duration { return 0 }
	return p
}

type scriptStep struct {
	resp Response
	err  error
}

type retryScriptClient struct {
	steps []scriptStep
	calls []Request
}

func (c *retryScriptClient) Analyze(_ context.Context, req Request) (Response, error) {
	c.calls = append(c.calls, req)
	if len(c.calls) > len(c.steps) {
		return Response{}, errors.New("unexpected call")
	}
	step := c.steps[len(c.calls)-1]
	return step.resp, step.err
}

type cancelOnCallClient struct {
	ctx    context.Context
	cancel context.CancelFunc
	resp   Response
}

func (c *cancelOnCallClient) Analyze(_ context.Context, _ Request) (Response, error) {
	c.cancel()
	return c.resp, nil
}

func httpStatusName(status int) string {
	switch status {
	case 401:
		return "401"
	case 403:
		return "403"
	default:
		return "status"
	}
}

// ModelClientFunc adapts a function to ModelClient for tests.
type ModelClientFunc func(context.Context, Request) (Response, error)

func (f ModelClientFunc) Analyze(ctx context.Context, req Request) (Response, error) {
	return f(ctx, req)
}
