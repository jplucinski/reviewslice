package engine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

// ErrInvalidTransition means the requested C10 session state change is not allowed.
var ErrInvalidTransition = errors.New("INVALID_TRANSITION")

// ErrSessionStoreRequired means the service was not bound to a SessionStore.
var ErrSessionStoreRequired = errors.New("SESSION_STORE_REQUIRED")

// CreateSessionCommand opens a review session for one snapshot identity (FR01).
type CreateSessionCommand struct {
	CommandID string
	Snapshot  review.SnapshotRef
}

// Session is the public session view returned by command handlers.
type Session struct {
	ID        SessionID
	Version   Version
	State     SessionState
	Snapshot  review.SnapshotRef
	GraphID   review.GraphID
	GraphSnap review.SnapshotRef
}

// SessionTransitionCommand moves a session along the C10 lifecycle.
type SessionTransitionCommand struct {
	CommandID       string
	SessionID       SessionID
	To              SessionState
	ExpectedVersion Version
}

// JobOutcomeCommand records analysis job completion without closing an open review.
type JobOutcomeCommand struct {
	CommandID       string
	SessionID       SessionID
	JobState        JobState
	ExpectedVersion Version
}

// RefreshSnapshotCommand binds a new snapshot while preserving session history (C10).
type RefreshSnapshotCommand struct {
	CommandID       string
	SessionID       SessionID
	Snapshot        review.SnapshotRef
	ExpectedVersion Version
}

var (
	serviceStores sync.Map
	graphSeq      atomic.Uint64
)

// NewSessionService binds persistence for session commands. Scheduler may be nil when only session APIs are used.
func NewSessionService(store SessionStore, sched *Scheduler) *Service {
	s := &Service{sched: sched}
	bindSessionStore(s, store)
	return s
}

func bindSessionStore(s *Service, store SessionStore) {
	if s == nil || store == nil {
		return
	}
	serviceStores.Store(s, store)
}

func sessionStoreFor(s *Service) SessionStore {
	if s == nil {
		return nil
	}
	v, ok := serviceStores.Load(s)
	if !ok {
		return nil
	}
	return v.(SessionStore)
}

// CreateSession persists a new session in CREATED state with idempotent command handling.
func (s *Service) CreateSession(ctx context.Context, cmd CreateSessionCommand) (Session, error) {
	store := sessionStoreFor(s)
	if store == nil {
		return Session{}, ErrSessionStoreRequired
	}
	if err := ctx.Err(); err != nil {
		return Session{}, err
	}
	if cmd.CommandID == "" {
		return Session{}, fmt.Errorf("command id is required")
	}
	if cmd.Snapshot.RepoID == "" || cmd.Snapshot.BaseSHA == "" || cmd.Snapshot.HeadSHA == "" {
		return Session{}, fmt.Errorf("snapshot repo and revisions are required")
	}

	sid := SessionID("sess-" + cmd.CommandID)
	graphID := review.GraphID(fmt.Sprintf("graph-%d", graphSeq.Add(1)))
	agg := SessionAggregate{
		ID:       sid,
		State:    SessionCreated,
		Snapshot: cmd.Snapshot,
		Graph: review.Graph{
			SchemaVersion: source.SchemaVersion,
			GraphID:       graphID,
			Snapshot:      cmd.Snapshot,
		},
	}
	result := CommandResult{CommandID: cmd.CommandID, Version: 1}
	mut := Mutation{
		Session:         agg,
		ExpectedVersion: 0,
		CommandID:       cmd.CommandID,
		PayloadHash:     payloadHashCreateSession(cmd),
		Result:          result,
	}
	if _, err := store.Commit(ctx, mut); err != nil {
		return Session{}, err
	}
	stored, err := store.Load(ctx, sid)
	if err != nil {
		return Session{}, err
	}
	return sessionView(stored), nil
}

// TransitionSession applies an allowed C10 state change inside one command transaction.
func (s *Service) TransitionSession(ctx context.Context, cmd SessionTransitionCommand) (Session, error) {
	store := sessionStoreFor(s)
	if store == nil {
		return Session{}, ErrSessionStoreRequired
	}
	if err := ctx.Err(); err != nil {
		return Session{}, err
	}
	if cmd.CommandID == "" || cmd.SessionID == "" {
		return Session{}, fmt.Errorf("command and session id are required")
	}
	current, err := store.Load(ctx, cmd.SessionID)
	if err != nil {
		return Session{}, err
	}
	if current.ID == "" {
		return Session{}, fmt.Errorf("session not found")
	}
	if !canTransition(current.State, cmd.To) {
		return Session{}, ErrInvalidTransition
	}
	next := current
	next.State = cmd.To
	result := CommandResult{CommandID: cmd.CommandID, Version: current.Version + 1}
	mut := Mutation{
		Session:         next,
		ExpectedVersion: cmd.ExpectedVersion,
		CommandID:       cmd.CommandID,
		PayloadHash:     payloadHashTransition(cmd),
		Result:          result,
	}
	if _, err := store.Commit(ctx, mut); err != nil {
		return Session{}, err
	}
	stored, err := store.Load(ctx, cmd.SessionID)
	if err != nil {
		return Session{}, err
	}
	return sessionView(stored), nil
}

