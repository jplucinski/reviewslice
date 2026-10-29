package analysis

import (
	"context"
	"errors"
)

// ErrBudgetExceeded means spent+reserved+request does not fit the limit.
var ErrBudgetExceeded = errors.New("BUDGET_EXCEEDED")

// ErrIdempotencyConflict means the attempt ID was reused with a different payload.
var ErrIdempotencyConflict = errors.New("IDEMPOTENCY_CONFLICT")

// ErrPricingUnavailable means hard cap refused a request with no known price.
var ErrPricingUnavailable = errors.New("PRICING_UNAVAILABLE")

// ErrPricingMismatch means a settled cost exceeded its reservation.
var ErrPricingMismatch = errors.New("PRICING_MISMATCH")

// ErrReservationNotFound means settle referred to an unknown attempt.
var ErrReservationNotFound = errors.New("RESERVATION_NOT_FOUND")

// ErrBudgetNotFound means the budget row does not exist.
var ErrBudgetNotFound = errors.New("BUDGET_NOT_FOUND")

// ErrInvalidReservation means the request or settlement is not usable.
var ErrInvalidReservation = errors.New("INVALID_RESERVATION")

// BudgetID identifies one analysis budget shared by its attempts.
type BudgetID string

// BudgetState is the durable micro-USD balance. Currency is USD.
type BudgetState struct {
	Limit    int64
	Spent    int64
	Reserved int64
}

// ReservationRequest asks to hold AmountMicros until settle.
// Amounts are integer micro-USD. PriceKnown false with HardCap refuses before any write.
type ReservationRequest struct {
	BudgetID      BudgetID
	AnalysisID    string
	AttemptID     string
	LimitMicros   int64
	AmountMicros  int64
	Model         string
	TokenCeiling  int
	PriceSnapshot string
	PriceKnown    bool
	HardCap       bool
}

// Reservation is the accepted hold for one attempt.
type Reservation struct {
	BudgetID      BudgetID
	AnalysisID    string
	AttemptID     string
	AmountMicros  int64
	Model         string
	TokenCeiling  int
	PriceSnapshot string
}

// SettlementKind says whether the provider cost is known.
type SettlementKind string

const (
	// SettlementKnown moves the reservation into spent using ActualMicros.
	SettlementKnown SettlementKind = "known"
	// SettlementUnknown keeps the full reservation, including across restart.
	SettlementUnknown SettlementKind = "unknown"
	// SettlementNotSent releases the reservation after proof the call was not sent.
	SettlementNotSent SettlementKind = "not_sent"
)

// Settlement closes one reservation. Unknown and cancellation do not release it.
type Settlement struct {
	BudgetID     BudgetID
	AttemptID    string
	Kind         SettlementKind
	ActualMicros int64
}

// BudgetLedger is the consumer port for durable cost reservations.
type BudgetLedger interface {
	Reserve(ctx context.Context, req ReservationRequest) (Reservation, error)
	Settle(ctx context.Context, result Settlement) error
	Get(ctx context.Context, id BudgetID) (BudgetState, error)
}
