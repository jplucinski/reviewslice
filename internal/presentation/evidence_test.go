package presentation_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
)

// paySnapshot is the one evidence fixture: BASE bytes A, HEAD bytes B, checkout bytes C.
type paySnapshot struct {
	ref      review.SnapshotRef
	base     []byte
	head     []byte
	checkout []byte
	path     string
}

func loadPaySnapshot() paySnapshot {
	return paySnapshot{
		ref: review.SnapshotRef{
			RepoID:  "repo",
			BaseSHA: "base-sha",
			HeadSHA: "head-sha",
		},
		base:     []byte("A"),
		head:     []byte("B"),
		checkout: []byte("C"),
		path:     "Pay.java",
	}
}

func testWrongHashRejection(t *testing.T) {
	fix := loadPaySnapshot()
	bad := contentHash([]byte("nope"))
	node := review.Node{
		ID:   "ev-hash",
		Type: review.NodeTypeEvidence,
		Before: &review.SourceRef{
			Snapshot:    fix.ref,
			Side:        review.SideBase,
			Path:        fix.path,
			ContentHash: bad,
		},
	}
	reader := newSnapshotReader(fix)
	reader.checkout = append([]byte(nil), []byte("mutated-checkout")...)

	_, err := evidenceService(fix, reader, node).GetEvidence(context.Background(), "sess-1", "ev-hash")
	if !errors.Is(err, presentation.ErrHashMismatch) {
		t.Fatalf("GetEvidence err = %v, want hash mismatch", err)
	}
	if reader.checkoutReads != 0 {
		t.Fatalf("checkout reads = %d", reader.checkoutReads)
	}
}

func testBaseHeadWhileCheckout(t *testing.T) {
	fix := loadPaySnapshot()
	node := review.Node{
		ID:      "ev-pay",
		Type:    review.NodeTypeEvidence,
		Subtype: string(review.OutcomeFailed),
		Before: &review.SourceRef{
			Snapshot:    fix.ref,
			Side:        review.SideBase,
			Path:        fix.path,
			ContentHash: contentHash(fix.base),
		},
		After: &review.SourceRef{
			Snapshot:    fix.ref,
			Side:        review.SideHead,
			Path:        fix.path,
			ContentHash: contentHash(fix.head),
		},
		Provenance: review.Provenance{RunID: "run-1"},
	}
	reader := newSnapshotReader(fix)
	reader.checkout = []byte("C")

	got, err := evidenceService(fix, reader, node).GetEvidence(context.Background(), "sess-1", "ev-pay")
	if err != nil {
		t.Fatal(err)
	}
	if got.Before == nil || got.After == nil {
		t.Fatalf("sides = %+v %+v", got.Before, got.After)
	}
	if got.Before.Text != "A" || got.After.Text != "B" {
		t.Fatalf("before %q after %q", got.Before.Text, got.After.Text)
	}
	if got.Before.Text == string(reader.checkout) || got.After.Text == string(reader.checkout) {
		t.Fatal("working tree replaced snapshot bytes")
	}
	if got.Before.Side != review.SideBase || got.After.Side != review.SideHead {
		t.Fatalf("sides %s %s", got.Before.Side, got.After.Side)
	}
	if got.Before.ContentHash != contentHash(fix.base) || got.After.ContentHash != contentHash(fix.head) {
		t.Fatalf("hashes %s %s", got.Before.ContentHash, got.After.ContentHash)
	}
	if got.Before.Snapshot != fix.ref || got.After.Snapshot != fix.ref {
		t.Fatalf("snapshot = %+v %+v", got.Before.Snapshot, got.After.Snapshot)
	}
	if got.Diff != "--- BASE\n+++ HEAD\n-A\n+B\n" {
		t.Fatalf("diff = %q", got.Diff)
	}
	if got.Outcome != review.OutcomeFailed {
		t.Fatalf("outcome = %s", got.Outcome)
	}
	if reader.checkoutReads != 0 {
		t.Fatalf("checkout reads = %d", reader.checkoutReads)
	}
}

func testNotRunWithoutManifest(t *testing.T) {
	fix := loadPaySnapshot()
	node := review.Node{
		ID:    "ev-discovered",
		Type:  review.NodeTypeEvidence,
		Title: "com.Example.NotExecuted",
	}
	reader := newSnapshotReader(fix)
	reader.checkout = []byte("C")

	got, err := evidenceService(fix, reader, node).GetEvidence(context.Background(), "sess-1", "ev-discovered")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "ev-discovered" || got.Outcome != review.OutcomeNotRun {
		t.Fatalf("evidence = %+v", got)
	}
	if got.Before != nil || got.After != nil || got.Diff != "" {
		t.Fatalf("unexpected body %+v %+v %q", got.Before, got.After, got.Diff)
	}
	if got.Diagnostics == nil {
		t.Fatal("diagnostics missing")
	}
	if reader.reads != 0 || reader.checkoutReads != 0 {
		t.Fatalf("reads = %d checkout = %d", reader.reads, reader.checkoutReads)
	}
}

func evidenceService(fix paySnapshot, reader *snapshotReader, nodes ...review.Node) *presentation.Service {
	return presentation.New(detailSource{
		agg: engine.SessionAggregate{
			ID:       "sess-1",
			Version:  1,
			Snapshot: fix.ref,
			Graph: review.Graph{
				SchemaVersion: "1.0",
				GraphID:       "g-evidence",
				Snapshot:      fix.ref,
				Nodes:         nodes,
			},
		},
		reader: reader,
	})
}

type detailSource struct {
	agg    engine.SessionAggregate
	reader *snapshotReader
}

func (d detailSource) LoadAggregate(_ context.Context, id engine.SessionID) (engine.SessionAggregate, error) {
	if d.agg.ID != id {
		return engine.SessionAggregate{}, nil
	}
	return d.agg, nil
}

func (d detailSource) AllowedActions(context.Context, engine.SessionAggregate) ([]string, error) {
	return nil, nil
}

func (d detailSource) Read(ctx context.Context, ref review.SourceRef) (presentation.SnapshotBlob, error) {
	return d.reader.Read(ctx, ref)
}

type snapshotReader struct {
	base          map[string][]byte
	head          map[string][]byte
	checkout      []byte
	reads         int
	checkoutReads int
}

func newSnapshotReader(fix paySnapshot) *snapshotReader {
	return &snapshotReader{
		base: map[string][]byte{
			fix.path: append([]byte(nil), fix.base...),
		},
		head: map[string][]byte{
			fix.path: append([]byte(nil), fix.head...),
		},
		checkout: append([]byte(nil), fix.checkout...),
	}
}

func (r *snapshotReader) Read(ctx context.Context, ref review.SourceRef) (presentation.SnapshotBlob, error) {
	if err := ctx.Err(); err != nil {
		return presentation.SnapshotBlob{}, err
	}
	r.reads++
	var body []byte
	var ok bool
	switch ref.Side {
	case review.SideBase:
		body, ok = r.base[ref.Path]
	case review.SideHead:
		body, ok = r.head[ref.Path]
	default:
		r.checkoutReads++
		return presentation.SnapshotBlob{}, errors.New("working tree is not a snapshot side")
	}
	if !ok {
		return presentation.SnapshotBlob{}, errors.New("snapshot blob not found")
	}
	if ref.Path == "Pay.java" && string(body) == string(r.checkout) && string(r.checkout) != "" {
		r.checkoutReads++
	}
	return presentation.SnapshotBlob{
		Side:        ref.Side,
		Path:        ref.Path,
		ContentHash: contentHash(body),
		Bytes:       append([]byte(nil), body...),
	}, nil
}

func contentHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