// ApplyJobOutcome records job completion without closing an in-progress review (Q29).
func (s *Service) ApplyJobOutcome(ctx context.Context, cmd JobOutcomeCommand) (Session, error) {
	store := sessionStoreFor(s)
	if store == nil {
		return Session{}, ErrSessionStoreRequired
	}
	if err := ctx.Err(); err != nil {
		return Session{}, err
	}
	if cmd.CommandID == "" || cmd.SessionID == "" {
		return Session{}, fmt.Errorf("command and session id are required")
	}
	current, err := store.Load(ctx, cmd.SessionID)
	if err != nil {
		return Session{}, err
	}
	if current.ID == "" {
		return Session{}, fmt.Errorf("session not found")
	}
	next := current
	switch cmd.JobState {
	case JobFailed, JobInterrupted, JobCancelled:
		switch current.State {
		case SessionInReview, SessionReviewable, SessionCompleted:
			// Failed analysis must not close or cancel an open review.
		case SessionAnalyzing:
			next.State = SessionFailed
		}
	case JobSucceeded:
		switch current.State {
		case SessionAnalyzing:
			next.State = SessionReviewable
		case SessionCollecting:
			next.State = SessionAnalyzing
		}
	default:
		return sessionView(current), nil
	}
	if next.State == current.State && next.Version == current.Version {
		return sessionView(current), nil
	}
	result := CommandResult{CommandID: cmd.CommandID, Version: current.Version + 1}
	mut := Mutation{
		Session:         next,
		ExpectedVersion: cmd.ExpectedVersion,
		CommandID:       cmd.CommandID,
		PayloadHash:     payloadHashJobOutcome(cmd),
		Result:          result,
	}
	if _, err := store.Commit(ctx, mut); err != nil {
		return Session{}, err
	}
	stored, err := store.Load(ctx, cmd.SessionID)
	if err != nil {
		return Session{}, err
	}
	return sessionView(stored), nil
}

// RefreshSnapshot starts a new graph generation for a new snapshot without erasing history (Q29).
func (s *Service) RefreshSnapshot(ctx context.Context, cmd RefreshSnapshotCommand) (Session, error) {
	store := sessionStoreFor(s)
	if store == nil {
		return Session{}, ErrSessionStoreRequired
	}
	if err := ctx.Err(); err != nil {
		return Session{}, err
	}
	if cmd.CommandID == "" || cmd.SessionID == "" {
		return Session{}, fmt.Errorf("command and session id are required")
	}
	if cmd.Snapshot.RepoID == "" || cmd.Snapshot.BaseSHA == "" || cmd.Snapshot.HeadSHA == "" {
		return Session{}, fmt.Errorf("snapshot repo and revisions are required")
	}
	current, err := store.Load(ctx, cmd.SessionID)
	if err != nil {
		return Session{}, err
	}
	if current.ID == "" {
		return Session{}, fmt.Errorf("session not found")
	}
	if current.State != SessionCompleted && current.State != SessionInReview {
		return Session{}, ErrInvalidTransition
	}
	prevGraph := current.Graph
	next := current
	next.State = SessionInReview
	next.Snapshot = cmd.Snapshot
	next.Graph = review.Graph{
		SchemaVersion: source.SchemaVersion,
		GraphID:       review.GraphID(fmt.Sprintf("graph-%d", graphSeq.Add(1))),
		Snapshot:      cmd.Snapshot,
		Nodes:         prevGraph.Nodes,
		Edges:         prevGraph.Edges,
		Assessments:   prevGraph.Assessments,
	}
	result := CommandResult{CommandID: cmd.CommandID, Version: current.Version + 1}
	mut := Mutation{
		Session:         next,
		ExpectedVersion: cmd.ExpectedVersion,
		CommandID:       cmd.CommandID,
		PayloadHash:     payloadHashRefreshSnapshot(cmd),
		Result:          result,
	}
	if _, err := store.Commit(ctx, mut); err != nil {
		return Session{}, err
	}
	stored, err := store.Load(ctx, cmd.SessionID)
	if err != nil {
		return Session{}, err
	}
	return sessionView(stored), nil
}

