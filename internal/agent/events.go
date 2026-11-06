package agent

import (
	"context"
	"errors"

	"github.com/jedrz/changegraph/internal/transport/localapi"
)

// EventReader is the shared session stream the agent follows.
type EventReader interface {
	Events(ctx context.Context, lastVersion int64) (localapi.EventBatch, error)
}

// SharedDecision is one decision the agent can see. The author comes from the event.
type SharedDecision struct {
	SessionID  string
	Version    int64
	AuthorKind string
	ActorID    string
	NodeID     string
	Status     string
	Reason     string
}

// DecisionView is the contiguous decision suffix, or a resync marker.
type DecisionView struct {
	ResyncRequired bool
	SessionVersion int64
	Decisions      []SharedDecision
}

// ReadDecisions maps the event stream into decisions. It does not send authorKind.
func ReadDecisions(ctx context.Context, src EventReader, lastVersion int64) (DecisionView, error) {
	if err := ctx.Err(); err != nil {
		return DecisionView{}, err
	}
	if src == nil {
		return DecisionView{}, errors.New("event reader is required")
	}
	batch, err := src.Events(ctx, lastVersion)
	if err != nil {
		return DecisionView{}, err
	}
	view := DecisionView{
		ResyncRequired: batch.ResyncRequired,
		SessionVersion: batch.SessionVersion,
		Decisions:      []SharedDecision{},
	}
	if batch.ResyncRequired {
		return view, nil
	}
	for _, event := range batch.Events {
		if event.Kind != "record_decision" && event.Kind != "propose_decision" {
			continue
		}
		view.Decisions = append(view.Decisions, SharedDecision{
			SessionID:  event.SessionID,
			Version:    event.Version,
			AuthorKind: event.AuthorKind,
			ActorID:    event.ActorID,
			NodeID:     event.NodeID,
			Status:     event.Status,
			Reason:     event.Reason,
		})
	}
	return view, nil
}
