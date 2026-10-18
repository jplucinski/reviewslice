//go:build cgo

package java

import (
	"slices"
	"testing"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

func TestSpring(t *testing.T) {
	t.Run("transactional_annotation_signal", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{
			"src/Pay.java": []byte(`package com.example;

import org.springframework.transaction.annotation.Transactional;

public class Pay {
    @Transactional
    public void capture() {}
}
`),
		})
		batch := DetectSpring(cat, source.DependencyIndex{Snapshot: cat.Snapshot})
		f := findFact(batch, "transaction", "annotation", "com.example.Pay.capture()")
		if f == nil {
			t.Fatalf("facts = %#v", batch.Facts)
		}
		if f.Certainty != source.CertaintyFact {
			t.Fatalf("certainty = %q", f.Certainty)
		}
	})

	t.Run("transactional_self_invocation_no_evidence", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{
			"src/Service.java": []byte(`package com.example;

import org.springframework.transaction.annotation.Transactional;

public class Service {
    public void entry() { run(); }

    @Transactional
    public void run() {}
}
`),
		})
		idx, err := Resolve(t.Context(), cat)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		batch := DetectSpring(cat, idx)
		if !hasFactKind(batch, "transaction", "annotation") {
			t.Fatalf("missing annotation fact: %#v", batch.Facts)
		}
		if hasFactKind(batch, "transaction", "evidence") {
			t.Fatalf("self-invocation must not produce transaction evidence: %#v", batch.Facts)
		}
	})

	t.Run("transactional_external_call_evidence", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{
			"src/Service.java": []byte(`package com.example;

import org.springframework.transaction.annotation.Transactional;

public class Service {
    @Transactional
    public void run() {}
}
`),
			"src/Caller.java": []byte(`package com.example;

public class Caller {
    public void go() { Service.run(new Service()); }
    static void run(Service target) { target.run(); }
}
`),
		})
		var callerSym, calleeSym Symbol
		for _, s := range cat.Symbols() {
			if s.ID == review.SymbolID("com.example.Caller.run(Service)") {
				callerSym = s
			}
			if s.ID == review.SymbolID("com.example.Service.run()") {
				calleeSym = s
			}
		}
		if callerSym.ID == "" || calleeSym.ID == "" {
			t.Fatalf("symbols missing: caller=%q callee=%q", callerSym.ID, calleeSym.ID)
		}
		idx := source.DependencyIndex{
			Snapshot: cat.Snapshot,
			Edges: []source.Dependency{{
				Kind: "call",
				From: review.SourceRef{
					Snapshot:  cat.Snapshot,
					Side:      callerSym.Side,
					Path:      callerSym.Path,
					SymbolID:  callerSym.ID,
					StartLine: callerSym.StartLine,
					EndLine:   callerSym.EndLine,
				},
				To: review.SourceRef{
					Snapshot:  cat.Snapshot,
					Side:      calleeSym.Side,
					Path:      calleeSym.Path,
					SymbolID:  calleeSym.ID,
					StartLine: calleeSym.StartLine,
					EndLine:   calleeSym.EndLine,
				},
			}},
		}
		batch := DetectSpring(cat, idx)
		if !hasFactKind(batch, "transaction", "evidence") {
			t.Fatalf("expected transaction evidence: %#v", batch.Facts)
		}
	})

	t.Run("async_retry_timeout_refs", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{
			"src/Jobs.java": []byte(`package com.example;

import org.springframework.scheduling.annotation.Async;
import org.springframework.retry.annotation.Retryable;
import io.github.resilience4j.timelimiter.annotation.TimeLimiter;

public class Jobs {
    @Async
    @Retryable
    @TimeLimiter(name = "jobs")
    public void work() {}
}
`),
		})
		batch := DetectSpring(cat, source.DependencyIndex{Snapshot: cat.Snapshot})
		for _, kind := range []string{"async", "retry", "timeout"} {
			if !hasFactKind(batch, kind, "annotation") {
				t.Fatalf("missing %s annotation fact: %#v", kind, batch.Facts)
			}
		}
	})

	t.Run("autowired_unresolved_unknown", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{
			"src/App.java": []byte(`package com.example;

import org.springframework.beans.factory.annotation.Autowired;

public class App {
    @Autowired
    private OrderRepository orders;
}
`),
		})
		idx := source.DependencyIndex{
			Snapshot: cat.Snapshot,
			Unresolved: []source.Candidate{{
				Name:      "OrderRepository",
				Certainty: source.CertaintyUnknown,
			}},
		}
		batch := DetectSpring(cat, idx)
		f := findFact(batch, "bean", "injection", "com.example.App#orders")
		if f == nil {
			t.Fatalf("facts = %#v", batch.Facts)
		}
		if f.Certainty != source.CertaintyUnknown {
			t.Fatalf("certainty = %q", f.Certainty)
		}
	})

	t.Run("autowired_local_type_fact", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{
			"src/Dep.java": []byte(`package com.example;

public class Dep {}
`),
			"src/App.java": []byte(`package com.example;

import org.springframework.beans.factory.annotation.Autowired;

public class App {
    @Autowired
    private Dep dep;
}
`),
		})
		batch := DetectSpring(cat, source.DependencyIndex{Snapshot: cat.Snapshot})
		f := findFact(batch, "bean", "injection", "com.example.App#dep")
		if f == nil {
			t.Fatalf("facts = %#v", batch.Facts)
		}
		if f.Certainty != source.CertaintyFact {
			t.Fatalf("certainty = %q", f.Certainty)
		}
	})
}

func findFact(batch source.FactBatch, kind, valueType, subject string) *source.Fact {
	for i := range batch.Facts {
		f := &batch.Facts[i]
		if f.Kind == kind && f.Value.Type == valueType && f.Subject == subject {
			return f
		}
	}
	return nil
}

func hasFactKind(batch source.FactBatch, kind, valueType string) bool {
	return slices.ContainsFunc(batch.Facts, func(f source.Fact) bool {
		return f.Kind == kind && f.Value.Type == valueType
	})
}
