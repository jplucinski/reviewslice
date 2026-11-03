// Package localapi is the loopback HTTP JSON API between a changegraph client and worker.
package localapi

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/worker"
)

const (
	// ProtocolMajor is the wire protocol major accepted by this process.
	ProtocolMajor = worker.ProtocolMajor
	// SchemaVersion is the schema this server writes. Minor versions of the same major stay readable.
	SchemaVersion = "1.0"
	// MaxBodyBytes is the maximum accepted request body.
	MaxBodyBytes int64 = 1 << 20
	// DefaultPageSize is the query page size used when the caller omits a limit.
	DefaultPageSize = 50
	// MaxPageSize is the largest query page the wire accepts.
	MaxPageSize = 100
	// HumanActorID is the actor id mapped from the human credential.
	HumanActorID = "local-human"
	// AgentActorID is the actor id mapped from the agent credential.
	AgentActorID = "local-agent"
)

const (
	// CodeUnauthorized means the bearer token is missing or not a current credential.
	CodeUnauthorized = worker.CodeUnauthorized
	// CodeProtocolMismatch means the protocol major is not supported.
	CodeProtocolMismatch = worker.CodeProtocolMismatch
	// CodeUnsupportedSchema means schemaVersion uses a rejected major.
	CodeUnsupportedSchema = string(review.CodeUnsupportedSchema)
	// CodeInvalidInput means the JSON body is not a valid wire value.
	CodeInvalidInput = string(review.CodeInvalidInput)
	// CodePayloadTooLarge means the body exceeds MaxBodyBytes.
	CodePayloadTooLarge = "PAYLOAD_TOO_LARGE"
	// CodeBrowserOrigin means the request carried a browser Origin.
	CodeBrowserOrigin = "BROWSER_ORIGIN"
	// CodePageLimit means a query asked for more than MaxPageSize items.
	CodePageLimit = "PAGE_LIMIT"
	// CodeUnsupported means the operation is not a supported command or query.
	CodeUnsupported = "UNSUPPORTED"
	// CodeDeadline means the request context ended before dispatch.
	CodeDeadline = "DEADLINE"
	// CodeLoopback means the connection is not from a loopback address.
	CodeLoopback = "LOOPBACK_ONLY"
	// CodeVersionConflict means expectedVersion is not the stored session version.
	CodeVersionConflict = "VERSION_CONFLICT"
	// CodeIdempotencyConflict means commandId was reused with a different payload.
	CodeIdempotencyConflict = "IDEMPOTENCY_CONFLICT"
	// CodeHumanActorRequired means the human credential is required.
	CodeHumanActorRequired = "HUMAN_ACTOR_REQUIRED"
	// CodeAgentActorRequired means the agent credential is required.
	CodeAgentActorRequired = "AGENT_ACTOR_REQUIRED"
	// CodeStaleSnapshot means the command snapshot is not the session snapshot.
	CodeStaleSnapshot = "STALE_SNAPSHOT"
	// CodeRationaleRequired means a waiver or accepted risk has no reason.
	CodeRationaleRequired = "RATIONALE_REQUIRED"
	// CodeJobNotFound means the job id is not in this session.
	CodeJobNotFound = "JOB_NOT_FOUND"
	// CodeSessionNotFound means the session id is unknown.
	CodeSessionNotFound = "SESSION_NOT_FOUND"
	// CodeEvidenceNotFound means the evidence id is not in the session graph.
	CodeEvidenceNotFound = "EVIDENCE_NOT_FOUND"
	// CodeNoValidCheckpoint means resume has no validated checkpoint.
	CodeNoValidCheckpoint = "NO_VALID_CHECKPOINT"
	// CodeStaleCursor means the query cursor does not match the graph version.
	CodeStaleCursor = "STALE_CURSOR"
)

