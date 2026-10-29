package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jedrz/changegraph/internal/review"
)

// ErrFeedbackVerdict means RecordFeedback received a verdict outside correct/incorrect/missing.
var ErrFeedbackVerdict = errors.New("FEEDBACK_VERDICT_INVALID")

// RecordFeedback persists human feedback on a claim. Corrections append graph nodes;
// the original claim remains. Incorrect and missing verdicts request reanalysis locally.
func (s *Service) RecordFeedback(ctx context.Context, cmd FeedbackCommand, actor Actor) (CommandResult, error) {
	if actor.Kind != review.AuthorHuman {
		return CommandResult{}, ErrHumanActorRequired
	}
	switch cmd.Verdict {
	case FeedbackCorrect, FeedbackIncorrect, FeedbackMissing:
	default:
		return CommandResult{}, ErrFeedbackVerdict
	}
	store := sessionStoreFor(s)
	if store == nil {
		return CommandResult{}, ErrSessionStoreRequired
	}
	if err := ctx.Err(); err != nil {
		return CommandResult{}, err
	}
	if cmd.CommandID == "" || cmd.SessionID == "" {
		return CommandResult{}, fmt.Errorf("command and session id are required")
	}
	if cmd.TargetID == "" {
		return CommandResult{}, fmt.Errorf("feedback target is required")
	}

	current, err := store.Load(ctx, cmd.SessionID)
	if err != nil {
		return CommandResult{}, err
	}
	if current.State == "" {
		return CommandResult{}, fmt.Errorf("session not found")
	}

	rec := FeedbackRecord{
		TargetID: cmd.TargetID,
		Verdict:  cmd.Verdict,
		Comment:  cmd.Comment,
		Actor:    actor,
		Snapshot: cmd.Snapshot,
	}
	next := current
	next.Graph = cloneGraphSnapshot(current.Graph, cmd.Snapshot)
	if cmd.Verdict == FeedbackIncorrect {
		corrected, corrID, ok := appendFeedbackCorrection(next.Graph, cmd.TargetID, cmd.CommandID, actor, cmd.Snapshot)
		if !ok {
			return CommandResult{}, fmt.Errorf("feedback target not found")
		}
		next.Graph = corrected
		rec.CorrectionNodeID = corrID
	}

	feedback := make([]FeedbackRecord, len(current.Feedback), len(current.Feedback)+1)
	copy(feedback, current.Feedback)
	next.Feedback = append(feedback, rec)

	reanalysis := cmd.Verdict == FeedbackIncorrect || cmd.Verdict == FeedbackMissing
	result := CommandResult{
		CommandID:           cmd.CommandID,
		Version:             current.Version + 1,
		ReanalysisRequested: reanalysis,
	}
	if reanalysis {
		result.ReanalysisTargets = []review.NodeID{cmd.TargetID}
	}

	mut := Mutation{
		Session:         next,
		ExpectedVersion: cmd.ExpectedVersion,
		CommandID:       cmd.CommandID,
		PayloadHash:     payloadHashFeedback(cmd),
		Result:          result,
	}
	if cmd.Snapshot != current.Snapshot {
		mut.ExpectedVersion = -1
		got, err := store.Commit(ctx, mut)
		if err == nil {
			return got, nil
		}
		if errors.Is(err, ErrIdempotencyConflict) {
			return CommandResult{}, err
		}
		return CommandResult{}, ErrStaleSnapshot
	}
	got, err := store.Commit(ctx, mut)
	if err != nil {
		return CommandResult{}, err
	}
	return got, nil
}

func payloadHashFeedback(cmd FeedbackCommand) string {
	var b strings.Builder
	fmt.Fprintf(&b, "feedback|%s|%s|%s|%s|%s|%s|%s|%s",
		cmd.SessionID, cmd.TargetID, cmd.Verdict, cmd.Comment,
		cmd.Snapshot.RepoID, cmd.Snapshot.BaseSHA, cmd.Snapshot.HeadSHA, cmd.Snapshot.DirtyContentHash)
	return b.String()
}

func appendFeedbackCorrection(g review.Graph, target review.NodeID, commandID string, actor Actor, snap review.SnapshotRef) (review.Graph, review.NodeID, bool) {
	orig, ok := graphNodeByID(g, target)
	if !ok {
		return g, "", false
	}
	corrID := review.NodeID(fmt.Sprintf("%s/fb-%s", target, commandID))
	alt := orig
	alt.ID = corrID
	alt.Title = "Reviewer correction"
	if strings.TrimSpace(alt.Summary) == "" {
		alt.Summary = "Human feedback correction"
	}
	alt.Provenance = review.Provenance{
		AuthorKind:    actor.Kind,
		AuthorID:      review.AuthorID(actor.ID),
		CreatedAt:     time.Now().UTC(),
		SchemaVersion: fmt.Sprintf("%d.0", review.SupportedSchemaMajor),
		Snapshot:      snap,
		Status:        review.StatusInterpretation,
	}
	edgeID := review.EdgeID("contradicts-" + string(target) + "-" + string(corrID))
	edge := review.Edge{
		ID:         edgeID,
		FromID:     target,
		Relation:   "contradicts",
		ToID:       corrID,
		Provenance: alt.Provenance,
	}
	out := g
	out.Nodes = append(append([]review.Node(nil), g.Nodes...), alt)
	out.Edges = append(append([]review.Edge(nil), g.Edges...), edge)
	return out, corrID, true
}

func graphNodeByID(g review.Graph, id review.NodeID) (review.Node, bool) {
	for _, n := range g.Nodes {
		if n.ID == id {
			return n, true
		}
	}
	return review.Node{}, false
}

func cloneGraphSnapshot(g review.Graph, snap review.SnapshotRef) review.Graph {
	out := g
	out.Snapshot = snap
	nodes := make([]review.Node, len(g.Nodes))
	copy(nodes, g.Nodes)
	out.Nodes = nodes
	edges := make([]review.Edge, len(g.Edges))
	copy(edges, g.Edges)
	out.Edges = edges
	return out
}
