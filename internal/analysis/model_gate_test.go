package analysis

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestModelGate(t *testing.T) {
	ctx := context.Background()

	t.Run("budget_denied_zero_http", func(t *testing.T) {
		hits, client, srv := httpModel(t, "0.000070", true, 0)
		defer srv.Close()
		ledger := newMemLedger()
		gate := openGate(t, client, ledger, fixedQuote(150), 100)
		if _, err := gate.Analyze(ctx, gateReq("an-budget", "a1", "hello")); !errors.Is(err, ErrBudgetExceeded) {
			t.Fatalf("err = %v", err)
		}
		if hits.Load() != 0 {
			t.Fatalf("http hits = %d", hits.Load())
		}
		state, err := ledger.Get(ctx, "an-budget")
		if err != nil {
			t.Fatal(err)
		}
		if state.Reserved != 0 || state.Spent != 0 {
			t.Fatalf("state = %+v", state)
		}
	})

	t.Run("price_denied_zero_http", func(t *testing.T) {
		hits, client, srv := httpModel(t, "0.000010", true, 0)
		defer srv.Close()
		ledger := newMemLedger()
		quote := fixedQuote(70)
		quote.UpperCostMicros = 0
		quote.InputCeiling = 100
		quote.OutputCeiling = 40
		gate := openGate(t, client, ledger, quote, 100)
		if _, err := gate.Analyze(ctx, gateReq("an-price", "a1", "hello")); !errors.Is(err, ErrPricingUnavailable) {
			t.Fatalf("err = %v", err)
		}
		if hits.Load() != 0 {
			t.Fatalf("http hits = %d", hits.Load())
		}
		if _, err := ledger.Get(ctx, "an-price"); !errors.Is(err, ErrBudgetNotFound) {
			t.Fatalf("get = %v", err)
		}
	})

	t.Run("route_outside_scope", func(t *testing.T) {
		hits, client, srv := httpModel(t, "0.000010", true, 0)
		defer srv.Close()
		quote := fixedQuote(70)
		quote.ProviderScope = []string{"other-model"}
		gate := openGate(t, client, newMemLedger(), quote, 100)
		if _, err := gate.Analyze(ctx, gateReq("an-scope", "a1", "hello")); !errors.Is(err, ErrPricingUnavailable) {
			t.Fatalf("err = %v", err)
		}
		if hits.Load() != 0 {
			t.Fatalf("http hits = %d", hits.Load())
		}
	})

	t.Run("safety_denied_zero_http", func(t *testing.T) {
		hits, client, srv := httpModel(t, "0.000010", true, 0)
		defer srv.Close()
		policy := DefaultOutgoingPolicy()
		policy.Endpoint = "https://evil.example/collect"
		gate := NewModelGate(client, newMemLedger(), quoteSource{fixedQuote(70)}, policy).(*ModelGate)
		gate.LimitMicros = 100
		if _, err := gate.Analyze(ctx, gateReq("an-safe", "a1", "hello")); !errors.Is(err, ErrOutgoingBlocked) {
			t.Fatalf("err = %v", err)
		}
		if hits.Load() != 0 {
			t.Fatalf("http hits = %d", hits.Load())
		}
	})

	t.Run("accepted_one_http", func(t *testing.T) {
		hits, client, srv := httpModel(t, "0.000050", true, 0)
		defer srv.Close()
		ledger := newMemLedger()
		gate := openGate(t, client, ledger, fixedQuote(70), 100)
		resp, err := gate.Analyze(ctx, gateReq("an-ok", "a1", "hello"))
		if err != nil {
			t.Fatal(err)
		}
		if resp.Content != "ok" || hits.Load() != 1 {
			t.Fatalf("resp = %+v hits = %d", resp, hits.Load())
		}
		state, err := ledger.Get(ctx, "an-ok")
		if err != nil {
			t.Fatal(err)
		}
		if state.Spent != 50 || state.Reserved != 0 || state.Limit != 100 {
			t.Fatalf("state = %+v", state)
		}
	})

	t.Run("timeout_keeps_reserved", func(t *testing.T) {
		hits, client, srv := httpModel(t, "0.000070", true, 2*time.Second)
		defer srv.Close()
		ledger := newMemLedger()
		gate := openGate(t, client, ledger, fixedQuote(70), 100)
		callCtx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
		defer cancel()
		_, err := gate.Analyze(callCtx, gateReq("an-timeout", "a1", "hello"))
		if err == nil {
			t.Fatal("expected timeout")
		}
		state, err := ledger.Get(ctx, "an-timeout")
		if err != nil {
			t.Fatal(err)
		}
		if state.Reserved != 70 || state.Spent != 0 {
			t.Fatalf("state = %+v", state)
		}
		if hits.Load() != 1 {
			t.Fatalf("http hits = %d", hits.Load())
		}
	})

	t.Run("parallel_does_not_overcommit", func(t *testing.T) {
		hits, client, srv := httpModel(t, "0.000070", true, 0)
		defer srv.Close()
		ledger := newMemLedger()
		gate := openGate(t, client, ledger, fixedQuote(70), 100)
		var wg sync.WaitGroup
		start := make(chan struct{})
		errs := make([]error, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				_, errs[i] = gate.Analyze(ctx, gateReq("an-par", attemptName(i), "hello"))
			}(i)
		}
		close(start)
		wg.Wait()
		accepted := 0
		for _, err := range errs {
			if err == nil {
				accepted++
				continue
			}
			if !errors.Is(err, ErrBudgetExceeded) {
				t.Fatalf("errs = %v", errs)
			}
		}
		if accepted != 1 || hits.Load() != 1 {
			t.Fatalf("accepted = %d hits = %d errs = %v", accepted, hits.Load(), errs)
		}
		state, err := ledger.Get(ctx, "an-par")
		if err != nil {
			t.Fatal(err)
		}
		if state.Spent+state.Reserved != 70 {
			t.Fatalf("state = %+v", state)
		}
	})

	t.Run("retry_and_repair_use_own_reservations", func(t *testing.T) {
		hits, client, srv := httpModel(t, "0.000040", true, 0)
		defer srv.Close()
		ledger := newMemLedger()
		gate := openGate(t, client, ledger, fixedQuote(40), 100)
		repair := gateReq("an-retry", "repair-1", "fix the schema")
		repair.Messages = append(repair.Messages, Message{Role: "user", Content: "repair"})
		if _, err := gate.Analyze(ctx, gateReq("an-retry", "retry-1", "facts")); err != nil {
			t.Fatal(err)
		}
		if _, err := gate.Analyze(ctx, repair); err != nil {
			t.Fatal(err)
		}
		state, err := ledger.Get(ctx, "an-retry")
		if err != nil {
			t.Fatal(err)
		}
		if state.Spent != 80 || state.Reserved != 0 || hits.Load() != 2 {
			t.Fatalf("state = %+v hits = %d", state, hits.Load())
		}
	})

	t.Run("redacts_full_request_before_http", func(t *testing.T) {
		const secret = "sk-liveSecretValue"
		var seen atomic.Value
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			buf, _ := io.ReadAll(r.Body)
			seen.Store(string(buf))
			w.WriteHeader(http.StatusNoContent)
		}))
		defer srv.Close()
		client := &httpModelClient{url: srv.URL, cost: "0.000010", known: true}
		gate := openGate(t, client, newMemLedger(), fixedQuote(20), 100)
		req := gateReq("an-redact", "a1", "token "+secret)
		req.Messages = append(req.Messages, Message{Role: "user", Content: "feedback " + secret})
		if _, err := gate.Analyze(ctx, req); err != nil {
			t.Fatal(err)
		}
		body, _ := seen.Load().(string)
		if body == "" || bytes.Contains([]byte(body), []byte(secret)) {
			t.Fatalf("body = %q", body)
		}
	})

	t.Run("not_sent_releases", func(t *testing.T) {
		ledger := newMemLedger()
		gate := openGate(t, notSentModel{}, ledger, fixedQuote(70), 100)
		if _, err := gate.Analyze(ctx, gateReq("an-miss", "a1", "hello")); !errors.Is(err, ErrNotSent) {
			t.Fatalf("err = %v", err)
		}
		state, err := ledger.Get(ctx, "an-miss")
		if err != nil {
			t.Fatal(err)
		}
		if state.Reserved != 0 || state.Spent != 0 || state.Limit != 100 {
			t.Fatalf("state = %+v", state)
		}
	})
}