const (
	actionCredential  = "use the human or agent credential file for this user"
	actionUpgrade     = "upgrade the client to the worker protocol"
	actionPayload     = "keep the request at or below 1 MiB"
	actionOrigin      = "call the loopback API without a browser Origin"
	actionPage        = "request at most 100 items"
	actionUnsupported = "use a supported command or query"
	actionDeadline    = "retry the same command id and payload"
	actionLoopback    = "send the request to 127.0.0.1"
	actionInvalid     = "correct the request and retry"
	actionVersion     = "reload the session and submit a new command id"
	actionIdempotency = "retry the same command id with the original payload"
	actionHuman       = "use the human credential to record this decision"
	actionAgent       = "use the agent credential to propose a decision"
	actionCheckpoint  = "resume a job only when it has a validated checkpoint"
	actionJob         = "query a job id returned by request_analysis"
	actionEvidence    = "request an evidence id from the session graph"
	actionNotFound    = "request an id that belongs to this session"
	actionCursor      = "reload the view and use the cursor for its graph version"
)

// ErrRedirect is returned when a response asks the client to follow a redirect.
var ErrRedirect = errors.New("redirect refused")

// Op selects the HTTP route for a client call.
type Op string

const (
	// OpHealth is GET /v1/health.
	OpHealth Op = "health"
	// OpCommand is POST /v1/commands.
	OpCommand Op = "command"
	// OpQuery is POST /v1/queries.
	OpQuery Op = "query"
)

// CommandKind is a supported command name.
type CommandKind string

const (
	CommandCreateSession   CommandKind = "create_session"
	CommandRequestAnalysis CommandKind = "request_analysis"
	CommandCancelJob       CommandKind = "cancel_job"
	CommandResumeJob       CommandKind = "resume_job"
	CommandRecordDecision  CommandKind = "record_decision"
	CommandRecordVisit     CommandKind = "record_visit"
	CommandRecordFeedback  CommandKind = "record_feedback"
	CommandUpdateSnapshot  CommandKind = "update_snapshot"
	CommandProposeDecision CommandKind = "propose_decision"
)

// QueryKind is a supported query name.
type QueryKind string

const (
	QueryGetSession  QueryKind = "get_session"
	QueryGetJob      QueryKind = "get_job"
	QueryGetView     QueryKind = "get_view"
	QueryGetNode     QueryKind = "get_node"
	QueryGetEvidence QueryKind = "get_evidence"
	QueryGetCoverage QueryKind = "get_coverage"
)

var supportedCommands = []CommandKind{
	CommandCreateSession,
	CommandRequestAnalysis,
	CommandCancelJob,
	CommandResumeJob,
	CommandRecordDecision,
	CommandRecordVisit,
	CommandRecordFeedback,
	CommandUpdateSnapshot,
	CommandProposeDecision,
}

var supportedQueries = []QueryKind{
	QueryGetSession,
	QueryGetJob,
	QueryGetView,
	QueryGetNode,
	QueryGetEvidence,
	QueryGetCoverage,
}

// SupportedCommands returns the command kinds this wire accepts.
func SupportedCommands() []CommandKind {
	out := make([]CommandKind, len(supportedCommands))
	copy(out, supportedCommands)
	return out
}

// SupportedQueries returns the query kinds this wire accepts.
func SupportedQueries() []QueryKind {
	out := make([]QueryKind, len(supportedQueries))
	copy(out, supportedQueries)
	return out
}

// Credentials are the channel secrets and the instance id published with them.
// The token values are not process arguments and are not written to logs.
type Credentials struct {
	Human      string
	Agent      string
	InstanceID string
}

// AgentCredential returns the agent channel secret.
// An MCP adapter takes this value and not the human credential.
func AgentCredential(credentials Credentials) string {
	return credentials.Agent
}

// Endpoint is a loopback worker the client calls after the protocol check.
// Token is sent only as an Authorization header.
type Endpoint struct {
	Port       int
	Protocol   int
	InstanceID string
	Token      string
}

// Request is one health, command, or query call.
// AuthorKind is accepted on the wire and is not an authorization input.
type Request struct {
	Op              Op                  `json:"-"`
	Protocol        int                 `json:"protocol"`
	SchemaVersion   string              `json:"schemaVersion,omitempty"`
	CorrelationID   string              `json:"correlationId,omitempty"`
	CommandID       string              `json:"commandId,omitempty"`
	ExpectedVersion *int64              `json:"expectedVersion,omitempty"`
	SessionID       string              `json:"sessionId,omitempty"`
	Kind            string              `json:"kind,omitempty"`
	Snapshot        *review.SnapshotRef `json:"snapshot,omitempty"`
	GraphVersion    *int64              `json:"graphVersion,omitempty"`
	Payload         any                 `json:"payload,omitempty"`
	Cursor          string              `json:"cursor,omitempty"`
	Limit           int                 `json:"limit,omitempty"`
	AuthorKind      string              `json:"authorKind,omitempty"`
}

