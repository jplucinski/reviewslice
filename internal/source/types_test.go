package source_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

func TestSourceContract(t *testing.T) {
	t.Run("BASE≠HEAD", func(t *testing.T) {
		baseBody := []byte("base-body")
		headBody := []byte("head-body")
		baseHash := hash(baseBody)
		headHash := hash(headBody)
		snap := snapshot()
		if snap.BaseSHA == snap.HeadSHA {
			t.Fatal("fixture BASE sha equals HEAD sha")
		}
		cat, err := source.NewCatalog(snap, []source.File{
			file(review.SideBase, "Pay.java", baseBody),
			file(review.SideHead, "Pay.java", headBody),
		})
		if err != nil {
			t.Fatalf("NewCatalog: %v", err)
		}
		baseBody[0] = 'X'
		headBody[0] = 'Y'

		base, err := cat.Lookup(ref(snap, review.SideBase, "Pay.java", baseHash))
		if err != nil {
			t.Fatalf("lookup BASE: %v", err)
		}
		head, err := cat.Lookup(ref(snap, review.SideHead, "Pay.java", headHash))
		if err != nil {
			t.Fatalf("lookup HEAD: %v", err)
		}
		if bytes.Equal(base.Bytes, head.Bytes) || base.ContentHash == head.ContentHash {
			t.Fatalf("BASE and HEAD collapsed: %s %s", base.ContentHash, head.ContentHash)
		}
		if !bytes.Equal(base.Bytes, []byte("base-body")) || !bytes.Equal(head.Bytes, []byte("head-body")) {
			t.Fatalf("stored bytes changed with caller buffer: %q %q", base.Bytes, head.Bytes)
		}
		base.Bytes[0] = 'Z'
		again, err := cat.Lookup(ref(snap, review.SideBase, "Pay.java", baseHash))
		if err != nil {
			t.Fatalf("lookup again: %v", err)
		}
		if !bytes.Equal(again.Bytes, []byte("base-body")) {
			t.Fatalf("catalog bytes mutated via lookup result: %q", again.Bytes)
		}
	})

	t.Run("wrong_hash", func(t *testing.T) {
		body := []byte("class Pay {}")
		snap := snapshot()
		bad := file(review.SideHead, "Pay.java", body)
		bad.ContentHash = hash([]byte("other"))
		_, err := source.NewCatalog(snap, []source.File{bad})
		if !errors.Is(err, source.ErrHashMismatch) {
			t.Fatalf("NewCatalog err = %v, want hash mismatch", err)
		}
		cat, err := source.NewCatalog(snap, []source.File{file(review.SideHead, "Pay.java", body)})
		if err != nil {
			t.Fatalf("NewCatalog: %v", err)
		}
		_, err = cat.Lookup(ref(snap, review.SideHead, "Pay.java", hash([]byte("other"))))
		if !errors.Is(err, source.ErrHashMismatch) {
			t.Fatalf("Lookup err = %v, want hash mismatch", err)
		}
		_, err = cat.Lookup(ref(snap, review.SideBase, "Pay.java", hash(body)))
		if !errors.Is(err, source.ErrNotFound) {
			t.Fatalf("Lookup err = %v, want not found", err)
		}
	})

	t.Run("unknown_candidates", func(t *testing.T) {
		snap := snapshot()
		idx := source.DependencyIndex{
			Snapshot: snap,
			Unresolved: []source.Candidate{{
				Name:      "Pay.capture",
				Certainty: source.CertaintyUnknown,
				SourceRefs: []review.SourceRef{
					ref(snap, review.SideHead, "Pay.java", hash([]byte("head"))),
				},
			}},
		}
		raw, err := json.Marshal(idx)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		var back source.DependencyIndex
		if err := json.Unmarshal(raw, &back); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if len(back.Edges) != 0 {
			t.Fatalf("unknown candidate became %d edges", len(back.Edges))
		}
		if len(back.Unresolved) != 1 || back.Unresolved[0].Certainty != source.CertaintyUnknown {
			t.Fatalf("unresolved = %#v", back.Unresolved)
		}
		if back.Unresolved[0].Name != "Pay.capture" {
			t.Fatalf("name = %q", back.Unresolved[0].Name)
		}
	})

	t.Run("json_roundtrip", func(t *testing.T) {
		snap := snapshot()
		baseBody := []byte("base-bytes")
		headBody := []byte("head-bytes")
		doc := contractDoc{
			ChangeSet: source.ChangeSet{
				Snapshot: snap,
				Changes: []source.Change{{
					Path:     "Pay.java",
					BaseHash: hash(baseBody),
					HeadHash: hash(headBody),
				}},
				Omissions:    []source.Omission{{Path: "Gen.java", Reason: "limit"}},
				Completeness: source.CompletenessPartial,
			},
			Base: file(review.SideBase, "Pay.java", baseBody),
			Head: file(review.SideHead, "Pay.java", headBody),
			Dependencies: source.DependencyIndex{
				Snapshot: snap,
				Unresolved: []source.Candidate{{
					Name:       "OrderRepository",
					Certainty:  source.CertaintyUnknown,
					SourceRefs: []review.SourceRef{ref(snap, review.SideHead, "Pay.java", hash(headBody))},
				}},
			},
			Facts: source.FactBatch{
				Snapshot: snap,
				Facts: []source.Fact{{
					Type:    "java.method",
					Kind:    "transaction",
					Subject: "Pay.capture",
					Value:   source.FactValue{Type: "annotation", Text: "@Transactional"},
					SourceRefs: []review.SourceRef{
						ref(snap, review.SideBase, "Pay.java", hash(baseBody)),
						ref(snap, review.SideHead, "Pay.java", hash(headBody)),
					},
					Certainty: source.CertaintyFact,
				}},
				Diagnostics: []source.Diagnostic{{
					Code:    "truncated",
					Path:    "Gen.java",
					Message: "limit",
				}},
			},
			Migration: source.MigrationSource{
				Path:        "V1__pay.sql",
				Side:        review.SideHead,
				ContentHash: hash([]byte("alter")),
				Bytes:       []byte("alter"),
			},
		}
		first, err := json.Marshal(doc)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		second, err := json.Marshal(doc)
		if err != nil {
			t.Fatalf("marshal again: %v", err)
		}
		if !bytes.Equal(first, second) {
			t.Fatalf("marshal is not deterministic")
		}
		var back contractDoc
		if err := json.Unmarshal(first, &back); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		third, err := json.Marshal(back)
		if err != nil {
			t.Fatalf("remarshal: %v", err)
		}
		if !bytes.Equal(first, third) {
			t.Fatalf("roundtrip JSON changed\n got %s\nwant %s", third, first)
		}
		if back.ChangeSet.Completeness != source.CompletenessPartial {
			t.Fatalf("completeness = %q", back.ChangeSet.Completeness)
		}
		if back.Base.Side != review.SideBase || back.Head.Side != review.SideHead {
			t.Fatalf("sides = %s %s", back.Base.Side, back.Head.Side)
		}
		if !bytes.Equal(back.Base.Bytes, baseBody) || !bytes.Equal(back.Head.Bytes, headBody) {
			t.Fatalf("bytes = %q %q", back.Base.Bytes, back.Head.Bytes)
		}
		if back.Dependencies.Unresolved[0].Certainty != source.CertaintyUnknown {
			t.Fatalf("certainty = %q", back.Dependencies.Unresolved[0].Certainty)
		}
		if back.Migration.ContentHash != hash([]byte("alter")) {
			t.Fatalf("migration hash = %q", back.Migration.ContentHash)
		}
	})

	t.Run("no_adapter_imports", func(t *testing.T) {
		_, fileName, _, ok := runtime.Caller(0)
		if !ok {
			t.Fatal("caller")
		}
		dir := filepath.Dir(fileName)
		banned := map[string]bool{
			"github.com/jedrz/changegraph/internal/source/git":      true,
			"github.com/jedrz/changegraph/internal/source/java":     true,
			"github.com/jedrz/changegraph/internal/source/pipeline": true,
			"github.com/jedrz/changegraph/internal/analysis":        true,
		}
		fset := token.NewFileSet()
		for _, name := range []string{"types.go", "facts.go"} {
			f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("parse %s: %v", name, err)
			}
			for _, imp := range f.Imports {
				path, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					t.Fatalf("import: %v", err)
				}
				if banned[path] {
					t.Fatalf("%s imports %s", name, path)
				}
			}
		}
	})
}

type contractDoc struct {
	ChangeSet    source.ChangeSet       `json:"changeSet"`
	Base         source.Source          `json:"base"`
	Head         source.Source          `json:"head"`
	Dependencies source.DependencyIndex `json:"dependencies"`
	Facts        source.FactBatch       `json:"facts"`
	Migration    source.MigrationSource `json:"migration"`
}

func snapshot() review.SnapshotRef {
	return review.SnapshotRef{
		RepoID:  "repo",
		BaseSHA: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		HeadSHA: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
	}
}

func file(side review.Side, path string, body []byte) source.File {
	return source.File{
		Path:        path,
		Side:        side,
		ContentHash: hash(body),
		Bytes:       body,
	}
}

func ref(snap review.SnapshotRef, side review.Side, path, sum string) review.SourceRef {
	return review.SourceRef{
		Snapshot:    snap,
		Side:        side,
		Path:        path,
		ContentHash: sum,
	}
}

func hash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
