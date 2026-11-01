package presentation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

// ErrHashMismatch means stored snapshot bytes do not match the evidence content hash.
var ErrHashMismatch = errors.New("snapshot hash mismatch")

// ErrEvidenceNotFound means the session graph has no evidence node with that id.
var ErrEvidenceNotFound = errors.New("evidence not found")

// SourceReader loads one blob from an immutable snapshot.
// The working tree is outside this port.
type SourceReader interface {
	Read(ctx context.Context, ref review.SourceRef) (SnapshotBlob, error)
}

// SnapshotBlob is the stored body for one side and path.
type SnapshotBlob struct {
	Side        review.Side
	Path        string
	ContentHash string
	Bytes       []byte
}

// EvidenceSide is one snapshot side of an evidence projection.
type EvidenceSide struct {
	Snapshot    review.SnapshotRef
	Side        review.Side
	Path        string
	ContentHash string
	Text        string
}

// EvidenceView is the typed evidence projection shared by later viewers.
type EvidenceView struct {
	ID          review.EvidenceID
	Before      *EvidenceSide
	After       *EvidenceSide
	Diff        string
	Outcome     review.EvidenceOutcome
	Diagnostics []review.Diagnostic
}

// GetEvidence reads the evidence node from the stored session snapshot.
// Before and after come from that snapshot's side, path, and content hash.
func (s *Service) GetEvidence(ctx context.Context, session engine.SessionID, id review.EvidenceID) (EvidenceView, error) {
	if s == nil || s.src == nil {
		return EvidenceView{}, fmt.Errorf("view source is required")
	}
	if err := ctx.Err(); err != nil {
		return EvidenceView{}, err
	}
	if session == "" {
		return EvidenceView{}, fmt.Errorf("session id is required")
	}
	if id == "" {
		return EvidenceView{}, fmt.Errorf("evidence id is required")
	}
	reader, ok := s.src.(SourceReader)
	if !ok {
		return EvidenceView{}, fmt.Errorf("source reader is required")
	}

	agg, err := s.src.LoadAggregate(ctx, session)
	if err != nil {
		return EvidenceView{}, err
	}
	if agg.ID == "" {
		return EvidenceView{}, ErrSessionNotFound
	}
	node, ok := findEvidence(agg.Graph, id)
	if !ok {
		return EvidenceView{}, ErrEvidenceNotFound
	}

	before, err := readSnapshotSide(ctx, reader, node.Before)
	if err != nil {
		return EvidenceView{}, err
	}
	after, err := readSnapshotSide(ctx, reader, node.After)
	if err != nil {
		return EvidenceView{}, err
	}
	return EvidenceView{
		ID:          id,
		Before:      before,
		After:       after,
		Diff:        snapshotDiff(before, after),
		Outcome:     evidenceOutcome(node),
		Diagnostics: evidenceDiagnostics(agg.Graph, node.ID),
	}, nil
}

func findEvidence(g review.Graph, id review.EvidenceID) (review.Node, bool) {
	for _, node := range g.Nodes {
		if node.Type == review.NodeTypeEvidence && node.ID == review.NodeID(id) {
			return node, true
		}
	}
	return review.Node{}, false
}

func readSnapshotSide(ctx context.Context, reader SourceReader, ref *review.SourceRef) (*EvidenceSide, error) {
	if ref == nil {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	blob, err := reader.Read(ctx, *ref)
	if err != nil {
		return nil, err
	}
	sum := hashBytes(blob.Bytes)
	if ref.ContentHash == "" || blob.ContentHash != ref.ContentHash || sum != ref.ContentHash {
		return nil, fmt.Errorf("%w: %s %s", ErrHashMismatch, ref.Side, ref.Path)
	}
	if blob.Side != "" && blob.Side != ref.Side {
		return nil, fmt.Errorf("%w: side %s", ErrHashMismatch, blob.Side)
	}
	if blob.Path != "" && blob.Path != ref.Path {
		return nil, fmt.Errorf("%w: path %s", ErrHashMismatch, blob.Path)
	}
	return &EvidenceSide{
		Snapshot:    ref.Snapshot,
		Side:        ref.Side,
		Path:        ref.Path,
		ContentHash: ref.ContentHash,
		Text:        string(blob.Bytes),
	}, nil
}

func evidenceOutcome(node review.Node) review.EvidenceOutcome {
	stored := review.EvidenceOutcome(node.Subtype)
	if node.Provenance.RunID == "" {
		switch stored {
		case review.OutcomeFailed, review.OutcomeStale, review.OutcomeUnknown:
			return stored
		default:
			return review.OutcomeNotRun
		}
	}
	switch stored {
	case "", review.OutcomeNotRun, "not_run":
		return review.OutcomeNotRun
	default:
		return stored
	}
}

func evidenceDiagnostics(g review.Graph, id review.NodeID) []review.Diagnostic {
	index := -1
	for i, node := range g.Nodes {
		if node.ID == id {
			index = i
			break
		}
	}
	out := []review.Diagnostic{}
	if index < 0 {
		return out
	}
	prefix := "nodes[" + itoa(index) + "]"
	for _, diag := range review.ValidateStructure(g) {
		if diag.Path == prefix || strings.HasPrefix(diag.Path, prefix+".") {
			out = append(out, diag)
		}
	}
	return out
}

func snapshotDiff(before, after *EvidenceSide) string {
	if before == nil && after == nil {
		return ""
	}
	var baseText, headText string
	if before != nil {
		baseText = before.Text
	}
	if after != nil {
		headText = after.Text
	}
	if baseText == headText {
		return ""
	}
	var b strings.Builder
	b.WriteString("--- BASE\n+++ HEAD\n")
	writeDiffLines(&b, "-", baseText)
	writeDiffLines(&b, "+", headText)
	return b.String()
}

func writeDiffLines(b *strings.Builder, prefix, text string) {
	if text == "" {
		return
	}
	for _, line := range strings.Split(text, "\n") {
		b.WriteString(prefix)
		b.WriteString(line)
		b.WriteByte('\n')
	}
}

func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var buf [20]byte
	pos := len(buf)
	n := i
	for n > 0 {
		pos--
		buf[pos] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[pos:])
}