// PublicError is the error object returned instead of data.
type PublicError struct {
	Code            string `json:"code"`
	Retryable       bool   `json:"retryable"`
	SuggestedAction string `json:"suggestedAction"`
}

// Response is a health result, a data envelope, or a public error.
type Response struct {
	Protocol      int                 `json:"protocol"`
	SchemaVersion string              `json:"schemaVersion,omitempty"`
	CorrelationID string              `json:"correlationId,omitempty"`
	InstanceID    string              `json:"instanceId,omitempty"`
	Ready         bool                `json:"ready,omitempty"`
	Snapshot      *review.SnapshotRef `json:"snapshot,omitempty"`
	GraphVersion  *int64              `json:"graphVersion,omitempty"`
	Data          json.RawMessage     `json:"data,omitempty"`
	Error         *PublicError        `json:"error,omitempty"`
	StatusCode    int                 `json:"-"`
}

// Result is the value Services returns after the wire gate.
type Result struct {
	Data         any
	Snapshot     *review.SnapshotRef
	GraphVersion *int64
}

// Services receives a call only after auth, protocol, origin, size, and deadline checks.
// Actor is the credential principal. Request.AuthorKind is always empty.
type Services interface {
	Dispatch(ctx context.Context, actor engine.Actor, req Request) (Result, error)
}

// Commands is the engine method family used for commands, job status, and coverage.
// Actor parameters are the credential principal.
type Commands interface {
	CreateSession(ctx context.Context, cmd engine.CreateSessionCommand) (engine.Session, error)
	RequestAnalysis(ctx context.Context, cmd engine.RequestAnalysisCommand) (engine.JobRef, error)
	CancelJob(ctx context.Context, id engine.JobID) error
	ResumeJob(ctx context.Context, id engine.JobID) error
	RecordDecision(ctx context.Context, cmd engine.DecisionCommand, actor engine.Actor) (engine.CommandResult, error)
	ProposeDecision(ctx context.Context, cmd engine.DecisionCommand, actor engine.Actor) (engine.CommandResult, error)
	RecordVisit(ctx context.Context, cmd engine.VisitCommand, actor engine.Actor) (engine.CommandResult, error)
	RecordFeedback(ctx context.Context, cmd engine.FeedbackCommand, actor engine.Actor) (engine.CommandResult, error)
	UpdateSnapshot(ctx context.Context, cmd engine.UpdateSnapshotCommand) (engine.CommandResult, error)
	GetJob(ctx context.Context, id engine.JobID) (engine.Job, error)
	GetCoverage(ctx context.Context, id engine.SessionID) (engine.CoverageReport, error)
}

// SessionReader loads one aggregate for get_session and get_node.
type SessionReader interface {
	Load(ctx context.Context, id engine.SessionID) (engine.SessionAggregate, error)
}

// Views is the presentation method family for get_view and get_evidence.
type Views interface {
	GetView(ctx context.Context, query presentation.ViewQuery) (presentation.ReviewView, error)
	GetEvidence(ctx context.Context, session engine.SessionID, id review.EvidenceID) (presentation.EvidenceView, error)
}

// CreateSessionPayload binds a session to one snapshot identity.
type CreateSessionPayload struct {
	Snapshot review.SnapshotRef `json:"snapshot"`
}

// RequestAnalysisPayload names the analysis to enqueue.
type RequestAnalysisPayload struct {
	AnalysisID string `json:"analysisId"`
}

// JobPayload identifies one analysis job.
type JobPayload struct {
	JobID string `json:"jobId"`
}

