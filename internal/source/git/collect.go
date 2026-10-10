// Package git snapshots a repository through the git CLI.
// It resolves refs to commit SHAs and never checks out or builds the tree.
package git

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

// ErrNotRepository means the path is not a git worktree.
var ErrNotRepository = errors.New("not a git repository")

// ErrUnknownRef means base or head does not name a commit.
var ErrUnknownRef = errors.New("unknown git ref")

// RevisionRange is the base and head revision to bind into a session.
// Values may be refs; Collect stores commit SHAs.
type RevisionRange struct {
	Base string
	Head string
}

// CollectOptions is the zero-value configuration for Collect.
type CollectOptions struct{}

// Collect binds repo, base SHA, head SHA, and an optional dirty-tree hash.
// Changed entries are the commit diff. The dirty manifest is a separate overlay.
func Collect(ctx context.Context, repo string, revisions RevisionRange, _ CollectOptions) (source.ChangeSet, error) {
	if err := ctx.Err(); err != nil {
		return source.ChangeSet{}, err
	}
	if strings.TrimSpace(repo) == "" {
		return source.ChangeSet{}, fmt.Errorf("repo path is required")
	}
	if revisions.Base == "" || revisions.Head == "" || strings.HasPrefix(revisions.Base, "-") || strings.HasPrefix(revisions.Head, "-") {
		return source.ChangeSet{}, fmt.Errorf("%w: %q..%q", ErrUnknownRef, revisions.Base, revisions.Head)
	}
	abs, err := filepath.Abs(repo)
	if err != nil {
		return source.ChangeSet{}, fmt.Errorf("repo path: %w", err)
	}

	base, err := resolveCommit(ctx, abs, revisions.Base)
	if err != nil {
		return source.ChangeSet{}, err
	}
	head, err := resolveCommit(ctx, abs, revisions.Head)
	if err != nil {
		return source.ChangeSet{}, err
	}
	paths, err := diffPaths(ctx, abs, base, head)
	if err != nil {
		return source.ChangeSet{}, err
	}

	changes := make([]source.Change, 0, len(paths))
	omissions := make([]source.Omission, 0)
	for _, path := range paths {
		if err := validGitPath(path); err != nil {
			omissions = append(omissions, source.Omission{Path: path, Reason: "invalid path"})
			continue
		}
		baseHash, baseOK, err := blobHash(ctx, abs, base, path)
		if err != nil {
			return source.ChangeSet{}, err
		}
		headHash, headOK, err := blobHash(ctx, abs, head, path)
		if err != nil {
			return source.ChangeSet{}, err
		}
		if !baseOK && !headOK {
			omissions = append(omissions, source.Omission{Path: path, Reason: "unreadable"})
			continue
		}
		change := source.Change{Path: path}
		if baseOK {
			change.BaseHash = baseHash
		}
		if headOK {
			change.HeadHash = headHash
		}
		changes = append(changes, change)
	}
	slices.SortFunc(changes, func(a, b source.Change) int {
		return strings.Compare(a.Path, b.Path)
	})

	dirty, dirtyHash, err := dirtyManifest(ctx, abs, head)
	if err != nil {
		return source.ChangeSet{}, err
	}
	completeness := source.CompletenessComplete
	if len(omissions) > 0 {
		completeness = source.CompletenessPartial
	}
	return source.ChangeSet{
		Snapshot: review.SnapshotRef{
			RepoID:           review.RepoID(abs),
			BaseSHA:          base,
			HeadSHA:          head,
			DirtyContentHash: dirtyHash,
		},
		Changes:       changes,
		Omissions:     omissions,
		DirtyManifest: dirty,
		Completeness:  completeness,
	}, nil
}

func resolveCommit(ctx context.Context, repo, ref string) (string, error) {
	out, err := gitOutput(ctx, repo, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return "", err
	}
	sha := strings.TrimSpace(string(out))
	if sha == "" {
		return "", fmt.Errorf("%w: %s", ErrUnknownRef, ref)
	}
	return sha, nil
}

func diffPaths(ctx context.Context, repo, base, head string) ([]string, error) {
	out, err := gitOutput(ctx, repo, "diff", "-z", "--name-only", "--no-renames", "--end-of-options", base, head)
	if err != nil {
		return nil, err
	}
	paths := splitNUL(out)
	slices.Sort(paths)
	return paths, nil
}

func blobHash(ctx context.Context, repo, sha, path string) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	cmd := exec.CommandContext(ctx, "git", "-C", repo, "rev-parse", "--verify", "--end-of-options", sha+":"+path)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", false, ctx.Err()
		}
		msg := stderr.String()
		low := strings.ToLower(msg)
		if blobMissing(low) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("blob %s:%s: %w", sha, path, classifyGit(err, msg))
	}
	return strings.TrimSpace(string(out)), true, nil
}

// blobMissing reports a path that is not a blob in that commit.
// Git for Windows answers that case with "Needed a single revision".
func blobMissing(stderr string) bool {
	return strings.Contains(stderr, "does not exist") ||
		strings.Contains(stderr, "not a valid object") ||
		strings.Contains(stderr, "exists on disk") ||
		strings.Contains(stderr, "needed a single revision")
}

