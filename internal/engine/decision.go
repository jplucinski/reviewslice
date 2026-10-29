package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jedrz/changegraph/internal/review"
)

const (
	// DecisionHumanReview is a human confirmation of explicit obligations.
	DecisionHumanReview = "human_review"
	// DecisionWaived records a waiver. It is not a satisfied human review.
	DecisionWaived = "waived"
	// DecisionAcceptedRisk records accepted risk and stays visible.
	DecisionAcceptedRisk = "accepted_risk"
	// DecisionProposed is an agent proposal. It does not satisfy human_review.
	DecisionProposed = "proposed"
)

var (
	// ErrHumanActorRequired means RecordDecision was not made on the human channel.
	ErrHumanActorRequired = errors.New("HUMAN_ACTOR_REQUIRED")
	// ErrAgentActorRequired means ProposeDecision was not made on the agent channel.
	ErrAgentActorRequired = errors.New("AGENT_ACTOR_REQUIRED")
	// ErrRationaleRequired means a waiver or accepted risk has no rationale.
	ErrRationaleRequired = errors.New("RATIONALE_REQUIRED")
	// ErrDecisionStatus means RecordDecision received a verdict it does not accept.
	ErrDecisionStatus = errors.New("DECISION_STATUS_INVALID")
	// ErrStaleSnapshot means the command snapshot is not the session snapshot.
	ErrStaleSnapshot = errors.New("STALE_SNAPSHOT")
)

// RecordDecision persists a human decision. The actor comes from the channel.
func (s *Service) RecordDecision(ctx context.Context, cmd DecisionCommand, actor Actor) (CommandResult, error) {
	if actor.Kind != review.AuthorHuman {
		return CommandResult{}, ErrHumanActorRequired
	}
	switch cmd.Status {
	case DecisionHumanReview, DecisionWaived, DecisionAcceptedRisk:
	default:
		return CommandResult{}, ErrDecisionStatus
	}
	if (cmd.Status == DecisionWaived || cmd.Status == DecisionAcceptedRisk) && strings.TrimSpace(cmd.Reason) == "" {
		return CommandResult{}, ErrRationaleRequired
	}
	return s.commitDecision(ctx, cmd, actor, cmd.Status, true)
}

// ProposeDecision stores an agent proposal. It never satisfies human_review.
func (s *Service) ProposeDecision(ctx context.Context, cmd DecisionCommand, actor Actor) (CommandResult, error) {
	if actor.Kind != review.AuthorAgent {
		return CommandResult{}, ErrAgentActorRequired
	}
	return s.commitDecision(ctx, cmd, actor, DecisionProposed, false)
}

func (s *Service) commitDecision(ctx context.Context, cmd DecisionCommand, actor Actor, status string, confirm bool) (CommandResult, error) {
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
	if cmd.NodeID == "" {
		return CommandResult{}, fmt.Errorf("decision target is required")
	}
	current, err := store.Load(ctx, cmd.SessionID)
	if err != nil {
		return CommandResult{}, err
	}
	if current.State == "" {
		return CommandResult{}, fmt.Errorf("session not found")
	}

	rec := DecisionRecord{
		NodeID:   cmd.NodeID,
		Status:   status,
		Actor:    actor,
		Reason:   cmd.Reason,
		Snapshot: cmd.Snapshot,
	}
	var confirmed []review.RequirementID
	if confirm {
		rec.ObligationIDs = append([]review.RequirementID(nil), cmd.ObligationIDs...)
		confirmed = append([]review.RequirementID(nil), cmd.ObligationIDs...)
	}
	decisions := make([]DecisionRecord, len(current.Decisions), len(current.Decisions)+1)
	copy(decisions, current.Decisions)
	next := current
	next.Decisions = append(decisions, rec)
	result := CommandResult{
		CommandID:            cmd.CommandID,
		Version:              current.Version + 1,
		ConfirmedObligations: confirmed,
	}
	mut := Mutation{
		Session:         next,
		ExpectedVersion: cmd.ExpectedVersion,
		CommandID:       cmd.CommandID,
		PayloadHash:     payloadHashDecision(status, cmd),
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

func payloadHashDecision(status string, cmd DecisionCommand) string {
	var b strings.Builder
	fmt.Fprintf(&b, "decision|%s|%s|%s|%s|%s|%s|%s|%s|%s",
		status, cmd.SessionID, cmd.NodeID, cmd.Status, cmd.Reason,
		cmd.Snapshot.RepoID, cmd.Snapshot.BaseSHA, cmd.Snapshot.HeadSHA, cmd.Snapshot.DirtyContentHash)
	for _, id := range cmd.ObligationIDs {
		b.WriteByte('|')
		b.WriteString(string(id))
	}
	return b.String()
}
