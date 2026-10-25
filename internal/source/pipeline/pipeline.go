//go:build cgo

// Package pipeline orchestrates git collection, Java indexing, resolution,
// detectors, and test evidence import without importing back into source.
package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
	"github.com/jedrz/changegraph/internal/source/git"
	"github.com/jedrz/changegraph/internal/source/java"
)

// Request is one CollectFacts invocation for a repository snapshot range.
type Request struct {
	Repo           string
	Revisions      git.RevisionRange
	Options        Options
	EvidenceInputs []source.EvidenceInput
}

// Options configures indexing, migrations, and unchanged dependency paths.
type Options struct {
	Profile        source.LanguageProfile
	MigrationPaths []string
	Migrations     []source.MigrationSource
}

// Result is the integrated source analysis output for one snapshot.
type Result struct {
	Catalog      source.Catalog
	Dependencies source.DependencyIndex
	Facts        source.FactBatch
	Evidence     []review.Evidence
}

// CollectFacts runs collector → index → resolve → detectors → evidence import.
func CollectFacts(ctx context.Context, req Request) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(req.Repo) == "" {
		return Result{}, fmt.Errorf("repo path is required")
	}

	changes, err := git.Collect(ctx, req.Repo, req.Revisions, git.CollectOptions{})
	if err != nil {
		return Result{}, err
	}

	catalog, err := java.Index(ctx, changes, req.Options.Profile)
	if err != nil {
		return Result{}, err
	}

	deps, err := java.Resolve(ctx, catalog)
	if err != nil {
		return Result{}, err
	}

	migrations, err := loadMigrations(ctx, req.Repo, changes, req.Options)
	if err != nil {
		return Result{}, err
	}

	spring := java.DetectSpring(catalog, deps)
	contracts := java.DetectContracts(catalog, deps)
	data := java.DetectData(catalog, deps, migrations)
	facts := mergeFactBatches(changes.Snapshot, spring, contracts, data)

	var evidence []review.Evidence
	for _, input := range req.EvidenceInputs {
		ev, err := source.ImportEvidence(ctx, input, changes.Snapshot)
		if err != nil {
			return Result{}, err
		}
		evidence = append(evidence, ev...)
	}

	return Result{
		Catalog:      catalog,
		Dependencies: deps,
		Facts:        facts,
		Evidence:     evidence,
	}, nil
}

func loadMigrations(ctx context.Context, repo string, changes source.ChangeSet, opt Options) ([]source.MigrationSource, error) {
	out := append([]source.MigrationSource(nil), opt.Migrations...)
	if len(opt.MigrationPaths) == 0 {
		return out, nil
	}
	reader, err := git.Open(repo, changes)
	if err != nil {
		return nil, err
	}
	for _, path := range opt.MigrationPaths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := git.ValidatePath(repo, path); err != nil {
			continue
		}
		body, err := reader.Read(ctx, review.SideHead, path)
		if err != nil {
			if err == source.ErrNotFound {
				continue
			}
			return nil, fmt.Errorf("migration %s: %w", path, err)
		}
		out = append(out, source.MigrationSource{
			Path:        path,
			Side:        review.SideHead,
			ContentHash: hashBytes(body),
			Bytes:       body,
		})
	}
	return out, nil
}

func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func mergeFactBatches(snapshot review.SnapshotRef, batches ...source.FactBatch) source.FactBatch {
	merged := source.FactBatch{Snapshot: snapshot}
	seen := make(map[string]source.Fact)
	for _, batch := range batches {
		if batch.Snapshot.RepoID != "" {
			merged.Snapshot = batch.Snapshot
		}
		for _, f := range batch.Facts {
			key := factStableKey(f)
			if prev, ok := seen[key]; ok {
				if factsConflict(prev, f) {
					merged.Diagnostics = append(merged.Diagnostics, source.Diagnostic{
						Code:    "fact_conflict",
						Message: fmt.Sprintf("conflicting facts for %s/%s", f.Kind, f.Subject),
					})
				}
				continue
			}
			seen[key] = f
			merged.Facts = append(merged.Facts, f)
		}
		merged.Diagnostics = append(merged.Diagnostics, batch.Diagnostics...)
	}
	return merged
}

func factStableKey(f source.Fact) string {
	ref := ""
	if len(f.SourceRefs) > 0 {
		r := f.SourceRefs[0]
		ref = string(r.Side) + "\x00" + r.Path + "\x00" + string(r.SymbolID) + "\x00" + r.ContentHash
	}
	return f.Kind + "\x00" + f.Subject + "\x00" + ref
}

func factsConflict(a, b source.Fact) bool {
	if a.Type != b.Type || a.Value.Text != b.Value.Text || a.Certainty != b.Certainty {
		return true
	}
	return false
}
