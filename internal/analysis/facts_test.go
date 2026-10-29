package analysis

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/jedrz/changegraph/internal/definition"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

func TestExtractFacts(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head"}
	baseRef := review.SourceRef{
		Snapshot: snap, Side: review.SideBase, Path: "src/Service.java", ContentHash: "hash-base",
	}
	headRef := review.SourceRef{
		Snapshot: snap, Side: review.SideHead, Path: "src/Service.java", ContentHash: "hash-head",
	}
	pkg := ContextPackage{
		Snapshot: snap,
		Facts: source.FactBatch{
			SchemaVersion: source.SchemaVersion,
			Snapshot:      snap,
			Facts: []source.Fact{
				fact("java.spring", "transaction", "Service.capture", "annotation", "@Transactional", source.CertaintyFact, baseRef),
				fact("java.contract", "route", "Api.get", "http", "GET /orders/{id}", source.CertaintyFact, headRef),
				fact("java.data", "constraint", "Order", "unique", "tenant_id", source.CertaintyFact, headRef),
				fact("java.spring", "transaction", "Service.capture", "evidence", "proxy_call", source.CertaintyFact, headRef),
				{
					Type: "java.spring", Kind: "bean", Subject: "Service.missing",
					Value: source.FactValue{Type: "injection", Text: "unknown"}, Certainty: source.CertaintyUnknown,
				},
			},
		},
		Sources: []SourceSlice{
			{Ref: baseRef, Coverage: CoverageFull, Text: "class Service { void capture() { Dep.label(); } }"},
			{Ref: headRef, Coverage: CoverageFull, Text: "class Service { void capture() {} }"},
		},
	}

	t.Run("three_detectors_and_unknown", func(t *testing.T) {
		client := &scriptedClient{content: mustFactJSON(t, nil), finish: "stop"}
		got, err := NewService(client).ExtractFacts(context.Background(), pkg)
		if err != nil {
			t.Fatal(err)
		}
		if client.called != 1 {
			t.Fatalf("Analyze calls = %d", client.called)
		}
		for _, want := range []struct{ kind, valueType string }{
			{"transaction", "annotation"},
			{"route", "http"},
			{"constraint", "unique"},
			{"transaction", "evidence"},
		} {
			f := findFact(got, want.kind, want.valueType)
			if f == nil || f.Certainty != source.CertaintyFact || len(f.SourceRefs) == 0 {
				t.Fatalf("detector fact %s/%s missing: %#v", want.kind, want.valueType, got.Facts)
			}
		}
		unknown := findFact(got, "bean", "injection")
		if unknown == nil || unknown.Certainty != source.CertaintyUnknown {
			t.Fatalf("unknown fact = %#v", unknown)
		}
		if countValue(got, "evidence") != 1 || evidenceText(got) != "proxy_call" {
			t.Fatalf("evidence changed: %#v", got.Facts)
		}
	})

	t.Run("model_does_not_overwrite", func(t *testing.T) {
		conflict := fact("java.spring", "transaction", "Service.capture", "annotation", "none", source.CertaintyFact, baseRef)
		client := &scriptedClient{content: mustFactJSON(t, []source.Fact{conflict}), finish: "stop"}
		got, err := NewService(client).ExtractFacts(context.Background(), pkg)
		if err != nil {
			t.Fatal(err)
		}
		f := findFact(got, "transaction", "annotation")
		if f == nil || f.Value.Text != "@Transactional" {
			t.Fatalf("source fact overwritten: %#v", f)
		}
		if !hasDiag(got, "fact_conflict") {
			t.Fatalf("diagnostics = %#v", got.Diagnostics)
		}
	})

	t.Run("changed_method_head_removed_call_base", func(t *testing.T) {
		changed := fact("diff", "method", "Service.capture", "changed", "capture", source.CertaintyFact, baseRef)
		removed := fact("diff", "call", "Service.capture->Dep.label", "removed", "Dep.label", source.CertaintyFact, headRef)
		client := &scriptedClient{content: mustFactJSON(t, []source.Fact{changed, removed}), finish: "stop"}
		got, err := NewService(client).ExtractFacts(context.Background(), pkg)
		if err != nil {
			t.Fatal(err)
		}
		method := findFact(got, "method", "changed")
		if method == nil || len(method.SourceRefs) != 1 || method.SourceRefs[0].Side != review.SideHead || method.SourceRefs[0].ContentHash != "hash-head" {
			t.Fatalf("changed method = %#v", method)
		}
		call := findFact(got, "call", "removed")
		if call == nil || len(call.SourceRefs) != 1 || call.SourceRefs[0].Side != review.SideBase || call.SourceRefs[0].ContentHash != "hash-base" {
			t.Fatalf("removed call = %#v", call)
		}
		if !hasDiag(got, review.DiagAfterNotHead) || !hasDiag(got, review.DiagBeforeNotBase) {
			t.Fatalf("diagnostics = %#v", got.Diagnostics)
		}
	})

	t.Run("wrong_ref", func(t *testing.T) {
		bad := headRef
		bad.ContentHash = "not-the-source"
		invented := fact("diff", "method", "Service.other", "note", "other", source.CertaintyFact, bad)
		client := &scriptedClient{content: mustFactJSON(t, []source.Fact{invented}), finish: "stop"}
		got, err := NewService(client).ExtractFacts(context.Background(), pkg)
		if err != nil {
			t.Fatal(err)
		}
		if !hasDiag(got, definition.DiagSourceHashMismatch) {
			t.Fatalf("diagnostics = %#v", got.Diagnostics)
		}
		for _, f := range got.Facts {
			for _, ref := range f.SourceRefs {
				if ref.ContentHash == "not-the-source" {
					t.Fatalf("wrong ref kept: %#v", f)
				}
			}
			if f.Subject == "Service.other" && f.Certainty != source.CertaintyUnknown {
				t.Fatalf("wrong ref stayed a fact: %#v", f)
			}
		}
	})

	t.Run("invented_evidence_omitted", func(t *testing.T) {
		invented := fact("java.spring", "transaction", "Service.capture", "evidence", "model_guess", source.CertaintyFact, headRef)
		client := &scriptedClient{content: mustFactJSON(t, []source.Fact{invented}), finish: "stop"}
		got, err := NewService(client).ExtractFacts(context.Background(), pkg)
		if err != nil {
			t.Fatal(err)
		}
		if evidenceText(got) != "proxy_call" || countValue(got, "evidence") != 1 {
			t.Fatalf("invented evidence admitted: %#v", got.Facts)
		}
		if !hasDiag(got, "fact_conflict") {
			t.Fatalf("diagnostics = %#v", got.Diagnostics)
		}
	})

	t.Run("incomplete", func(t *testing.T) {
		client := &scriptedClient{content: "", finish: "length"}
		_, err := NewService(client).ExtractFacts(context.Background(), pkg)
		if !errors.Is(err, ErrIncomplete) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		client := &scriptedClient{content: mustFactJSON(t, nil), finish: "stop"}
		_, err := NewService(client).ExtractFacts(ctx, pkg)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
		if client.called != 0 {
			t.Fatalf("Analyze calls = %d", client.called)
		}
	})
}

