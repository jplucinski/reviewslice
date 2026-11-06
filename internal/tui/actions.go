package tui

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

// ReviewCommands is the engine surface the TUI form calls.
// The concrete service stays outside this package; the TUI owns the interface.
type ReviewCommands interface {
	RecordDecision(ctx context.Context, cmd engine.DecisionCommand, actor engine.Actor) (engine.CommandResult, error)
	RecordFeedback(ctx context.Context, cmd engine.FeedbackCommand, actor engine.Actor) (engine.CommandResult, error)
	RequestAnalysis(ctx context.Context, cmd engine.RequestAnalysisCommand) (engine.JobRef, error)
	LoadSession(ctx context.Context, id engine.SessionID) (engine.SessionAggregate, error)
}

// FormInput is the read-only target a form opens against.
// ActorID is the human channel identity. The form sets AuthorHuman itself.
// Worker keeps running when the TUI exits.
type FormInput struct {
	Ctx         context.Context
	Commands    ReviewCommands
	Worker      Worker
	SessionID   engine.SessionID
	ActorID     string
	Target      review.NodeID
	Snapshot    review.SnapshotRef
	Version     engine.Version
	Obligations []review.RequirementID
}

// EngineMsg is the result of one form submit.
// Conflict is a version or snapshot clash. Unknown means the command was sent and the result was not confirmed.
// An agent actor does not record a human review.
type EngineMsg struct {
	CommandID string
	Version   engine.Version
	Snapshot  review.SnapshotRef
	Conflict  bool
	Unknown   bool
	JobID     engine.JobID
	Actor     engine.Actor
	Err       error
}

var commandSeq atomic.Uint64

func nextCommandID() string {
	return fmt.Sprintf("tui-%d", commandSeq.Add(1))
}

// OpenForm maps review, waiver, analysis, and feedback actions onto a form.
// Opening does not submit and does not call the engine.
func OpenForm(action ActionID, in FormInput) (Form, error) {
	switch action {
	case ActionReviewOpen, ActionWaiverOpen, ActionAnalysisOpen, ActionFeedbackOpen:
	default:
		return Form{}, fmt.Errorf("action %s does not open a form", action)
	}
	if in.SessionID == "" {
		return Form{}, errors.New("session id is required")
	}
	if action != ActionAnalysisOpen && in.Target == "" {
		return Form{}, errors.New("form target is required")
	}
	ctx := in.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	f := Form{
		action:    action,
		ctx:       ctx,
		commands:  in.Commands,
		worker:    in.Worker,
		sessionID: in.SessionID,
		actor:     engine.Actor{Kind: review.AuthorHuman, ID: in.ActorID},
		target:    in.Target,
		snapshot:  in.Snapshot,
		version:   in.Version,
		controls:  formControls(action, in),
	}
	f.focus = focusFirst(f.controls)
	return f, nil
}
