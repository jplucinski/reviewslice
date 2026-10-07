package review_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/review"
)

func TestJSONContract(t *testing.T) {
	snap := review.SnapshotRef{
		RepoID:           "repo-1",
		BaseSHA:          "base-sha",
		HeadSHA:          "head-sha",
		DirtyContentHash: "dirty-hash",
	}

	t.Run("BASE", func(t *testing.T) {
		in := sourceRef(snap, review.SideBase)
		got := roundTrip(t, in)
		if got.Side != review.SideBase {
			t.Fatalf("side = %q", got.Side)
		}
		raw := mustJSON(t, in)
		if !strings.Contains(raw, `"side":"BASE"`) {
			t.Fatalf("JSON side = %s", raw)
		}
	})

	t.Run("HEAD", func(t *testing.T) {
		in := sourceRef(snap, review.SideHead)
		got := roundTrip(t, in)
		if got.Side != review.SideHead {
			t.Fatalf("side = %q", got.Side)
		}
		raw := mustJSON(t, in)
		if !strings.Contains(raw, `"side":"HEAD"`) {
			t.Fatalf("JSON side = %s", raw)
		}
	})

	t.Run("optional symbol absent", func(t *testing.T) {
		const raw = `{
			"snapshot":{"repoId":"repo-1","baseSha":"base-sha","headSha":"head-sha"},
			"side":"HEAD",
			"path":"src/App.java",
			"contentHash":"content-hash"
		}`
		var got review.SourceRef
		if err := json.Unmarshal([]byte(raw), &got); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if got.SymbolID != "" || got.StartLine != 0 || got.EndLine != 0 {
			t.Fatalf("optional fields = symbol %q lines %d-%d", got.SymbolID, got.StartLine, got.EndLine)
		}
		if got.Snapshot.RepoID != "repo-1" || got.Snapshot.BaseSHA != "base-sha" || got.Snapshot.HeadSHA != "head-sha" {
			t.Fatalf("snapshot = %+v", got.Snapshot)
		}
		if got.ContentHash != "content-hash" || got.Side != review.SideHead || got.Path != "src/App.java" {
			t.Fatalf("kept fields = side %q path %q hash %q", got.Side, got.Path, got.ContentHash)
		}
		out := mustJSON(t, got)
		if strings.Contains(out, "symbolId") || strings.Contains(out, "startLine") || strings.Contains(out, "endLine") {
			t.Fatalf("omitted optionals present in %s", out)
		}
	})

	t.Run("unsupported schema major", func(t *testing.T) {
		raw := strings.Replace(provenanceJSON("1.0", "FACT"), `"schemaVersion":"1.0"`, `"schemaVersion":"2.0"`, 1)
		var got review.Provenance
		err := json.Unmarshal([]byte(raw), &got)
		var api *review.Error
		if !errors.As(err, &api) {
			t.Fatalf("err = %v", err)
		}
		if api.Code != review.CodeUnsupportedSchema {
			t.Fatalf("code = %q", api.Code)
		}
	})

	t.Run("supported schema minor", func(t *testing.T) {
		var got review.Provenance
		if err := json.Unmarshal([]byte(provenanceJSON("1.1", "UNKNOWN")), &got); err != nil {
			t.Fatalf("unmarshal minor: %v", err)
		}
		if got.SchemaVersion != "1.1" || got.Status != review.StatusUnknown || got.AuthorKind != review.AuthorAgent || got.AuthorID != "agent-1" {
			t.Fatalf("preserved = %+v", got)
		}
		if got.Snapshot.RepoID != "repo-1" || got.Snapshot.BaseSHA != "base-sha" || got.Snapshot.HeadSHA != "head-sha" {
			t.Fatalf("snapshot = %+v", got.Snapshot)
		}
	})

	t.Run("provenance and hash", func(t *testing.T) {
		in := review.Provenance{
			AuthorKind:    review.AuthorAgent,
			AuthorID:      "agent-1",
			CreatedAt:     time.Date(2026, 10, 7, 10, 0, 0, 0, time.UTC),
			RunID:         "run-1",
			ModelID:       "model-1",
			PromptVersion: "prompt-1",
			SchemaVersion: "1.0",
			Snapshot:      snap,
			Status:        review.StatusFact,
		}
		got := roundTrip(t, in)
		if got.SchemaVersion != "1.0" || got.AuthorKind != review.AuthorAgent || got.AuthorID != "agent-1" {
			t.Fatalf("provenance = %+v", got)
		}
		if got.RunID != "run-1" || got.ModelID != "model-1" || got.PromptVersion != "prompt-1" {
			t.Fatalf("optional provenance = %+v", got)
		}
		if !got.CreatedAt.Equal(in.CreatedAt) || got.Snapshot.DirtyContentHash != "dirty-hash" {
			t.Fatalf("time/hash = %s %q", got.CreatedAt, got.Snapshot.DirtyContentHash)
		}
		ref := roundTrip(t, sourceRef(snap, review.SideBase))
		if ref.ContentHash != "content-hash" {
			t.Fatalf("contentHash = %q", ref.ContentHash)
		}
	})

	t.Run("UNKNOWN serialized", func(t *testing.T) {
		in := review.Provenance{
			AuthorKind:    review.AuthorTool,
			AuthorID:      "tool-1",
			CreatedAt:     time.Date(2026, 10, 7, 10, 0, 0, 0, time.UTC),
			SchemaVersion: "1.0",
			Snapshot:      snap,
			Status:        review.StatusUnknown,
		}
		raw := mustJSON(t, in)
		if !strings.Contains(raw, `"status":"UNKNOWN"`) {
			t.Fatalf("status JSON = %s", raw)
		}
		got := roundTrip(t, in)
		if got.Status != review.StatusUnknown {
			t.Fatalf("status = %q", got.Status)
		}
	})
}

func sourceRef(snap review.SnapshotRef, side review.Side) review.SourceRef {
	return review.SourceRef{
		Snapshot:    snap,
		Side:        side,
		Path:        "src/App.java",
		SymbolID:    "App.main",
		StartLine:   4,
		EndLine:     9,
		ContentHash: "content-hash",
	}
}

func provenanceJSON(schema, status string) string {
	return `{
		"authorKind":"AGENT",
		"authorId":"agent-1",
		"createdAt":"2026-10-07T10:00:00Z",
		"schemaVersion":"` + schema + `",
		"snapshot":{"repoId":"repo-1","baseSha":"base-sha","headSha":"head-sha"},
		"status":"` + status + `"
	}`
}

func roundTrip[T any](t *testing.T, in T) T {
	t.Helper()
	var got T
	if err := json.Unmarshal([]byte(mustJSON(t, in)), &got); err != nil {
		t.Fatalf("roundtrip: %v", err)
	}
	return got
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}
