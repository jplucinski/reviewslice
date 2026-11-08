package cli_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/cli"
)

const (
	doctorCorrelation = "corr-q54"
	doctorJobState    = "INTERRUPTED"
	doctorProvenance  = "stale"
	doctorSource      = "class CanaryCode { void run() {} }"
	doctorSecret      = "sk-q54doctorkanary"
	doctorConfig      = "model=test\napi_key=" + doctorSecret

	nextRepo    = "pass a git repository with --repo"
	nextStorage = "free space on the state volume and run doctor again"
	next429     = "wait for the provider rate limit and retry the analysis"
)

func TestDoctor(t *testing.T) {
	t.Run("healthy", func(t *testing.T) {
		sender := &doctorSender{}
		got := runDoctor(t, cli.DoctorRequest{
			CorrelationID: doctorCorrelation,
			JobState:      doctorJobState,
			Provenance:    doctorProvenance,
			Budgets: []cli.BudgetLine{{
				ID:             "analysis-1",
				LimitMicros:    100,
				SpentMicros:    20,
				ReservedMicros: 70,
				Status:         "partial",
			}},
			SourceText:    doctorSource,
			Config:        doctorConfig,
			PreviewBundle: true,
			Redactor:      redactedConfig{},
			Sender:        sender,
		})
		if got.CorrelationID != doctorCorrelation || got.JobState != doctorJobState || got.Provenance != doctorProvenance {
			t.Fatalf("identity %+v", got)
		}
		if len(got.Budgets) != 1 || got.Budgets[0].ID != "analysis-1" || got.Budgets[0].LimitMicros != 100 || got.Budgets[0].SpentMicros != 20 || got.Budgets[0].ReservedMicros != 70 || got.Budgets[0].Status != "partial" {
			t.Fatalf("budgets %+v", got.Budgets)
		}
		if len(got.Findings) != 0 {
			t.Fatalf("findings %+v", got.Findings)
		}
		assertPrivate(t, got)
		if !got.Bundle.Preview || got.Bundle.Saved || got.Sent || sender.called {
			t.Fatalf("bundle %+v sent %v sender %v", got.Bundle, got.Sent, sender.called)
		}
		if len(got.Bundle.Entries) == 0 || got.Bundle.Config == "" || !strings.Contains(got.Bundle.Config, "[REDACTED]") {
			t.Fatalf("preview %+v", got.Bundle)
		}
	})

	t.Run("provider429", func(t *testing.T) {
		req := baseDoctorRequest()
		req.Provider429 = true
		req.JobState = "RETRY_WAIT"
		got := runDoctor(t, req)
		if got.JobState != "RETRY_WAIT" {
			t.Fatalf("job %s", got.JobState)
		}
		assertFinding(t, got, req, "PROVIDER_429", next429)
	})

	t.Run("storage_full", func(t *testing.T) {
		req := baseDoctorRequest()
		req.StorageFull = true
		got := runDoctor(t, req)
		assertFinding(t, got, req, "STORAGE_FULL", nextStorage)
	})

	t.Run("repo_missing", func(t *testing.T) {
		req := baseDoctorRequest()
		req.RepoMissing = true
		req.JobState = "UNKNOWN"
		req.Provenance = "UNKNOWN"
		got := runDoctor(t, req)
		if got.JobState != "UNKNOWN" || got.Provenance != "UNKNOWN" {
			t.Fatalf("status job %s provenance %s", got.JobState, got.Provenance)
		}
		assertFinding(t, got, req, "REPO_MISSING", nextRepo)
	})
}

func baseDoctorRequest() cli.DoctorRequest {
	return cli.DoctorRequest{
		CorrelationID: doctorCorrelation,
		JobState:      doctorJobState,
		Provenance:    doctorProvenance,
		Budgets: []cli.BudgetLine{{
			ID:             "analysis-1",
			LimitMicros:    100,
			SpentMicros:    0,
			ReservedMicros: 70,
			Status:         "partial",
		}},
		SourceText: doctorSource,
		Config:     doctorConfig,
		Sender:     &doctorSender{},
	}
}

func runDoctor(t *testing.T, req cli.DoctorRequest) cli.DiagnosticReport {
	t.Helper()
	got, err := cli.Doctor(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func assertFinding(t *testing.T, got cli.DiagnosticReport, req cli.DoctorRequest, code, next string) {
	t.Helper()
	if got.CorrelationID != doctorCorrelation || len(got.Budgets) != 1 {
		t.Fatalf("report %+v", got)
	}
	if len(got.Findings) != 1 {
		t.Fatalf("findings %+v", got.Findings)
	}
	f := got.Findings[0]
	if f.Code != code || f.NextAction != next || f.Description == "" {
		t.Fatalf("finding %+v", f)
	}
	sender := req.Sender.(*doctorSender)
	if got.Sent || got.Bundle.Saved || sender.called {
		t.Fatalf("sent %+v sender %v", got.Bundle, sender.called)
	}
	assertPrivate(t, got)
}

func assertPrivate(t *testing.T, got cli.DiagnosticReport) {
	t.Helper()
	if got.IncludesCode || got.IncludesSecrets {
		t.Fatalf("inclusion code %v secrets %v", got.IncludesCode, got.IncludesSecrets)
	}
	body, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	if strings.Contains(text, doctorSource) || strings.Contains(text, doctorSecret) {
		t.Fatalf("report leaked private data: %s", text)
	}
}

type redactedConfig struct{}

func (redactedConfig) Redact(context.Context, string) (string, error) {
	return "model=test\napi_key=[REDACTED]", nil
}

type doctorSender struct {
	called bool
}

func (s *doctorSender) Send(context.Context, cli.DiagnosticReport) error {
	s.called = true
	return nil
}