type scriptedClient struct {
	content string
	finish  string
	called  int
}

func (c *scriptedClient) Analyze(ctx context.Context, req Request) (Response, error) {
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	c.called++
	return Response{FinishReason: c.finish, Content: c.content, RequestedModel: req.Model}, nil
}

func fact(typ, kind, subject, valueType, text string, certainty source.Certainty, ref review.SourceRef) source.Fact {
	return source.Fact{
		Type: typ, Kind: kind, Subject: subject,
		Value:      source.FactValue{Type: valueType, Text: text},
		SourceRefs: []review.SourceRef{ref},
		Certainty:  certainty,
	}
}

func mustFactJSON(t *testing.T, facts []source.Fact) string {
	t.Helper()
	raw, err := json.Marshal(source.FactBatch{SchemaVersion: source.SchemaVersion, Facts: facts})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func findFact(batch source.FactBatch, kind, valueType string) *source.Fact {
	for i := range batch.Facts {
		f := &batch.Facts[i]
		if f.Kind == kind && f.Value.Type == valueType {
			return f
		}
	}
	return nil
}

func countValue(batch source.FactBatch, valueType string) int {
	n := 0
	for _, f := range batch.Facts {
		if f.Value.Type == valueType {
			n++
		}
	}
	return n
}

func evidenceText(batch source.FactBatch) string {
	f := findFact(batch, "transaction", "evidence")
	if f == nil {
		return ""
	}
	return f.Value.Text
}

func hasDiag(batch source.FactBatch, code string) bool {
	for _, d := range batch.Diagnostics {
		if d.Code == code {
			return true
		}
	}
	return false
}