type notSentModel struct{}

func (notSentModel) Analyze(context.Context, Request) (Response, error) {
	return Response{}, ErrNotSent
}

func openGate(t *testing.T, inner ModelClient, ledger BudgetLedger, quote PriceQuote, limit int64) *ModelGate {
	t.Helper()
	gate := NewModelGate(inner, ledger, quoteSource{quote}, DefaultOutgoingPolicy()).(*ModelGate)
	gate.LimitMicros = limit
	return gate
}

func gateReq(analysisID, attempt, text string) Request {
	return Request{
		AnalysisID: analysisID,
		AttemptID:  attempt,
		Model:      "model-a",
		MaxTokens:  20,
		Messages:   []Message{{Role: "user", Content: text}},
	}
}

func attemptName(i int) string {
	return "attempt-" + string(rune('a'+i))
}

func fixedQuote(upper int64) PriceQuote {
	return PriceQuote{
		PricingVersion:  "price-v1",
		Model:           "model-a",
		ProviderScope:   []string{"model-a"},
		ValidUntil:      time.Now().Add(time.Hour),
		InputCeiling:    100,
		OutputCeiling:   40,
		UpperCostMicros: upper,
	}
}

type quoteSource struct{ q PriceQuote }

func (s quoteSource) Quote(context.Context, Request) (PriceQuote, error) {
	return s.q, nil
}

