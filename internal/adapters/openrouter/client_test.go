package openrouter_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/adapters/openrouter"
	"github.com/jedrz/changegraph/internal/analysis"
)

func TestAnalyze(t *testing.T) {
	req := analysis.Request{
		AnalysisID: "an-1",
		AttemptID:  "at-1",
		Model:      "fixture-model",
		Messages:   []analysis.Message{{Role: "user", Content: "synthetic"}},
		MaxTokens:  32,
		Schema:     []byte(`{"type":"object"}`),
	}

	t.Run("ok", func(t *testing.T) {
		var body string
		c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer test-key" {
				t.Errorf("authorization = %q", r.Header.Get("Authorization"))
			}
			raw, _ := io.ReadAll(r.Body)
			body = string(raw)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{
				"id":"gen-1",
				"model":"fixture-model",
				"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"{\"ok\":true}"}}],
				"usage":{"prompt_tokens":3,"completion_tokens":4,"cost":0.01}
			}`)
		}))
		got, err := c.Analyze(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if got.GenerationID != "gen-1" || got.ActualModel != "fixture-model" || got.FinishReason != "stop" {
			t.Fatalf("response = %+v", got)
		}
		if !got.Usage.Known || got.Usage.PromptTokens != 3 || !got.Cost.Known || got.Cost.Amount != "0.01" {
			t.Fatalf("usage = %+v cost = %+v", got.Usage, got.Cost)
		}
		if strings.Contains(body, "test-key") || !strings.Contains(body, `"stream":false`) || !strings.Contains(body, `"json_schema"`) {
			t.Fatalf("body = %s", body)
		}
	})

	t.Run("auth", func(t *testing.T) {
		c := newClient(t, statusHandler(http.StatusUnauthorized, `{"error":{"message":"nope","code":"auth"}}`))
		_, err := c.Analyze(context.Background(), req)
		var pe *analysis.ProviderError
		if !errors.As(err, &pe) || pe.Status != http.StatusUnauthorized {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("http200_error", func(t *testing.T) {
		c := newClient(t, statusHandler(http.StatusOK, `{"error":{"message":"provider","code":"bad"}}`))
		_, err := c.Analyze(context.Background(), req)
		var pe *analysis.ProviderError
		if !errors.As(err, &pe) || pe.Status != http.StatusOK {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("malformed_json", func(t *testing.T) {
		c := newClient(t, statusHandler(http.StatusOK, `not-json`))
		_, err := c.Analyze(context.Background(), req)
		if err == nil {
			t.Fatal("expected malformed json error")
		}
	})

	t.Run("usage_unknown", func(t *testing.T) {
		c := newClient(t, statusHandler(http.StatusOK, `{
			"id":"gen-2",
			"model":"fixture-model",
			"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"{}"}}],
			"usage":{"prompt_tokens":1,"completion_tokens":1}
		}`))
		got, err := c.Analyze(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if !got.Usage.Known || got.Cost.Known || got.Cost.Amount != "" {
			t.Fatalf("cost must stay unknown: %+v %+v", got.Usage, got.Cost)
		}
	})

	t.Run("cancel", func(t *testing.T) {
		c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			timer := time.NewTimer(2 * time.Second)
			defer timer.Stop()
			select {
			case <-r.Context().Done():
			case <-timer.C:
			}
		}))
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		_, err := c.Analyze(ctx, req)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("no_retry", func(t *testing.T) {
		var hits int32
		c := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&hits, 1)
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"message":"slow","code":"rate"}}`)
		}))
		_, err := c.Analyze(context.Background(), req)
		if err == nil {
			t.Fatal("expected provider error")
		}
		if atomic.LoadInt32(&hits) != 1 {
			t.Fatalf("hits = %d", hits)
		}
	})

	t.Run("body_limit", func(t *testing.T) {
		c := newClientLimited(t, 8, statusHandler(http.StatusOK, `{"id":"gen","model":"fixture-model"}`))
		_, err := c.Analyze(context.Background(), req)
		if err == nil {
			t.Fatal("expected body limit error")
		}
	})

	t.Run("model_mismatch", func(t *testing.T) {
		c := newClient(t, statusHandler(http.StatusOK, `{
			"id":"gen-3",
			"model":"other-model",
			"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"{}"}}],
			"usage":{"prompt_tokens":1,"completion_tokens":1,"cost":0}
		}`))
		_, err := c.Analyze(context.Background(), req)
		if !errors.Is(err, analysis.ErrCapability) {
			t.Fatalf("error = %v", err)
		}
	})
}

func newClient(t *testing.T, h http.Handler) *openrouter.Client {
	t.Helper()
	return newClientLimited(t, 0, h)
}

func newClientLimited(t *testing.T, limit int, h http.Handler) *openrouter.Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	httpClient := srv.Client()
	httpClient.Timeout = 2 * time.Second
	c, err := openrouter.New(openrouter.Config{
		APIKey:           "test-key",
		Model:            "fixture-model",
		Endpoint:         srv.URL,
		MaxResponseBytes: limit,
	}, httpClient)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func statusHandler(code int, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
	})
}