func sessionView(agg SessionAggregate) Session {
	return Session{
		ID:        agg.ID,
		Version:   agg.Version,
		State:     agg.State,
		Snapshot:  agg.Snapshot,
		GraphID:   agg.Graph.GraphID,
		GraphSnap: agg.Graph.Snapshot,
	}
}

func canTransition(from, to SessionState) bool {
	if from == to {
		return true
	}
	allowed := map[SessionState][]SessionState{
		SessionCreated:    {SessionCollecting, SessionCancelled},
		SessionCollecting: {SessionAnalyzing, SessionFailed, SessionCancelled},
		SessionAnalyzing:  {SessionReviewable, SessionFailed, SessionCancelled},
		SessionReviewable: {SessionInReview, SessionCancelled},
		SessionInReview:   {SessionCompleted, SessionAnalyzing, SessionCancelled},
		SessionCompleted:  {SessionInReview, SessionAnalyzing},
		SessionFailed:     {SessionCollecting, SessionAnalyzing, SessionInReview},
	}
	for _, next := range allowed[from] {
		if next == to {
			return true
		}
	}
	return false
}

func payloadHashCreateSession(cmd CreateSessionCommand) string {
	s := cmd.Snapshot
	return fmt.Sprintf("create|%s|%s|%s|%s", s.RepoID, s.BaseSHA, s.HeadSHA, s.DirtyContentHash)
}

func payloadHashTransition(cmd SessionTransitionCommand) string {
	return fmt.Sprintf("transition|%s|%s", cmd.SessionID, cmd.To)
}

func payloadHashJobOutcome(cmd JobOutcomeCommand) string {
	return fmt.Sprintf("job|%s|%s", cmd.SessionID, cmd.JobState)
}

func payloadHashRefreshSnapshot(cmd RefreshSnapshotCommand) string {
	s := cmd.Snapshot
	return fmt.Sprintf("refresh|%s|%s|%s|%s|%s", cmd.SessionID, s.RepoID, s.BaseSHA, s.HeadSHA, s.DirtyContentHash)
}

// ApplyAuthoredGraphCommand installs a compiled review graph on a session.
type ApplyAuthoredGraphCommand struct {
	CommandID string
	SessionID SessionID
	Snapshot  review.SnapshotRef
	Graph     review.Graph
}

// ApplyAuthoredGraph stores the graph the UI reads. A failed analysis session becomes reviewable.
func (s *Service) ApplyAuthoredGraph(ctx context.Context, cmd ApplyAuthoredGraphCommand) (Session, error) {
	store := sessionStoreFor(s)
	if store == nil {
		return Session{}, ErrSessionStoreRequired
	}
	if err := ctx.Err(); err != nil {
		return Session{}, err
	}
	if cmd.CommandID == "" || cmd.SessionID == "" {
		return Session{}, fmt.Errorf("command and session id are required")
	}
	if cmd.Snapshot.RepoID == "" || cmd.Snapshot.BaseSHA == "" || cmd.Snapshot.HeadSHA == "" {
		return Session{}, fmt.Errorf("snapshot repo and revisions are required")
	}
	if diags := review.ValidateStructure(cmd.Graph); len(diags) != 0 {
		return Session{}, fmt.Errorf("%s", diags[0].Code)
	}
	current, err := store.Load(ctx, cmd.SessionID)
	if err != nil {
		return Session{}, err
	}
	if current.State == "" {
		return Session{}, fmt.Errorf("session not found")
	}
	next := current
	graph := cmd.Graph
	graph.Snapshot = cmd.Snapshot
	if graph.SchemaVersion == "" {
		graph.SchemaVersion = source.SchemaVersion
	}
	next.Graph = graph
	next.Snapshot = cmd.Snapshot
	switch current.State {
	case SessionInReview, SessionCompleted, SessionReviewable:
	default:
		next.State = SessionReviewable
	}
	result := CommandResult{CommandID: cmd.CommandID, Version: current.Version + 1}
	if _, err := store.Commit(ctx, Mutation{
		Session:         next,
		ExpectedVersion: current.Version,
		CommandID:       cmd.CommandID,
		PayloadHash:     payloadHashAuthoredGraph(cmd),
		Result:          result,
	}); err != nil {
		return Session{}, err
	}
	stored, err := store.Load(ctx, cmd.SessionID)
	if err != nil {
		return Session{}, err
	}
	return sessionView(stored), nil
}

func payloadHashAuthoredGraph(cmd ApplyAuthoredGraphCommand) string {
	s := cmd.Snapshot
	return fmt.Sprintf("author|%s|%s|%s|%s|%s|%d", cmd.SessionID, s.RepoID, s.BaseSHA, s.HeadSHA, cmd.Graph.GraphID, len(cmd.Graph.Nodes))
}
