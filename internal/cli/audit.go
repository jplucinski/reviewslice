package cli

import (
	"os"
	"path/filepath"
	"time"

	"github.com/jedrz/changegraph/internal/adapters/sqlite"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/spf13/cobra"
)

// NewAuditCommand exposes non-blocking post-merge audit recording and summary reporting.
func NewAuditCommand(deps Dependencies) *cobra.Command {
	auditCmd := &cobra.Command{
		Use:   "audit",
		Short: "Record and summarize non-blocking post-merge audits",
	}

	var (
		id, head, class, auditor, cause, notes string
		defect                                 bool
	)
	recordCmd := &cobra.Command{
		Use:   "record",
		Short: "Record one post-merge audit outcome",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmdContext(cmd)
			dir, err := auditStateDir(cmd)
			if err != nil {
				return err
			}
			store, err := sqlite.New(ctx, filepath.Join(dir, "state.db"))
			if err != nil {
				return failed("STATE", err.Error(), "check --state-dir permissions")
			}
			defer store.Close()

			c := engine.EscapeCause(cause)
			if c == "" && !defect {
				c = engine.CauseNone
			}
			rec := engine.AuditRecord{
				ID:           id,
				HeadSHA:      head,
				MatchedClass: class,
				AuditorID:    auditor,
				DefectFound:  defect,
				Cause:        c,
				Notes:        notes,
				RecordedAt:   time.Now().UTC(),
			}
			if err := store.SaveAudit(ctx, rec); err != nil {
				return usage(err.Error())
			}
			return writeJSON(writer(cmd, deps), rec)
		},
	}
	recordCmd.Flags().StringVar(&id, "id", "", "audit record id")
	recordCmd.Flags().StringVar(&head, "head", "", "audited merge HEAD SHA")
	recordCmd.Flags().StringVar(&class, "class", "", "authorized class name")
	recordCmd.Flags().StringVar(&auditor, "auditor", "", "auditor identifier")
	recordCmd.Flags().BoolVar(&defect, "defect", false, "whether an escaped defect was found")
	recordCmd.Flags().StringVar(&cause, "cause", "", "escape cause (inadequate_check|wrong_spec|env_assumption_violated|verification_infra_failure|no_defect)")
	recordCmd.Flags().StringVar(&notes, "notes", "", "audit notes")

	summaryCmd := &cobra.Command{
		Use:   "summary",
		Short: "Summarize recorded post-merge audits",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmdContext(cmd)
			dir, err := auditStateDir(cmd)
			if err != nil {
				return err
			}
			store, err := sqlite.New(ctx, filepath.Join(dir, "state.db"))
			if err != nil {
				return failed("STATE", err.Error(), "check --state-dir permissions")
			}
			defer store.Close()

			records, err := store.ListAudits(ctx)
			if err != nil {
				return failed("STATE", err.Error(), "check --state-dir database")
			}
			return writeJSON(writer(cmd, deps), engine.SummarizeAudits(records))
		},
	}

	auditCmd.AddCommand(recordCmd, summaryCmd)
	return auditCmd
}

func auditStateDir(cmd *cobra.Command) (string, error) {
	dir, _ := cmd.Flags().GetString("state-dir")
	if dir == "" {
		repo, err := repoPath(cmd)
		if err != nil {
			return "", err
		}
		dir, err = statePath(cmd, repo)
		if err != nil {
			return "", err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", failed("STATE", err.Error(), "check --state-dir permissions")
	}
	return dir, nil
}
