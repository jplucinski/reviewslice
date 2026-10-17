//go:build cgo

package java

import (
	"context"
	"slices"
	"testing"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

func TestResolveLocalReferences(t *testing.T) {
	t.Run("explicit_import_static_call", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{
			"src/Caller.java": []byte(`package com.example;

import com.example.Dep;

public class Caller {
    public void go() {
        Dep.label();
    }
}
`),
			"src/Dep.java": []byte(`package com.example;

public class Dep {
    public static String label() { return "x"; }
}
`),
		})
		idx, err := Resolve(t.Context(), cat)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if len(idx.Edges) != 1 {
			t.Fatalf("edges = %d, want 1: %#v", len(idx.Edges), idx.Edges)
		}
		if idx.Edges[0].Kind != "call" {
			t.Fatalf("kind = %q", idx.Edges[0].Kind)
		}
		if idx.Edges[0].To.SymbolID != review.SymbolID("com.example.Dep.label()") {
			t.Fatalf("target = %q", idx.Edges[0].To.SymbolID)
		}
	})

	t.Run("same_class_unambiguous", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{
			"src/Service.java": []byte(`package com.example;

public class Service {
    public void entry() { run(); }
    public void run() {}
    public void run(String name) {}
}
`),
		})
		idx, err := Resolve(t.Context(), cat)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if len(idx.Edges) != 1 {
			t.Fatalf("edges = %d, want 1: %#v", len(idx.Edges), idx.Edges)
		}
		if idx.Edges[0].To.SymbolID != review.SymbolID("com.example.Service.run()") {
			t.Fatalf("target = %q", idx.Edges[0].To.SymbolID)
		}
	})

	t.Run("overload_ambiguous", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{
			"src/Service.java": []byte(`package com.example;

public class Service {
    public void entry(Object o) { run(o); }
    public void run(int x) {}
    public void run(String name) {}
}
`),
		})
		idx, err := Resolve(t.Context(), cat)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if len(idx.Edges) != 0 {
			t.Fatalf("ambiguous call should not become edge: %#v", idx.Edges)
		}
		if !hasUnresolved(idx, "com.example.Service.run") {
			t.Fatalf("unresolved = %#v", idx.Unresolved)
		}
	})

	t.Run("wildcard_import", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{
			"src/Caller.java": []byte(`package com.example;

import com.example.util.*;

public class Caller {
    public void go() { Helper.ping(); }
}
`),
			"src/util/Helper.java": []byte(`package com.example.util;

public class Helper {
    public static void ping() {}
}
`),
		})
		idx, err := Resolve(t.Context(), cat)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if len(idx.Edges) != 1 {
			t.Fatalf("edges = %d, want 1: %#v", len(idx.Edges), idx.Edges)
		}
		if idx.Edges[0].To.SymbolID != review.SymbolID("com.example.util.Helper.ping()") {
			t.Fatalf("target = %q", idx.Edges[0].To.SymbolID)
		}
	})

	t.Run("external_type_unknown", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{
			"src/Caller.java": []byte(`package com.example;

import java.util.List;

public class Caller {
    List<String> items;
    public void go() { items.size(); }
}
`),
		})
		idx, err := Resolve(t.Context(), cat)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if len(idx.Edges) != 0 {
			t.Fatalf("external receiver should stay unresolved: %#v", idx.Edges)
		}
		if len(idx.Unresolved) == 0 {
			t.Fatal("expected unresolved candidate")
		}
	})

	t.Run("reflection_unknown", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{
			"src/Caller.java": []byte(`package com.example;

public class Caller {
    public void go() throws Exception {
        Class.forName("com.example.Dep");
    }
}
`),
		})
		idx, err := Resolve(t.Context(), cat)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if len(idx.Edges) != 0 {
			t.Fatalf("reflection should not resolve: %#v", idx.Edges)
		}
		if !hasUnresolved(idx, "Class") {
			t.Fatalf("unresolved = %#v", idx.Unresolved)
		}
	})

	t.Run("q14_fixture_snapshot", func(t *testing.T) {
		cat := indexFixture(t)
		idx, err := Resolve(context.Background(), cat)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if idx.Snapshot.RepoID != cat.Snapshot.RepoID {
			t.Fatalf("snapshot mismatch")
		}
	})
}

func indexFromSources(t *testing.T, head map[string][]byte) *Catalog {
	var paths []string
	for p := range head {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	changes := source.ChangeSet{
		Snapshot: review.SnapshotRef{RepoID: review.RepoID("/tmp/q59"), BaseSHA: "b", HeadSHA: "h"},
		Changes:  make([]source.Change, 0, len(paths)),
	}
	for _, path := range paths {
		changes.Changes = append(changes.Changes, source.Change{
			Path:     path,
			HeadHash: contentHash(head[path]),
		})
	}
	reader := memReader{head: head}
	raw, err := indexWithReader(t.Context(), changes, source.LanguageProfile{}, reader)
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	return raw.(*Catalog)
}

func hasUnresolved(idx source.DependencyIndex, name string) bool {
	return slices.ContainsFunc(idx.Unresolved, func(c source.Candidate) bool {
		return c.Name == name && c.Certainty == source.CertaintyUnknown
	})
}
