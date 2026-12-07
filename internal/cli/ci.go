package cli

import (
	"context"
	"encoding/json"
	"os"
	"strings"

	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/spf13/cobra"
)

const (
	// ExitPolicyGap is a report for this HEAD whose policy gaps are still open.
	ExitPolicyGap = 3
	// ExitSnapshot is a report bound to a different HEAD than the revision under check.
	ExitSnapshot = 5
	// ExitBundleInvalid is a report whose proof bundle is blocked or fails independence checks.
	ExitBundleInvalid = 6
)

// PipelineExample is a CI job that only checks a report. It does not post or merge.
const PipelineExample = `# Read-only check. This job does not post a review and does not merge.
name: changegraph-report
on:
  pull_request:
jobs:
  report:
    runs-on: ubuntu-24.04
    steps:
      - uses: actions/checkout@v4
      - name: check report SHA and policy
        run: changegraph ci --file changegraph-report.json --head "$GITHUB_SHA"
`

// WaiverRef is one waiver carried in an exported report.
type WaiverRef struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Summary string `json:"summary,omitempty"`
}

// SnapshotGate is the typed CI result for one report.
type SnapshotGate struct {
	Exit          int         `json:"exit"`
	Code          string      `json:"code"`
	ReadOnly      bool        `json:"readOnly"`
	Posted        bool        `json:"posted"`
	Approved      bool        `json:"approved"`
	HeadSHA       string      `json:"headSha"`
	ReportHead    string      `json:"reportHeadSha"`
	PolicyVersion string      `json:"policyVersion"`
	Gaps          []string    `json:"gaps"`
	Waivers       []WaiverRef `json:"waivers"`
}

// ReviewPublisher is a side effect the default CI path does not call.
type ReviewPublisher interface {
	Post(ctx context.Context, body string) error
	Approve(ctx context.Context, headSHA string) error
}

// SnapshotGateInput is a rendered JSON report and the HEAD CI is checking.
type SnapshotGateInput struct {
	Report  []byte
	HeadSHA string
	Mutator ReviewPublisher
}

type exportedReport struct {
	PolicyVersion string `json:"policyVersion"`
	Snapshot      struct {
		HeadSHA string `json:"headSha"`
	} `json:"snapshot"`
	Gaps   []string `json:"gaps"`
	Waiver struct {
		Records []WaiverRef `json:"records"`
	} `json:"waiver"`
	Coverage struct {
		Snapshot struct {
			HeadSHA string `json:"headSha"`
		} `json:"snapshot"`
	} `json:"coverage"`
	ProofBundle *presentation.ProofBundle `json:"proofBundle,omitempty"`
}

// ValidateSnapshot checks a report SHA and policy. It does not post, approve, or rewrite the review.
func ValidateSnapshot(ctx context.Context, in SnapshotGateInput) (SnapshotGate, error) {
	if ctx == nil {
		return SnapshotGate{}, usage("context is required")
	}
	if err := ctx.Err(); err != nil {
		return SnapshotGate{}, err
	}
	_ = in.Mutator

	head := strings.TrimSpace(in.HeadSHA)
	if head == "" {
		return SnapshotGate{}, usage("pass the revision with --head")
	}
	var doc exportedReport
	if err := json.Unmarshal(in.Report, &doc); err != nil {
		return SnapshotGate{}, usage("report is not JSON")
	}
	reportHead := strings.TrimSpace(doc.Snapshot.HeadSHA)
	if reportHead == "" {
		return SnapshotGate{}, usage("report has no snapshot headSha")
	}

	gaps := make([]string, 0, len(doc.Gaps))
	for _, gap := range doc.Gaps {
		gap = strings.TrimSpace(gap)
		if gap != "" {
			gaps = append(gaps, gap)
		}
	}
	waivers := doc.Waiver.Records
	if waivers == nil {
		waivers = []WaiverRef{}
	}

	result := SnapshotGate{
		ReadOnly:      true,
		Posted:        false,
		Approved:      false,
		HeadSHA:       head,
		ReportHead:    reportHead,
		PolicyVersion: doc.PolicyVersion,
		Gaps:          gaps,
		Waivers:       waivers,
	}
	coverageHead := strings.TrimSpace(doc.Coverage.Snapshot.HeadSHA)
	if reportHead != head || (coverageHead != "" && coverageHead != head) {
		result.Exit = ExitSnapshot
		result.Code = "SNAPSHOT_MISMATCH"
		return result, nil
	}
	if len(gaps) > 0 {
		result.Exit = ExitPolicyGap
		result.Code = "POLICY_GAP"
		return result, nil
	}
	if doc.ProofBundle != nil {
		if code, ok := validateProofBundle(*doc.ProofBundle, head); !ok {
			if code == "SNAPSHOT_MISMATCH" {
				result.Exit = ExitSnapshot
			} else {
				result.Exit = ExitBundleInvalid
			}
			result.Code = code
			return result, nil
		}
	}
	result.Exit = ExitOK
	result.Code = "OK"
	return result, nil
}