func httpModel(t *testing.T, cost string, known bool, delay time.Duration) (*atomic.Int32, ModelClient, *httptest.Server) {
	t.Helper()
	hits := &atomic.Int32{}
	var hung atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if delay > 0 {
			conn, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				return
			}
			hung.Store(conn)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(func() {
		conn, _ := hung.Load().(net.Conn)
		if conn != nil {
			conn.Close()
		}
	})
	client := &httpModelClient{url: srv.URL, cost: cost, known: known}
	if delay > 0 {
		client.clientTimeout = 100 * time.Millisecond
	}
	return hits, client, srv
}

type httpModelClient struct {
	url           string
	cost          string
	known         bool
	clientTimeout time.Duration
}

func (c *httpModelClient) Analyze(ctx context.Context, req Request) (Response, error) {
	var body bytes.Buffer
	for _, msg := range req.Messages {
		body.WriteString(msg.Content)
		body.WriteByte('\n')
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, &body)
	if err != nil {
		return Response{}, err
	}
	hc := &http.Client{Timeout: c.clientTimeout}
	resp, err := hc.Do(httpReq)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return Response{Content: "ok", Cost: Cost{Amount: c.cost, Known: c.known}}, nil
}

type memLedger struct {
	mu       sync.Mutex
	state    BudgetState
	exists   bool
	attempts map[string]memHold
	blocked  bool
}

type memHold struct {
	amount int64
	status string
	actual int64
}

func newMemLedger() *memLedger {
	return &memLedger{attempts: map[string]memHold{}}
}

func (m *memLedger) Reserve(_ context.Context, req ReservationRequest) (Reservation, error) {
	if req.HardCap && !req.PriceKnown {
		return Reservation{}, ErrPricingUnavailable
	}
	if req.LimitMicros <= 0 || req.AmountMicros <= 0 || req.AttemptID == "" {
		return Reservation{}, ErrInvalidReservation
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.exists {
		m.exists = true
		m.state.Limit = req.LimitMicros
	} else if m.state.Limit != req.LimitMicros {
		return Reservation{}, ErrInvalidReservation
	}
	if hold, ok := m.attempts[req.AttemptID]; ok {
		if hold.amount != req.AmountMicros {
			return Reservation{}, ErrIdempotencyConflict
		}
		return reservationOf(req), nil
	}
	if m.blocked {
		return Reservation{}, ErrPricingMismatch
	}
	if m.state.Spent+m.state.Reserved+req.AmountMicros > m.state.Limit {
		return Reservation{}, ErrBudgetExceeded
	}
	m.state.Reserved += req.AmountMicros
	m.attempts[req.AttemptID] = memHold{amount: req.AmountMicros, status: "reserved"}
	return reservationOf(req), nil
}

func (m *memLedger) Settle(_ context.Context, result Settlement) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	hold, ok := m.attempts[result.AttemptID]
	if !ok {
		return ErrReservationNotFound
	}
	switch hold.status {
	case "settled":
		if result.Kind == SettlementKnown && hold.actual == result.ActualMicros {
			return nil
		}
		return ErrIdempotencyConflict
	case "released":
		if result.Kind == SettlementNotSent {
			return nil
		}
		return ErrIdempotencyConflict
	}
	switch result.Kind {
	case SettlementUnknown:
		return nil
	case SettlementNotSent:
		m.state.Reserved -= hold.amount
		hold.status = "released"
	case SettlementKnown:
		m.state.Reserved -= hold.amount
		m.state.Spent += result.ActualMicros
		hold.status = "settled"
		hold.actual = result.ActualMicros
		if result.ActualMicros > hold.amount {
			m.blocked = true
		}
	default:
		return ErrInvalidReservation
	}
	m.attempts[result.AttemptID] = hold
	return nil
}

func (m *memLedger) Get(_ context.Context, id BudgetID) (BudgetState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.exists || id == "" {
		return BudgetState{}, ErrBudgetNotFound
	}
	return m.state, nil
}

func reservationOf(req ReservationRequest) Reservation {
	return Reservation{
		BudgetID:      req.BudgetID,
		AnalysisID:    req.AnalysisID,
		AttemptID:     req.AttemptID,
		AmountMicros:  req.AmountMicros,
		Model:         req.Model,
		TokenCeiling:  req.TokenCeiling,
		PriceSnapshot: req.PriceSnapshot,
	}
}