func dirtyManifest(ctx context.Context, repo, headSHA string) ([]source.DirtyFile, string, error) {
	work, err := resolveCommit(ctx, repo, "HEAD")
	if err != nil {
		if errors.Is(err, ErrUnknownRef) {
			return []source.DirtyFile{}, "", nil
		}
		return nil, "", err
	}
	if work != headSHA {
		return []source.DirtyFile{}, "", nil
	}
	out, err := gitOutput(ctx, repo, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return nil, "", err
	}
	files, err := parseStatus(repo, out)
	if err != nil {
		return nil, "", err
	}
	if len(files) == 0 {
		return []source.DirtyFile{}, "", nil
	}
	slices.SortFunc(files, func(a, b source.DirtyFile) int {
		return strings.Compare(a.Path, b.Path)
	})
	return files, manifestHash(files), nil
}

func parseStatus(repo string, out []byte) ([]source.DirtyFile, error) {
	var files []source.DirtyFile
	rest := out
	for len(rest) > 0 {
		i := bytes.IndexByte(rest, 0)
		if i < 0 {
			return nil, fmt.Errorf("git status: truncated record")
		}
		rec := string(rest[:i])
		rest = rest[i+1:]
		if rec == "" {
			continue
		}
		if len(rec) < 4 {
			return nil, fmt.Errorf("git status: short record %q", rec)
		}
		xy := rec[:2]
		path := rec[3:]
		if strings.ContainsAny(xy, "RC") {
			j := bytes.IndexByte(rest, 0)
			if j < 0 {
				return nil, fmt.Errorf("git status: truncated rename")
			}
			newPath := string(rest[:j])
			rest = rest[j+1:]
			files = append(files, source.DirtyFile{Path: path, Deleted: true})
			hashed, err := hashWorktree(repo, newPath)
			if err != nil {
				return nil, err
			}
			files = append(files, hashed)
			continue
		}
		if xy[1] == 'D' || (xy[0] == 'D' && xy[1] == ' ') {
			files = append(files, source.DirtyFile{Path: path, Deleted: true})
			continue
		}
		hashed, err := hashWorktree(repo, path)
		if err != nil {
			return nil, err
		}
		files = append(files, hashed)
	}
	return files, nil
}

func hashWorktree(repo, path string) (source.DirtyFile, error) {
	full, err := worktreeFile(repo, path)
	if err != nil {
		return source.DirtyFile{}, err
	}
	body, err := os.ReadFile(full)
	if err != nil {
		return source.DirtyFile{}, fmt.Errorf("read %s: %w", path, err)
	}
	return source.DirtyFile{Path: path, ContentHash: hashBytes(body)}, nil
}

func manifestHash(files []source.DirtyFile) string {
	sorted := append([]source.DirtyFile(nil), files...)
	slices.SortFunc(sorted, func(a, b source.DirtyFile) int {
		return strings.Compare(a.Path, b.Path)
	})
	var buf bytes.Buffer
	for _, f := range sorted {
		del := "0"
		if f.Deleted {
			del = "1"
		}
		buf.WriteString(f.Path)
		buf.WriteByte(0)
		buf.WriteString(f.ContentHash)
		buf.WriteByte(0)
		buf.WriteString(del)
		buf.WriteByte('\n')
	}
	return hashBytes(buf.Bytes())
}

func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func gitOutput(ctx context.Context, repo string, args ...string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repo}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), classifyGit(err, stderr.String()))
	}
	return out, nil
}

func classifyGit(err error, stderr string) error {
	msg := strings.TrimSpace(stderr)
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "not a git repository"), strings.Contains(low, "cannot change to"):
		return fmt.Errorf("%w: %s", ErrNotRepository, msg)
	case strings.Contains(low, "unknown revision"),
		strings.Contains(low, "bad revision"),
		strings.Contains(low, "ambiguous argument"),
		strings.Contains(low, "needed a single revision"):
		return fmt.Errorf("%w: %s", ErrUnknownRef, msg)
	default:
		if msg == "" {
			return fmt.Errorf("git: %w", err)
		}
		return fmt.Errorf("git: %w: %s", err, msg)
	}
}

func splitNUL(out []byte) []string {
	if len(out) == 0 {
		return nil
	}
	parts := bytes.Split(out, []byte{0})
	paths := make([]string, 0, len(parts))
	for _, p := range parts {
		if len(p) == 0 {
			continue
		}
		paths = append(paths, string(p))
	}
	return paths
}

func validGitPath(path string) error {
	if path == "" || strings.Contains(path, `\`) || strings.ContainsAny(path, "\x00\n") || filepath.IsAbs(path) {
		return fmt.Errorf("invalid path %q", path)
	}
	slash := filepath.ToSlash(filepath.Clean(path))
	if slash != path || slash == ".." || strings.HasPrefix(slash, "../") {
		return fmt.Errorf("invalid path %q", path)
	}
	return nil
}

func worktreeFile(repo, path string) (string, error) {
	if err := validGitPath(path); err != nil {
		return "", err
	}
	absRepo, err := filepath.Abs(repo)
	if err != nil {
		return "", err
	}
	full := filepath.Join(absRepo, filepath.FromSlash(path))
	rel, err := filepath.Rel(absRepo, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid path %q", path)
	}
	return full, nil
}
