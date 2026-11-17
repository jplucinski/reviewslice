package walk

import (
	"context"
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/analysis"
)

func TestCeilingQuote(t *testing.T) {
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	src := CeilingSource{Model: "model-a", LimitMicros: 1500, OutputTokens: 2000, InputChars: 40, Now: now}
	q, err := src.Quote(context.Background(), analysis.Request{Model: "model-a", MaxTokens: 2000})
	if err != nil {
		t.Fatal(err)
	}
	if q.PricingVersion == "" || q.UpperCostMicros != 375 || q.OutputCeiling != 2000 || q.InputCeiling != 40 {
		t.Fatalf("quote %+v", q)
	}
	if !q.ValidUntil.After(now) || len(q.ProviderScope) != 1 || q.ProviderScope[0] != "model-a" {
		t.Fatalf("scope %+v", q)
	}
	if _, err := (CeilingSource{LimitMicros: 0, OutputTokens: 2000, Model: "model-a", Now: now}).Quote(context.Background(), analysis.Request{Model: "model-a", MaxTokens: 20}); err == nil {
		t.Fatal("zero budget quoted")
	}
}

type onceClient struct{ calls int }

func (c *onceClient) Analyze(ctx context.Context, req analysis.Request) (analysis.Response, error) {
	c.calls++
	return analysis.Response{FinishReason: "stop", Content: `{"schemaVersion":"1.0","change":{"id":"ch","summary":"paid"},"files":[{"id":"f1","summary":"touched","status":"hypothesis"}]}`}, nil
}

type ledger struct{}

func (ledger) Reserve(ctx context.Context, req analysis.ReservationRequest) (analysis.Reservation, error) {
	return analysis.Reservation{BudgetID: req.BudgetID, AnalysisID: req.AnalysisID, AttemptID: req.AttemptID, AmountMicros: req.AmountMicros}, nil
}
func (ledger) Settle(ctx context.Context, s analysis.Settlement) error { return nil }
func (ledger) Get(ctx context.Context, id analysis.BudgetID) (analysis.BudgetState, error) {
	return analysis.BudgetState{}, nil
}

func TestGateCallsOnce(t *testing.T) {
	inner := &onceClient{}
	src := CeilingSource{Model: "model-a", LimitMicros: 100, OutputTokens: 20, InputChars: 8, Now: time.Now().Add(time.Minute)}
	gate := analysis.NewModelGate(inner, ledger{}, src, analysis.DefaultOutgoingPolicy()).(*analysis.ModelGate)
	gate.LimitMicros = 100
	_, err := gate.Analyze(context.Background(), analysis.Request{
		AnalysisID: "an", AttemptID: "a1", Model: "model-a", MaxTokens: 20,
		Messages: []analysis.Message{{Role: "user", Content: "facts"}},
	})
	if err != nil || inner.calls != 1 {
		t.Fatalf("calls %d err %v", inner.calls, err)
	}
}
