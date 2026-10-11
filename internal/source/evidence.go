package source

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"strings"

	"github.com/jedrz/changegraph/internal/review"
)

// ErrExternalEntity means the report declared a DTD or entity and was not read.
var ErrExternalEntity = errors.New("external xml entity blocked")

// ExecutionManifest ties a test report to one snapshot and one execution.
type ExecutionManifest struct {
	Snapshot    review.SnapshotRef
	ExecutionID string
}

// EvidenceInput is discovered test ids plus an optional JUnit report.
// ReportXML is data. ImportEvidence does not build or run the repository.
type EvidenceInput struct {
	Discovered []string
	ReportXML  []byte
	Manifest   *ExecutionManifest
}

// ImportEvidence turns discovered tests and a JUnit report into review evidence.
// A discovered test absent from the report is NOT_RUN. PASSED requires a manifest
// for the given snapshot. failed, skipped and stale stay as reported.
func ImportEvidence(ctx context.Context, input EvidenceInput, snapshot review.SnapshotRef) ([]review.Evidence, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if blockedEntity(input.ReportXML) {
		return nil, ErrExternalEntity
	}
	cases, err := parseCases(input.ReportXML)
	if err != nil {
		return nil, err
	}
	ok, executionID := manifestFor(input.Manifest, snapshot)
	seen := map[string]bool{}
	var out []review.Evidence
	for _, c := range cases {
		id := caseID(c)
		seen[id] = true
		outcome := caseOutcome(c, ok)
		ev := review.Evidence{
			ID:      review.EvidenceID(id),
			Kind:    "test",
			Outcome: outcome,
		}
		if ok && outcome != review.OutcomeNotRun {
			ev.ExecutionID = executionID
		}
		out = append(out, ev)
	}
	for _, name := range input.Discovered {
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, review.Evidence{
			ID:      review.EvidenceID(name),
			Kind:    "test",
			Outcome: review.OutcomeNotRun,
		})
	}
	return out, nil
}

func manifestFor(m *ExecutionManifest, snapshot review.SnapshotRef) (bool, string) {
	if m == nil || m.ExecutionID == "" || m.Snapshot != snapshot {
		return false, ""
	}
	return true, m.ExecutionID
}

func caseOutcome(c xmlCase, manifestOK bool) review.EvidenceOutcome {
	switch {
	case c.Failure != nil || c.Error != nil || strings.EqualFold(c.Status, "failed"):
		return review.OutcomeFailed
	case c.Skipped != nil || strings.EqualFold(c.Status, "skipped"):
		return review.EvidenceOutcome("SKIPPED")
	case strings.EqualFold(c.Status, "stale"):
		return review.OutcomeStale
	case manifestOK:
		return review.OutcomePassed
	default:
		return review.OutcomeUnknown
	}
}

func caseID(c xmlCase) string {
	if c.Classname == "" {
		return c.Name
	}
	if c.Name == "" {
		return c.Classname
	}
	return c.Classname + "." + c.Name
}

func blockedEntity(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	s := strings.ToLower(string(b))
	return strings.Contains(s, "<!doctype") || strings.Contains(s, "<!entity")
}

type xmlReport struct {
	Cases  []xmlCase   `xml:"testcase"`
	Suites []xmlReport `xml:"testsuite"`
}

type xmlCase struct {
	Name      string    `xml:"name,attr"`
	Classname string    `xml:"classname,attr"`
	Status    string    `xml:"status,attr"`
	Failure   *struct{} `xml:"failure"`
	Error     *struct{} `xml:"error"`
	Skipped   *struct{} `xml:"skipped"`
}

func parseCases(b []byte) ([]xmlCase, error) {
	if len(bytes.TrimSpace(b)) == 0 {
		return nil, nil
	}
	var doc xmlReport
	if err := xml.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	var cases []xmlCase
	collectCases(doc, &cases)
	return cases, nil
}

func collectCases(doc xmlReport, out *[]xmlCase) {
	*out = append(*out, doc.Cases...)
	for _, suite := range doc.Suites {
		collectCases(suite, out)
	}
}
