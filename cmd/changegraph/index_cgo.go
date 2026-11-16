//go:build cgo

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jedrz/changegraph/internal/cli"
	"github.com/jedrz/changegraph/internal/source"
	"github.com/jedrz/changegraph/internal/source/git"
	"github.com/jedrz/changegraph/internal/source/java"
	"github.com/jedrz/changegraph/internal/source/pipeline"
	"github.com/spf13/cobra"
)

type indexReport struct {
	Repo         string   `json:"repo"`
	Base         string   `json:"base"`
	Head         string   `json:"head"`
	Committed    []string `json:"committed"`
	Dirty        []string `json:"dirty"`
	Indexed      []string `json:"indexed"`
	Files        int      `json:"files"`
	Symbols      int      `json:"symbols"`
	Facts        int      `json:"facts"`
	Dependencies int      `json:"dependencies"`
	Omissions    int      `json:"omissions"`
	Note         string   `json:"note,omitempty"`
}

func indexCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "index",
		Short: "Index Java files changed between two git revisions",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			repo, err := cmd.Flags().GetString("repo")
			if err != nil {
				return err
			}
			if strings.TrimSpace(repo) == "" {
				repo = "."
			}
			base, err := cmd.Flags().GetString("base")
			if err != nil {
				return err
			}
			head, err := cmd.Flags().GetString("head")
			if err != nil {
				return err
			}
			report, err := indexRepo(ctx, repo, base, head)
			if err != nil {
				return err
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetEscapeHTML(false)
			if err := enc.Encode(report); err != nil {
				return &cli.Error{
					Exit:            cli.ExitFailed,
					Code:            "OUTPUT",
					Description:     "index report could not be written",
					SuggestedAction: "retry index",
				}
			}
			return nil
		},
	}
	cmd.Flags().String("base", "", "base revision; default is the parent of HEAD, or the empty tree")
	cmd.Flags().String("head", "", "head revision; default is HEAD")
	return cmd
}

func indexRepo(ctx context.Context, repo, base, head string) (indexReport, error) {
	report, _, err := indexSnapshot(ctx, repo, base, head)
	return report, err
}

func indexSnapshot(ctx context.Context, repo, base, head string) (indexReport, *java.Catalog, error) {
	if err := ctx.Err(); err != nil {
		return indexReport{}, nil, err
	}
	abs, err := gitRev(ctx, repo, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return indexReport{}, nil, &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "NOT_A_REPOSITORY",
			Description:     "path is not a git work tree",
			SuggestedAction: "pass a git repository with --repo",
		}
	}
	_ = abs
	if strings.TrimSpace(head) == "" {
		head = "HEAD"
	}
	var dependencyPaths []string
	if strings.TrimSpace(base) == "" {
		parent, err := gitRev(ctx, repo, "rev-parse", "--verify", "--end-of-options", head+"~1")
		if err != nil {
			base = head
			dependencyPaths, err = javaFilesAt(ctx, repo, head)
			if err != nil {
				return indexReport{}, nil, err
			}
		} else {
			base = parent
		}
	}
	collected, err := git.Collect(ctx, repo, git.RevisionRange{Base: base, Head: head}, git.CollectOptions{})
	if err != nil {
		return indexReport{}, nil, &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "INDEX",
			Description:     err.Error(),
			SuggestedAction: "check the repository and the base and head revisions",
		}
	}
	for _, file := range collected.DirtyManifest {
		if file.Deleted || !isJava(file.Path) {
			continue
		}
		dependencyPaths = append(dependencyPaths, file.Path)
	}
	res, err := pipeline.CollectFacts(ctx, pipeline.Request{
		Repo:      repo,
		Revisions: git.RevisionRange{Base: base, Head: head},
		Options:   pipeline.Options{Profile: source.LanguageProfile{DependencyPaths: dependencyPaths}},
	})
	if err != nil {
		return indexReport{}, nil, &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "INDEX",
			Description:     err.Error(),
			SuggestedAction: "check the repository and the base and head revisions",
		}
	}
	report := indexReport{
		Repo:         repo,
		Base:         res.Facts.Snapshot.BaseSHA,
		Head:         res.Facts.Snapshot.HeadSHA,
		Committed:    make([]string, 0, len(collected.Changes)),
		Dirty:        make([]string, 0, len(collected.DirtyManifest)),
		Indexed:      []string{},
		Facts:        len(res.Facts.Facts),
		Dependencies: len(res.Dependencies.Edges),
	}
	if res.Facts.Snapshot.BaseSHA == "" {
		report.Base = base
		report.Head = head
	}
	for _, change := range collected.Changes {
		report.Committed = append(report.Committed, change.Path)
	}
	for _, file := range collected.DirtyManifest {
		report.Dirty = append(report.Dirty, file.Path)
	}
	var catalog *java.Catalog
	if cat, ok := res.Catalog.(*java.Catalog); ok && cat != nil {
		catalog = cat
		report.Files = len(cat.Files())
		report.Symbols = len(cat.Symbols())
		report.Omissions = len(cat.Omissions())
		seen := map[string]struct{}{}
		for _, file := range cat.Files() {
			if _, ok := seen[file.Path]; ok {
				continue
			}
			seen[file.Path] = struct{}{}
			report.Indexed = append(report.Indexed, file.Path)
		}
	}
	if len(report.Indexed) == 0 {
		report.Note = "no .java files in the commit range or the uncommitted changes"
	}
	return report, catalog, nil
}

func isJava(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".java")
}

func javaFilesAt(ctx context.Context, repo, rev string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", repo, "ls-tree", "-r", "--name-only", "--end-of-options", rev)
	cmd.Env = append(cmd.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	if err != nil {
		return nil, &cli.Error{
			Exit:            cli.ExitFailed,
			Code:            "GIT",
			Description:     "the revision file list could not be read",
			SuggestedAction: "check that the head revision exists",
		}
	}
	var paths []string
	for _, line := range strings.Split(string(out), "\n") {
		path := strings.TrimSpace(line)
		if path == "" {
			continue
		}
		if strings.EqualFold(filepath.Ext(path), ".java") {
			paths = append(paths, path)
		}
	}
	return paths, nil
}

func gitRev(ctx context.Context, repo string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repo}, args...)...)
	cmd.Env = append(cmd.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	sha := strings.TrimSpace(string(out))
	if sha == "" {
		return "", fmt.Errorf("git returned an empty result")
	}
	return sha, nil
}
