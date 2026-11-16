package walk

import (
	"context"
	"testing"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

func TestLoadBlobs(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	before := "class A {}"
	after := "class A { int x; }"
	g := BaseGraph(snap, []Indexed{{Path: "A.java", Before: &SideText{Hash: sha(before), Text: before}, After: &SideText{Hash: sha(after), Text: after}}})
	blobs, err := LoadBlobs(context.Background(), g, func(ctx context.Context, side review.Side, path string) ([]byte, error) {
		if side == review.SideBase {
			return []byte(before), nil
		}
		return []byte(after), nil
	})
	if err != nil || blobs["f1"].Before != before || blobs["f1"].After != after || blobs["f1"].Err != "" {
		t.Fatalf("blobs %+v err %v", blobs["f1"], err)
	}
	bad, err := LoadBlobs(context.Background(), g, func(ctx context.Context, side review.Side, path string) ([]byte, error) {
		return []byte("other"), nil
	})
	if err != nil || bad["f1"].Err == "" || bad["f1"].Before != "" {
		t.Fatalf("bad %+v", bad["f1"])
	}
	missing, err := LoadBlobs(context.Background(), g, func(ctx context.Context, side review.Side, path string) ([]byte, error) {
		if side == review.SideBase {
			return nil, source.ErrNotFound
		}
		return []byte(after), nil
	})
	if err != nil || missing["f1"].Err != "" || missing["f1"].Before != "" || missing["f1"].After != after {
		t.Fatalf("missing %+v err %v", missing["f1"], err)
	}
}

func sha(s string) string {
	sum := sha256Sum([]byte(s))
	return sum
}