func validateProofBundle(b presentation.ProofBundle, head string) (string, bool) {
	if strings.TrimSpace(b.HeadSHA) != head {
		return "SNAPSHOT_MISMATCH", false
	}
	switch b.AcceptanceMode {
	case presentation.ModeBlocked:
		return "BUNDLE_BLOCKED", false
	case presentation.ModeAutoAccepted:
		if strings.TrimSpace(b.MatchedClass) == "" || strings.TrimSpace(b.AuthorizedBy) == "" || len(b.Escalations) > 0 || len(b.Evidence) == 0 {
			return "BUNDLE_INVALID", false
		}
		for _, ev := range b.Evidence {
			if ev.Outcome != "PASSED" || !ev.AuthorityOK || !ev.ExecutionOK || !ev.ReasoningOK {
				return "BUNDLE_INVALID", false
			}
		}
		return "", true
	case presentation.ModeHumanException:
		return "", true
	default:
		return "BUNDLE_INVALID", false
	}
}

// NewCICommand checks an exported report against a HEAD. The command does not change the review.
func NewCICommand(deps Dependencies) *cobra.Command {
	cmd := &cobra.Command{
		Use:           "ci",
		Short:         "Check a report against HEAD and policy without changing the review",
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			file, _ := cmd.Flags().GetString("file")
			head, _ := cmd.Flags().GetString("head")
			body, err := os.ReadFile(file)
			if err != nil {
				return failed("REPORT", err.Error(), "pass the JSON report with --file")
			}
			result, err := ValidateSnapshot(cmdContext(cmd), SnapshotGateInput{
				Report:  body,
				HeadSHA: head,
			})
			if err != nil {
				return err
			}
			if err := writeJSON(writer(cmd, deps), result); err != nil {
				return err
			}
			return ciError(result)
		},
	}
	cmd.Flags().String("file", "", "JSON report to check")
	cmd.Flags().String("head", "", "revision the report must match")
	_ = cmd.MarkFlagRequired("file")
	_ = cmd.MarkFlagRequired("head")
	return cmd
}

func ciError(result SnapshotGate) error {
	switch result.Exit {
	case ExitOK:
		return nil
	case ExitPolicyGap:
		return &Error{
			Exit:            ExitPolicyGap,
			Code:            "POLICY_GAP",
			Description:     "report has open policy gaps",
			SuggestedAction: "export again after the gaps are closed",
		}
	case ExitSnapshot:
		return &Error{
			Exit:            ExitSnapshot,
			Code:            "SNAPSHOT_MISMATCH",
			Description:     "report HEAD does not match the checked revision",
			SuggestedAction: "export the report for this HEAD",
		}
	case ExitBundleInvalid:
		return &Error{
			Exit:            ExitBundleInvalid,
			Code:            result.Code,
			Description:     "proof bundle did not satisfy verification requirements",
			SuggestedAction: "resolve escalations or re-run independent checks and re-export",
		}
	default:
		return &Error{
			Exit:            result.Exit,
			Code:            result.Code,
			Description:     "report check failed",
			SuggestedAction: "export a JSON report for this HEAD",
		}
	}
}
