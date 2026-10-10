package git

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

// Reader reads blobs by the SHAs stored on a collected snapshot.
// HEAD paths listed in the dirty manifest are read from the worktree
// only while their bytes still match that manifest.
type Reader struct {
	repo  string
	snap  review.SnapshotRef
	dirty map[string]source.DirtyFile
}

// Open binds a reader to a changeset. It does not check out the repository.
func Open(repo string, set source.ChangeSet) (*Reader, error) {
	if set.Snapshot.BaseSHA == "" || set.Snapshot.HeadSHA == "" {
		return nil, fmt.Errorf("snapshot SHAs are required")
	}
	abs, err := filepath.Abs(repo)
	if err != nil {
		return nil, fmt.Errorf("repo path: %w", err)
	}
	if id := string(set.Snapshot.RepoID); id != "" && id != abs {
		return nil, fmt.Errorf("repo %s does not match snapshot repo %s", abs, id)
	}
	dirty := make(map[string]source.DirtyFile, len(set.DirtyManifest))
	for _, f := range set.DirtyManifest {
		dirty[f.Path] = f
	}
	return &Reader{repo: abs, snap: set.Snapshot, dirty: dirty}, nil
}

// Read returns the bytes for path on side. Missing paths return source.ErrNotFound.
// A dirty HEAD path whose worktree bytes no longer match the manifest returns source.ErrHashMismatch.
func (r *Reader) Read(ctx context.Context, side review.Side, path string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validGitPath(path); err != nil {
		return nil, err
	}
	switch side {
	case review.SideBase:
		return r.blob(ctx, r.snap.BaseSHA, path)
	case review.SideHead:
		if f, ok := r.dirty[path]; ok {
			return readDirty(r.repo, f)
		}
		return r.blob(ctx, r.snap.HeadSHA, path)
	default:
		return nil, fmt.Errorf("unknown side %q", side)
	}
}

// Enumerate lists blob paths on side. HEAD applies the dirty manifest on top of the commit tree.
// The result is not the change list.
func (r *Reader) Enumerate(ctx context.Context, side review.Side) ([]string, error) {
	sha, err := r.sideSHA(side)
	if err != nil {
		return nil, err
	}
	out, err := gitOutput(ctx, r.repo, "ls-tree", "-r", "-z", "--name-only", sha)
	if err != nil {
		return nil, err
	}
	names := splitNUL(out)
	if side != review.SideHead || len(r.dirty) == 0 {
		slices.Sort(names)
		return names, nil
	}
	set := make(map[string]struct{}, len(names)+len(r.dirty))
	for _, name := range names {
		set[name] = struct{}{}
	}
	for path, f := range r.dirty {
		if f.Deleted {
			delete(set, path)
			continue
		}
		set[path] = struct{}{}
	}
	names = names[:0]
	for path := range set {
		names = append(names, path)
	}
	slices.Sort(names)
	return names, nil
}

func (r *Reader) sideSHA(side review.Side) (string, error) {
	switch side {
	case review.SideBase:
		return r.snap.BaseSHA, nil
	case review.SideHead:
		return r.snap.HeadSHA, nil
	default:
		return "", fmt.Errorf("unknown side %q", side)
	}
}

func readDirty(repo string, f source.DirtyFile) ([]byte, error) {
	if f.Deleted {
		return nil, fmt.Errorf("%w: %s", source.ErrNotFound, f.Path)
	}
	full, err := worktreeFile(repo, f.Path)
	if err != nil {
		return nil, err
	}
	body, err := os.ReadFile(full)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: %s", source.ErrNotFound, f.Path)
		}
		return nil, fmt.Errorf("read %s: %w", f.Path, err)
	}
	if hashBytes(body) != f.ContentHash {
		return nil, fmt.Errorf("%w: %s", source.ErrHashMismatch, f.Path)
	}
	return body, nil
}

func (r *Reader) blob(ctx context.Context, sha, path string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "git", "-C", r.repo, "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(sha + ":" + path + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, classifyGit(err, stderr.String())
	}
	return parseBatch(out, path)
}

func parseBatch(out []byte, path string) ([]byte, error) {
	line, rest, ok := bytes.Cut(out, []byte{'\n'})
	if !ok {
		return nil, fmt.Errorf("git cat-file: short output")
	}
	if bytes.HasSuffix(line, []byte(" missing")) {
		return nil, fmt.Errorf("%w: %s", source.ErrNotFound, path)
	}
	fields := bytes.Fields(line)
	if len(fields) != 3 {
		return nil, fmt.Errorf("git cat-file: %s", line)
	}
	size, err := strconv.Atoi(string(fields[2]))
	if err != nil {
		return nil, fmt.Errorf("git cat-file size: %w", err)
	}
	if size < 0 || len(rest) < size {
		return nil, fmt.Errorf("git cat-file: short blob")
	}
	return append([]byte(nil), rest[:size]...), nil
}
