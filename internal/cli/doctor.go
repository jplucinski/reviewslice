package cli

import (
	"context"
	"strings"
)

const (
	nextRepoMissing = "pass a git repository with --repo"
	nextStorageFull = "free space on the state volume and run doctor again"
	nextProvider429 = "wait for the provider rate limit and retry the analysis"
)

// BudgetLine is one analysis budget visible in a diagnostic report.
// Status keeps unknown, partial, and stale values.
type BudgetLine struct {
	ID             string `json:"id"`
	LimitMicros    int64  `json:"limitMicros"`
	SpentMicros    int64  `json:"spentMicros"`
	ReservedMicros int64  `json:"reservedMicros"`
	Status         string `json:"status"`
}

// DiagnosticFinding is one doctor condition with a next action.
type DiagnosticFinding struct {
	Code        string `json:"code"`
	Description string `json:"description"`
	NextAction  string `json:"nextAction"`
}

// BundlePreview is the manifest shown before any bundle is saved or sent.
type BundlePreview struct {
	Preview bool     `json:"preview"`
	Saved   bool     `json:"saved"`
	Entries []string `json:"entries"`
	Config  string   `json:"config,omitempty"`
}

// DiagnosticReport is the opt-in local doctor result.
type DiagnosticReport struct {
	CorrelationID   string              `json:"correlationId"`
	JobState        string              `json:"jobState"`
	Provenance      string              `json:"provenance"`
	Budgets         []BudgetLine        `json:"budgets"`
	Findings        []DiagnosticFinding `json:"findings"`
	Bundle          BundlePreview       `json:"bundle"`
	Sent            bool                `json:"sent"`
	IncludesCode    bool                `json:"includesCode"`
	IncludesSecrets bool                `json:"includesSecrets"`
}

// ConfigRedactor returns configuration text safe to place in a preview.
type ConfigRedactor interface {
	Redact(ctx context.Context, config string) (string, error)
}

// BundleSender delivers a finished bundle. Doctor does not call it.
type BundleSender interface {
	Send(ctx context.Context, report DiagnosticReport) error
}

// DoctorRequest is the local evidence doctor is allowed to read.
// SourceText and Config are inputs to omit or redact, not report fields.
type DoctorRequest struct {
	CorrelationID string
	JobState      string
	Provenance    string
	Budgets       []BudgetLine
	RepoMissing   bool
	StorageFull   bool
	Provider429   bool
	SourceText    string
	Config        string
	PreviewBundle bool
	Redactor      ConfigRedactor
	Sender        BundleSender
}

// Doctor builds a diagnostic report. It does not save or send a bundle.
func Doctor(ctx context.Context, req DoctorRequest) (DiagnosticReport, error) {
	if ctx == nil {
		return DiagnosticReport{}, usage("context is required")
	}
	if err := ctx.Err(); err != nil {
		return DiagnosticReport{}, err
	}

	budgets := make([]BudgetLine, len(req.Budgets))
	copy(budgets, req.Budgets)
	findings := make([]DiagnosticFinding, 0, 3)
	if req.RepoMissing {
		findings = append(findings, DiagnosticFinding{
			Code:        "REPO_MISSING",
			Description: "repository is missing",
			NextAction:  nextRepoMissing,
		})
	}
	if req.StorageFull {
		findings = append(findings, DiagnosticFinding{
			Code:        "STORAGE_FULL",
			Description: "state storage is full",
			NextAction:  nextStorageFull,
		})
	}
	if req.Provider429 {
		findings = append(findings, DiagnosticFinding{
			Code:        "PROVIDER_429",
			Description: "provider returned 429",
			NextAction:  nextProvider429,
		})
	}

	bundle := BundlePreview{Entries: []string{}}
	if req.PreviewBundle {
		bundle.Preview = true
		bundle.Entries = []string{"correlation.json", "job-state.json", "budgets.json"}
		config, err := previewConfig(ctx, req)
		if err != nil {
			return DiagnosticReport{}, err
		}
		if config != "" {
			bundle.Entries = append(bundle.Entries, "config.txt")
			bundle.Config = config
		}
	}

	return DiagnosticReport{
		CorrelationID: strings.TrimSpace(req.CorrelationID),
		JobState:      keptStatus(req.JobState),
		Provenance:    keptStatus(req.Provenance),
		Budgets:       budgets,
		Findings:      findings,
		Bundle:        bundle,
	}, nil
}

func previewConfig(ctx context.Context, req DoctorRequest) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if strings.TrimSpace(req.Config) == "" || req.Redactor == nil {
		return "", nil
	}
	redacted, err := req.Redactor.Redact(ctx, req.Config)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	redacted = strings.TrimSpace(redacted)
	if redacted == "" {
		return "", nil
	}
	if req.SourceText != "" && strings.Contains(redacted, req.SourceText) {
		return "", nil
	}
	if strings.Contains(redacted, req.Config) {
		return "", nil
	}
	return redacted, nil
}

func keptStatus(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "UNKNOWN"
	}
	return value
}
