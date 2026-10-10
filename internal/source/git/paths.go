package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jedrz/changegraph/internal/source"
)

// ErrInvalidPath means the path is not a safe repository-relative git path.
var ErrInvalidPath = errors.New("invalid path")

// ErrPathOutsideRoot means the path resolves outside the repository root.
var ErrPathOutsideRoot = errors.New("path outside repository root")

// ErrSubmoduleUnsupported means git submodule paths are not collected.
var ErrSubmoduleUnsupported = errors.New("unsupported: submodule")

// ValidatePath checks that path is a safe git-style relative path under root.
// An empty root skips the on-disk containment check.
func ValidatePath(root, path string) error {
	if err := validateGitPathSyntax(path); err != nil {
		return err
	}
	if strings.TrimSpace(root) == "" {
		return nil
	}
	_, err := resolveWorktreePath(root, path, true)
	return err
}

func validGitPath(path string) error {
	return validateGitPathSyntax(path)
}

func worktreeFile(repo, path string) (string, error) {
	return resolveWorktreePath(repo, path, true)
}

func validateGitPathSyntax(path string) error {
	if path == "" || strings.Contains(path, `\`) || strings.ContainsAny(path, "\x00\n") || filepath.IsAbs(path) {
		return fmt.Errorf("%w: %q", ErrInvalidPath, path)
	}
	slash := normalizeGitPath(path)
	if slash == ".." || strings.HasPrefix(slash, "../") {
		return fmt.Errorf("%w: %q", ErrInvalidPath, path)
	}
	return nil
}

func normalizeGitPath(path string) string {
	slash := filepath.ToSlash(filepath.Clean(path))
	for len(slash) > 1 && strings.HasSuffix(slash, "/") {
		slash = strings.TrimSuffix(slash, "/")
	}
	return slash
}

// ReadWorktree reads a repository-relative file without invoking a shell.
// Symlinks that escape the repository root are rejected.
func ReadWorktree(root, path string) ([]byte, error) {
	full, err := resolveWorktreePath(root, path, true)
	if err != nil {
		return nil, err
	}
	body, err := os.ReadFile(full)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: %s", source.ErrNotFound, path)
		}
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return body, nil
}

// SubmoduleOmission reports whether path is a gitlink at head that must be skipped.
func SubmoduleOmission(ctx context.Context, repo, headSHA, path string) (source.Omission, bool, error) {
	if err := ctx.Err(); err != nil {
		return source.Omission{}, false, err
	}
	if err := validateGitPathSyntax(path); err != nil {
		return source.Omission{}, false, err
	}
	path = normalizeGitPath(path)
	mode, err := treeEntryMode(ctx, repo, headSHA, path)
	if err != nil {
		return source.Omission{}, false, err
	}
	if mode == "" || mode != "160000" {
		return source.Omission{}, false, nil
	}
	return source.Omission{Path: path, Reason: ErrSubmoduleUnsupported.Error()}, true, nil
}

func resolveWorktreePath(root, path string, mustExist bool) (string, error) {
	if err := validateGitPathSyntax(path); err != nil {
		return "", err
	}
	path = normalizeGitPath(path)
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("repo path: %w", err)
	}
	full := filepath.Join(absRoot, filepath.FromSlash(path))
	if err := assertUnderRoot(absRoot, full); err != nil {
		return "", err
	}
	if !mustExist {
		return full, nil
	}
	resolved, err := resolveExistingUnderRoot(absRoot, full)
	if err != nil {
		return "", err
	}
	return resolved, nil
}

func assertUnderRoot(absRoot, candidate string) error {
	rel, err := filepath.Rel(absRoot, candidate)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%w: %q", ErrPathOutsideRoot, filepath.ToSlash(rel))
	}
	return nil
}

func resolveExistingUnderRoot(absRoot, full string) (string, error) {
	info, err := os.Lstat(full)
	if err != nil {
		if os.IsNotExist(err) {
			return full, nil
		}
		return "", err
	}
	check := full
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := filepath.EvalSymlinks(full)
		if err != nil {
			return "", fmt.Errorf("%w: %q", ErrPathOutsideRoot, filepath.ToSlash(full))
		}
		check = target
	}
	absCheck, err := filepath.Abs(check)
	if err != nil {
		return "", err
	}
	if err := assertUnderRoot(absRoot, absCheck); err != nil {
		return "", err
	}
	return full, nil
}

func treeEntryMode(ctx context.Context, repo, sha, path string) (string, error) {
	out, err := gitOutput(ctx, repo, "ls-tree", sha, "--", path)
	if err != nil {
		return "", err
	}
	line := strings.TrimSpace(string(out))
	if line == "" {
		return "", nil
	}
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return "", fmt.Errorf("git ls-tree: %q", line)
	}
	return fields[0], nil
}
