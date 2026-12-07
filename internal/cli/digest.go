package cli

import (
	"os/exec"
	"strings"

	"github.com/jedrz/changegraph/internal/walk"
	"github.com/spf13/cobra"
)

// ParseGitLogNumstat parses `git log --pretty=format:COMMIT:%H --name-only` into a BehavioralDigest.
func ParseGitLogNumstat(baseSHA, headSHA, logOutput string) walk.BehavioralDigest {
	var (
		commits []walk.CommitSummary
		current *walk.CommitSummary
	)
	for _, line := range strings.Split(logOutput, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if sha, ok := strings.CutPrefix(line, "COMMIT:"); ok {
			if current != nil {
				commits = append(commits, *current)
			}
			current = &walk.CommitSummary{HeadSHA: sha}
			continue
		}
		if current != nil {
			current.Paths = append(current.Paths, line)
		}
	}
	if current != nil {
		commits = append(commits, *current)
	}
	return walk.BuildDigest(baseSHA, headSHA, commits)
}

// NewDigestCommand prints a multi-commit behavioral and boundary-drift digest as JSON.
func NewDigestCommand(deps Dependencies) *cobra.Command {
	var baseSHA, headSHA string
	cmd := &cobra.Command{
		Use:   "digest",
		Short: "Summarize multi-commit hot paths and cross-boundary drift between two revisions",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmdContext(cmd)
			repo, err := repoPath(cmd)
			if err != nil {
				return err
			}
			if strings.TrimSpace(baseSHA) == "" || strings.TrimSpace(headSHA) == "" {
				return usage("pass --base and --head revisions")
			}
			out, err := exec.CommandContext(ctx, "git", "-C", repo, "log", "--pretty=format:COMMIT:%H", "--name-only", baseSHA+".."+headSHA).Output()
			if err != nil {
				return failed("GIT", err.Error(), "verify --repo, --base, and --head")
			}
			digest := ParseGitLogNumstat(baseSHA, headSHA, string(out))
			return writeJSON(writer(cmd, deps), digest)
		},
	}
	cmd.Flags().StringVar(&baseSHA, "base", "", "start revision (exclusive)")
	cmd.Flags().StringVar(&headSHA, "head", "HEAD", "end revision (inclusive)")
	return cmd
}
