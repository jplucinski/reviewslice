package analysis

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
)

// ModelGate is the production path in front of a ModelClient.
// LimitMicros is the hard budget for one analysis, in micro-USD.
// Set it before Analyze. Zero refuses the call before HTTP.
type ModelGate struct {
	inner       ModelClient
	ledger      BudgetLedger
	prices      PriceSource
	policy      OutgoingPolicy
	LimitMicros int64
}

// NewModelGate returns the client T65 must inject. The inner client is not called
// until outgoing redaction, a covering quote, and a reservation all succeed.
func NewModelGate(inner ModelClient, ledger BudgetLedger, prices PriceSource, policy OutgoingPolicy) ModelClient {
	return &ModelGate{
		inner:  inner,
		ledger: ledger,
		prices: prices,
		policy: policy,
	}
}

// Analyze redacts the full request, reserves the quoted upper cost, then calls inner.
// A timeout or any error after the inner call keeps the reservation.
func (g *ModelGate) Analyze(ctx context.Context, req Request) (Response, error) {
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	redacted, err := PrepareOutgoingRequest(ctx, req, g.policy)
	if err != nil {
		return Response{}, err
	}
	quote, err := g.prices.Quote(ctx, redacted)
	if err != nil {
		return Response{}, err
	}
	if !quoteCovers(redacted, quote, timeNow()) {
		return Response{}, ErrPricingUnavailable
	}
	reservation, err := g.ledger.Reserve(ctx, ReservationRequest{
		BudgetID:      BudgetID(redacted.AnalysisID),
		AnalysisID:    redacted.AnalysisID,
		AttemptID:     redacted.AttemptID,
		LimitMicros:   g.LimitMicros,
		AmountMicros:  quote.UpperCostMicros,
		Model:         redacted.Model,
		TokenCeiling:  quote.InputCeiling + quote.OutputCeiling,
		PriceSnapshot: quote.PricingVersion,
		PriceKnown:    true,
		HardCap:       true,
	})
	if err != nil {
		return Response{}, err
	}
	resp, err := g.inner.Analyze(ctx, redacted)
	if err != nil {
		kind := SettlementUnknown
		if errors.Is(err, ErrNotSent) {
			kind = SettlementNotSent
		}
		_ = g.ledger.Settle(context.WithoutCancel(ctx), Settlement{
			BudgetID:  reservation.BudgetID,
			AttemptID: reservation.AttemptID,
			Kind:      kind,
		})
		return Response{}, err
	}
	if resp.Cost.Known {
		if micros, ok := usdToMicros(resp.Cost.Amount); ok {
			if serr := g.ledger.Settle(ctx, Settlement{
				BudgetID:     reservation.BudgetID,
				AttemptID:    reservation.AttemptID,
				Kind:         SettlementKnown,
				ActualMicros: micros,
			}); serr != nil {
				return resp, serr
			}
			return resp, nil
		}
	}
	if serr := g.ledger.Settle(context.WithoutCancel(ctx), Settlement{
		BudgetID:  reservation.BudgetID,
		AttemptID: reservation.AttemptID,
		Kind:      SettlementUnknown,
	}); serr != nil {
		return resp, serr
	}
	return resp, nil
}

func usdToMicros(amount string) (int64, bool) {
	amount = strings.TrimSpace(amount)
	if amount == "" || strings.ContainsAny(amount, "eE+- ") {
		return 0, false
	}
	whole, frac, _ := strings.Cut(amount, ".")
	if strings.Contains(frac, ".") {
		return 0, false
	}
	if whole == "" {
		whole = "0"
	}
	if len(frac) > 6 {
		return 0, false
	}
	for len(frac) < 6 {
		frac += "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, false
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, false
	}
	const micro = int64(1_000_000)
	if w > (int64(^uint64(0)>>1)-f)/micro {
		return 0, false
	}
	return w*micro + f, true
}

// timeNow is replaced in tests that need a fixed clock. Quote validity uses wall time.
var timeNow = func() time.Time { return time.Now() }
