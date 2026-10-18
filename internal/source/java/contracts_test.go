//go:build cgo

package java

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

func TestContracts(t *testing.T) {
	t.Run("rest_route_and_signature", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{
			"src/Api.java": []byte(`package com.example;

import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
public class Api {
    @GetMapping("/orders/{id}")
    public OrderResponse get(OrderRequest req) { return null; }
}
`),
			"src/OrderRequest.java": []byte(`package com.example;
public class OrderRequest { private String id; }
`),
			"src/OrderResponse.java": []byte(`package com.example;
public class OrderResponse { private String status; }
`),
		})
		batch := DetectContracts(cat, source.DependencyIndex{Snapshot: cat.Snapshot})
		subject := findSubject(batch, "route", "http")
		if subject == "" {
			t.Fatalf("facts = %#v", batch.Facts)
		}
		route := findContractFact(batch, "route", "http", subject)
		if route == nil || route.Value.Text != "GET /orders/{id}" {
			t.Fatalf("route fact = %#v", route)
		}
		sig := findContractFact(batch, "signature", "endpoint", subject)
		if sig == nil || sig.Value.Text != "OrderRequest->OrderResponse" {
			t.Fatalf("signature fact = %#v", sig)
		}
	})

	t.Run("dto_field_change_base_head", func(t *testing.T) {
		cat := indexFromBaseHead(t,
			map[string][]byte{
				"src/Event.java": []byte(`package com.example;
public class Event { private String name; }
`),
			},
			map[string][]byte{
				"src/Event.java": []byte(`package com.example;
public class Event { private String title; }
`),
				"src/Listener.java": []byte(`package com.example;

import org.springframework.kafka.annotation.KafkaListener;

public class Listener {
    @KafkaListener(topics = "events")
    public void on(Event event) {}
}
`),
			},
		)
		batch := DetectContracts(cat, source.DependencyIndex{Snapshot: cat.Snapshot})
		diff := findContractByValuePrefix(batch, "signature", "dto_field", "base:Event=")
		if diff == nil || !strings.Contains(diff.Value.Text, "head:Event=") {
			t.Fatalf("missing base/head dto_field diff: %#v", batch.Facts)
		}
	})

	t.Run("rename_not_compatible", func(t *testing.T) {
		cat := indexFromBaseHead(t,
			map[string][]byte{
				"src/Event.java": []byte(`package com.example;
public class Event { private String name; }
`),
			},
			map[string][]byte{
				"src/Event.java": []byte(`package com.example;
public class Event { private String title; }
`),
			},
		)
		batch := DetectContracts(cat, source.DependencyIndex{Snapshot: cat.Snapshot})
		compat := findContractFact(batch, "signature", "compatibility", "dto:Event")
		if compat == nil {
			t.Fatalf("facts = %#v", batch.Facts)
		}
		if compat.Value.Text != "rename" || compat.Certainty != source.CertaintyUnknown {
			t.Fatalf("compat = %#v", compat)
		}
	})

	t.Run("kafka_consumer_and_event", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{
			"src/Payload.java": []byte(`package com.example;
public class Payload { private int version; }
`),
			"src/In.java": []byte(`package com.example;

import org.springframework.kafka.annotation.KafkaListener;

public class In {
    @KafkaListener(topics = "orders")
    public void handle(Payload msg) {}
}
`),
		})
		batch := DetectContracts(cat, source.DependencyIndex{Snapshot: cat.Snapshot})
		subject := findSubject(batch, "consumer", "topic")
		if subject == "" {
			t.Fatalf("facts = %#v", batch.Facts)
		}
		if findContractFact(batch, "consumer", "topic", subject) == nil {
			t.Fatalf("missing consumer: %#v", batch.Facts)
		}
		ev := findContractFact(batch, "event", "kafka", subject)
		if ev == nil || !strings.Contains(ev.Value.Text, "orders") {
			t.Fatalf("event fact = %#v", ev)
		}
	})

	t.Run("kafka_producer", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{
			"src/Out.java": []byte(`package com.example;

import org.springframework.messaging.handler.annotation.SendTo;

public class Out {
    @SendTo("audit")
    public String emit() { return "ok"; }
}
`),
		})
		batch := DetectContracts(cat, source.DependencyIndex{Snapshot: cat.Snapshot})
		subject := findSubject(batch, "producer", "topic")
		if findContractFact(batch, "producer", "topic", subject) == nil {
			t.Fatalf("facts = %#v", batch.Facts)
		}
	})

	t.Run("external_consumer_unknown", func(t *testing.T) {
		cat := indexFromSources(t, map[string][]byte{
			"src/In.java": []byte(`package com.example;

import org.springframework.kafka.annotation.KafkaListener;

public class In {
    @KafkaListener(topics = "ext")
    public void handle(ExternalOrder msg) {}
}
`),
		})
		idx := source.DependencyIndex{
			Snapshot: cat.Snapshot,
			Unresolved: []source.Candidate{{
				Name:      "ExternalOrder",
				Certainty: source.CertaintyUnknown,
			}},
		}
		batch := DetectContracts(cat, idx)
		subject := findSubject(batch, "unresolved", "consumer")
		if findContractFact(batch, "unresolved", "consumer", subject) == nil {
			t.Fatalf("facts = %#v", batch.Facts)
		}
		ev := findContractFact(batch, "event", "kafka", subject)
		if ev == nil || ev.Certainty != source.CertaintyUnknown {
			t.Fatalf("event certainty = %#v", ev)
		}
	})
}

func indexFromBaseHead(t *testing.T, base, head map[string][]byte) *Catalog {
	paths := make(map[string]struct{})
	for p := range base {
		paths[p] = struct{}{}
	}
	for p := range head {
		paths[p] = struct{}{}
	}
	var list []string
	for p := range paths {
		list = append(list, p)
	}
	slices.Sort(list)
	changes := source.ChangeSet{
		Snapshot: review.SnapshotRef{RepoID: review.RepoID("/tmp/q16"), BaseSHA: "b", HeadSHA: "h"},
		Changes:  make([]source.Change, 0, len(list)),
	}
	for _, path := range list {
		ch := source.Change{Path: path}
		if b, ok := base[path]; ok {
			ch.BaseHash = contentHash(b)
		}
		if h, ok := head[path]; ok {
			ch.HeadHash = contentHash(h)
		}
		changes.Changes = append(changes.Changes, ch)
	}
	reader := memReader{base: base, head: head}
	raw, err := indexWithReader(context.Background(), changes, source.LanguageProfile{}, reader)
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	return raw.(*Catalog)
}

func findSubject(batch source.FactBatch, kind, valueType string) string {
	for _, f := range batch.Facts {
		if f.Kind == kind && f.Value.Type == valueType {
			return f.Subject
		}
	}
	return ""
}

func findContractFact(batch source.FactBatch, kind, valueType, subject string) *source.Fact {
	for i := range batch.Facts {
		f := &batch.Facts[i]
		if f.Kind == kind && f.Value.Type == valueType && f.Subject == subject {
			return f
		}
	}
	return nil
}

func findContractByValuePrefix(batch source.FactBatch, kind, valueType, prefix string) *source.Fact {
	for i := range batch.Facts {
		f := &batch.Facts[i]
		if f.Kind == kind && f.Value.Type == valueType && strings.HasPrefix(f.Value.Text, prefix) {
			return f
		}
	}
	return nil
}