// DecisionPayload is the body of record_decision and propose_decision.
type DecisionPayload struct {
	NodeID        review.NodeID          `json:"nodeId"`
	Status        string                 `json:"status"`
	Reason        string                 `json:"reason,omitempty"`
	Snapshot      review.SnapshotRef     `json:"snapshot"`
	ObligationIDs []review.RequirementID `json:"obligationIds,omitempty"`
}

// VisitPayload is the body of record_visit.
type VisitPayload struct {
	NodeID     review.NodeID      `json:"nodeId"`
	Lens       string             `json:"lens,omitempty"`
	Depth      string             `json:"depth,omitempty"`
	Kind       engine.VisitKind   `json:"kind,omitempty"`
	Projection string             `json:"projection,omitempty"`
	Snapshot   review.SnapshotRef `json:"snapshot"`
}

// FeedbackPayload is the body of record_feedback.
type FeedbackPayload struct {
	TargetID review.NodeID          `json:"targetId"`
	Verdict  engine.FeedbackVerdict `json:"verdict"`
	Comment  string                 `json:"comment,omitempty"`
	Snapshot review.SnapshotRef     `json:"snapshot"`
}

// UpdateSnapshotPayload replaces the session snapshot identity.
type UpdateSnapshotPayload struct {
	Snapshot review.SnapshotRef `json:"snapshot"`
}

// GetViewPayload selects a lens. Paging lives on the query envelope.
type GetViewPayload struct {
	Lens    string        `json:"lens"`
	FocusID review.NodeID `json:"focusId,omitempty"`
}

// GetNodePayload selects one node.
type GetNodePayload struct {
	NodeID review.NodeID `json:"nodeId"`
}

// GetEvidencePayload selects one evidence record.
type GetEvidencePayload struct {
	EvidenceID review.EvidenceID `json:"evidenceId"`
}

// Error is a client-side wire failure. The token is never part of the text.
type Error struct {
	Code            string
	SuggestedAction string
	err             error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	msg := e.Code
	if e.SuggestedAction != "" {
		msg += ": " + e.SuggestedAction
	}
	if e.err != nil {
		msg += ": " + e.err.Error()
	}
	return msg
}

func (e *Error) Unwrap() error { return e.err }

// healthBody matches the worker handshake document.
type healthBody struct {
	Protocol   int    `json:"protocol"`
	InstanceID string `json:"instanceId"`
	Ready      bool   `json:"ready"`
}

type wireEnvelope struct {
	Protocol        int                 `json:"protocol"`
	SchemaVersion   string              `json:"schemaVersion"`
	CorrelationID   string              `json:"correlationId"`
	CommandID       string              `json:"commandId,omitempty"`
	ExpectedVersion *int64              `json:"expectedVersion,omitempty"`
	SessionID       string              `json:"sessionId,omitempty"`
	Kind            string              `json:"kind"`
	Snapshot        *review.SnapshotRef `json:"snapshot,omitempty"`
	GraphVersion    *int64              `json:"graphVersion,omitempty"`
	Payload         json.RawMessage     `json:"payload,omitempty"`
	Cursor          string              `json:"cursor,omitempty"`
	Limit           int                 `json:"limit,omitempty"`
	AuthorKind      string              `json:"authorKind,omitempty"`
}

// AuthorGraphPayload is one inline chunk or a workspace-relative file.
// Path is repository-relative. The server checks it with git.ValidatePath.
type AuthorGraphPayload struct {
	WorkspaceRoot string `json:"workspaceRoot,omitempty"`
	Path          string `json:"path,omitempty"`
	TransferID    string `json:"transferId,omitempty"`
	Index         int    `json:"index"`
	Count         int    `json:"count"`
	Chunk         []byte `json:"chunk,omitempty"`
}

// AuthorGraphReceipt is the activation result. The graph body is not echoed.
type AuthorGraphReceipt struct {
	Activated bool   `json:"activated"`
	GraphID   string `json:"graphId,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
	Bytes     int    `json:"bytes,omitempty"`
}

// authorGraphRequest is the POST /v1/author-graph document.
type authorGraphRequest struct {
	Protocol      int                `json:"protocol"`
	SchemaVersion string             `json:"schemaVersion"`
	CorrelationID string             `json:"correlationId"`
	Payload       AuthorGraphPayload `json:"payload"`
}
