package localapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source/git"
)

// NewHandler serves the loopback wire. Auth, protocol, origin, size, and deadline
// are decided before Services is called.
func NewHandler(services Services, credentials Credentials) http.Handler {
	return &handler{services: services, credentials: credentials, graphs: newAuthorGraphs()}
}

type handler struct {
	services    Services
	credentials Credentials
	graphs      *authorGraphs
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !fromLoopback(r) {
		writeError(w, http.StatusForbidden, "", CodeLoopback, false, actionLoopback)
		return
	}
	actor, ok := h.actor(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "", CodeUnauthorized, false, actionCredential)
		return
	}
	if strings.TrimSpace(r.Header.Get("Origin")) != "" {
		writeError(w, http.StatusForbidden, "", CodeBrowserOrigin, false, actionOrigin)
		return
	}
	if err := r.Context().Err(); err != nil {
		writeError(w, http.StatusRequestTimeout, "", CodeDeadline, true, actionDeadline)
		return
	}
	switch {
	case r.URL.Path == "/v1/health" && r.Method == http.MethodGet:
		h.serveHealth(w)
	case r.URL.Path == "/v1/events":
		writeError(w, http.StatusNotFound, "", CodeUnsupported, false, actionUnsupported)
	case r.URL.Path == "/v1/commands" && r.Method == http.MethodPost:
		h.serveCall(w, r, actor, OpCommand)
	case r.URL.Path == "/v1/queries" && r.Method == http.MethodPost:
		h.serveCall(w, r, actor, OpQuery)
	case r.URL.Path == "/v1/author-graph" && r.Method == http.MethodPost:
		h.serveAuthorGraph(w, r)
	case r.URL.Path == "/v1/author-graph" && r.Method == http.MethodGet:
		h.serveActiveAuthorGraph(w, r)
	default:
		writeError(w, http.StatusNotFound, "", CodeUnsupported, false, actionUnsupported)
	}
}

func (h *handler) serveHealth(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(healthBody{
		Protocol:   ProtocolMajor,
		InstanceID: h.credentials.InstanceID,
		Ready:      h.services != nil,
	})
}

func (h *handler) serveCall(w http.ResponseWriter, r *http.Request, actor engine.Actor, op Op) {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.Contains(ct, "application/json") {
		writeError(w, http.StatusBadRequest, "", CodeInvalidInput, false, actionInvalid)
		return
	}
	if r.ContentLength > MaxBodyBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "", CodePayloadTooLarge, false, actionPayload)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, MaxBodyBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "", CodeInvalidInput, false, actionInvalid)
		return
	}
	if int64(len(body)) > MaxBodyBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "", CodePayloadTooLarge, false, actionPayload)
		return
	}
	env, err := decodeEnvelope(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "", CodeInvalidInput, false, actionInvalid)
		return
	}
	if env.Protocol != ProtocolMajor {
		writeError(w, http.StatusBadRequest, env.CorrelationID, CodeProtocolMismatch, false, actionUpgrade)
		return
	}
	major, err := schemaMajor(env.SchemaVersion)
	if err != nil {
		writeError(w, http.StatusBadRequest, env.CorrelationID, CodeInvalidInput, false, actionInvalid)
		return
	}
	if major != review.SupportedSchemaMajor {
		writeError(w, http.StatusBadRequest, env.CorrelationID, CodeUnsupportedSchema, false, actionUpgrade)
		return
	}
	dst, known := newPayload(op, env.Kind)
	if !known {
		writeError(w, http.StatusBadRequest, env.CorrelationID, CodeUnsupported, false, actionUnsupported)
		return
	}
	payload, err := decodeTyped(env.Payload, dst)
	if err != nil || validateCall(op, env, payload) != nil {
		writeError(w, http.StatusBadRequest, env.CorrelationID, CodeInvalidInput, false, actionInvalid)
		return
	}
	limit := 0
	if op == OpQuery {
		limit, err = pageLimit(env.Limit)
		if err != nil {
			writeError(w, http.StatusBadRequest, env.CorrelationID, CodePageLimit, false, actionPage)
			return
		}
	}
	if h.services == nil {
		writeError(w, http.StatusServiceUnavailable, env.CorrelationID, CodeUnsupported, true, actionUnsupported)
		return
	}
	snap := callSnapshot(env, payload)
	req := Request{
		Op:              op,
		Protocol:        env.Protocol,
		SchemaVersion:   env.SchemaVersion,
		CorrelationID:   env.CorrelationID,
		CommandID:       env.CommandID,
		ExpectedVersion: env.ExpectedVersion,
		SessionID:       env.SessionID,
		Kind:            env.Kind,
		Snapshot:        snap,
		GraphVersion:    env.GraphVersion,
		Payload:         payload,
		Cursor:          env.Cursor,
		Limit:           limit,
	}
	result, err := h.services.Dispatch(r.Context(), actor, req)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			writeError(w, http.StatusRequestTimeout, env.CorrelationID, CodeDeadline, true, actionDeadline)
			return
		}
		if status, code, retryable, action, ok := publicFailure(err); ok {
			writeError(w, status, env.CorrelationID, code, retryable, action)
			return
		}
		writeError(w, http.StatusBadRequest, env.CorrelationID, CodeInvalidInput, false, actionInvalid)
		return
	}
	if result.Snapshot != nil {
		snap = result.Snapshot
	}
	gv := env.GraphVersion
	if result.GraphVersion != nil {
		gv = result.GraphVersion
	}
	var data json.RawMessage
	if result.Data != nil {
		raw, err := json.Marshal(result.Data)
		if err != nil {
			writeError(w, http.StatusBadRequest, env.CorrelationID, CodeInvalidInput, false, actionInvalid)
			return
		}
		data = raw
	}
	writeJSON(w, http.StatusOK, Response{
		Protocol:      ProtocolMajor,
		SchemaVersion: SchemaVersion,
		CorrelationID: env.CorrelationID,
		Snapshot:      snap,
		GraphVersion:  gv,
		Data:          data,
	})
}

func (h *handler) actor(r *http.Request) (engine.Actor, bool) {
	const prefix = "Bearer "
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, prefix) {
		return engine.Actor{}, false
	}
	token := header[len(prefix):]
	switch {
	case matchToken(token, h.credentials.Human):
		return engine.Actor{Kind: review.AuthorHuman, ID: HumanActorID}, true
	case matchToken(token, h.credentials.Agent):
		return engine.Actor{Kind: review.AuthorAgent, ID: AgentActorID}, true
	default:
		return engine.Actor{}, false
	}
}

func matchToken(got, want string) bool {
	if want == "" || len(got) != len(want) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func fromLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func decodeEnvelope(body []byte) (wireEnvelope, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var env wireEnvelope
	if err := dec.Decode(&env); err != nil {
		return wireEnvelope{}, err
	}
	if dec.More() {
		return wireEnvelope{}, errors.New("trailing json")
	}
	return env, nil
}

func newPayload(op Op, kind string) (any, bool) {
	if op == OpCommand {
		switch CommandKind(kind) {
		case CommandCreateSession:
			return &CreateSessionPayload{}, true
		case CommandRequestAnalysis:
			return &RequestAnalysisPayload{}, true
		case CommandCancelJob, CommandResumeJob:
			return &JobPayload{}, true
		case CommandRecordDecision, CommandProposeDecision:
			return &DecisionPayload{}, true
		case CommandRecordVisit:
			return &VisitPayload{}, true
		case CommandRecordFeedback:
			return &FeedbackPayload{}, true
		case CommandUpdateSnapshot:
			return &UpdateSnapshotPayload{}, true
		default:
			return nil, false
		}
	}
	switch QueryKind(kind) {
	case QueryGetSession, QueryGetCoverage:
		return &struct{}{}, true
	case QueryGetJob:
		return &JobPayload{}, true
	case QueryGetView:
		return &GetViewPayload{}, true
	case QueryGetNode:
		return &GetNodePayload{}, true
	case QueryGetEvidence:
		return &GetEvidencePayload{}, true
	default:
		return nil, false
	}
}

func decodeTyped(raw json.RawMessage, dst any) (any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		raw = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("trailing payload")
	}
	return derefPayload(dst), nil
}

func derefPayload(dst any) any {
	switch p := dst.(type) {
	case *CreateSessionPayload:
		return *p
	case *RequestAnalysisPayload:
		return *p
	case *JobPayload:
		return *p
	case *DecisionPayload:
		return *p
	case *VisitPayload:
		return *p
	case *FeedbackPayload:
		return *p
	case *UpdateSnapshotPayload:
		return *p
	case *GetViewPayload:
		return *p
	case *GetNodePayload:
		return *p
	case *GetEvidencePayload:
		return *p
	case *struct{}:
		return struct{}{}
	default:
		return dst
	}
}

func validateCall(op Op, env wireEnvelope, payload any) error {
	if env.CorrelationID == "" {
		return errors.New("correlation")
	}
	if op == OpCommand {
		if env.CommandID == "" {
			return errors.New("command")
		}
		if CommandKind(env.Kind) != CommandCreateSession && (env.SessionID == "" || env.ExpectedVersion == nil) {
			return errors.New("session")
		}
	}
	if op == OpQuery && env.SessionID == "" {
		return errors.New("session")
	}
	switch p := payload.(type) {
	case CreateSessionPayload, UpdateSnapshotPayload:
		snap := snapshotOf(p)
		if snap.RepoID == "" || snap.BaseSHA == "" || snap.HeadSHA == "" {
			return errors.New("snapshot")
		}
	case RequestAnalysisPayload:
		if p.AnalysisID == "" {
			return errors.New("analysis")
		}
	case JobPayload:
		if p.JobID == "" {
			return errors.New("job")
		}
	case DecisionPayload:
		if p.NodeID == "" || p.Status == "" {
			return errors.New("decision")
		}
	case VisitPayload:
		if p.NodeID == "" {
			return errors.New("visit")
		}
	case FeedbackPayload:
		if p.TargetID == "" || p.Verdict == "" {
			return errors.New("feedback")
		}
	case GetViewPayload:
		if p.Lens == "" {
			return errors.New("lens")
		}
	case GetNodePayload:
		if p.NodeID == "" {
			return errors.New("node")
		}
	case GetEvidencePayload:
		if p.EvidenceID == "" {
			return errors.New("evidence")
		}
	}
	return nil
}

func snapshotOf(payload any) review.SnapshotRef {
	switch p := payload.(type) {
	case CreateSessionPayload:
		return p.Snapshot
	case UpdateSnapshotPayload:
		return p.Snapshot
	default:
		return review.SnapshotRef{}
	}
}

func callSnapshot(env wireEnvelope, payload any) *review.SnapshotRef {
	if env.Snapshot != nil {
		return env.Snapshot
	}
	switch p := payload.(type) {
	case CreateSessionPayload:
		snap := p.Snapshot
		return &snap
	case UpdateSnapshotPayload:
		snap := p.Snapshot
		return &snap
	case DecisionPayload:
		snap := p.Snapshot
		return &snap
	case VisitPayload:
		snap := p.Snapshot
		return &snap
	case FeedbackPayload:
		snap := p.Snapshot
		return &snap
	default:
		return nil
	}
}

func pageLimit(n int) (int, error) {
	if n == 0 {
		return DefaultPageSize, nil
	}
	if n < 1 || n > MaxPageSize {
		return 0, errors.New("page")
	}
	return n, nil
}

func schemaMajor(v string) (int, error) {
	head, _, _ := strings.Cut(v, ".")
	if head == "" {
		return 0, errors.New("schema")
	}
	for _, r := range head {
		if r < '0' || r > '9' {
			return 0, errors.New("schema")
		}
	}
	return strconv.Atoi(head)
}

func writeError(w http.ResponseWriter, status int, correlationID, code string, retryable bool, action string) {
	writeJSON(w, status, Response{
		Protocol:      ProtocolMajor,
		SchemaVersion: SchemaVersion,
		CorrelationID: correlationID,
		Error: &PublicError{
			Code:            code,
			Retryable:       retryable,
			SuggestedAction: action,
		},
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// Dispatcher maps a checked wire call onto one engine or presentation method.
// The same command id and payload returns the stored result and does not run again.
type Dispatcher struct {
	commands Commands
	sessions SessionReader
	views    Views

	mu  sync.Mutex
	log map[string]savedCommand
}

type savedCommand struct {
	hash   string
	result Result
}

// NewDispatcher binds the engine and presentation families the handler calls.
func NewDispatcher(commands Commands, sessions SessionReader, views Views) *Dispatcher {
	return &Dispatcher{
		commands: commands,
		sessions: sessions,
		views:    views,
		log:      map[string]savedCommand{},
	}
}

// Dispatch implements Services. Request.AuthorKind is ignored; actor is the credential.
func (d *Dispatcher) Dispatch(ctx context.Context, actor engine.Actor, req Request) (Result, error) {
	if d == nil || d.commands == nil {
		return Result{}, &Error{Code: CodeUnsupported, SuggestedAction: actionUnsupported}
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	switch req.Op {
	case OpCommand:
		return d.command(ctx, actor, req)
	case OpQuery:
		return d.query(ctx, req)
	default:
		return Result{}, &Error{Code: CodeUnsupported, SuggestedAction: actionUnsupported}
	}
}

func (d *Dispatcher) command(ctx context.Context, actor engine.Actor, req Request) (Result, error) {
	if req.CommandID == "" {
		return Result{}, invalidPayload()
	}
	hash, err := commandHash(req)
	if err != nil {
		return Result{}, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if prev, ok := d.log[req.CommandID]; ok {
		if prev.hash != hash {
			return Result{}, engine.ErrIdempotencyConflict
		}
		return cloneResult(prev.result), nil
	}
	if err := d.version(ctx, req); err != nil {
		return Result{}, err
	}
	result, err := d.apply(ctx, actor, req)
	if err != nil {
		return Result{}, err
	}
	stored := cloneResult(result)
	d.log[req.CommandID] = savedCommand{hash: hash, result: stored}
	return cloneResult(stored), nil
}

func (d *Dispatcher) version(ctx context.Context, req Request) error {
	if CommandKind(req.Kind) == CommandCreateSession {
		return nil
	}
	if d.sessions == nil {
		return errors.New("session reader is required")
	}
	if req.ExpectedVersion == nil {
		return invalidPayload()
	}
	agg, err := d.sessions.Load(ctx, engine.SessionID(req.SessionID))
	if err != nil {
		return err
	}
	if agg.State == "" {
		return presentation.ErrSessionNotFound
	}
	if int64(agg.Version) != *req.ExpectedVersion {
		return engine.ErrVersionConflict
	}
	return nil
}

func (d *Dispatcher) apply(ctx context.Context, actor engine.Actor, req Request) (Result, error) {
	switch CommandKind(req.Kind) {
	case CommandCreateSession:
		p, ok := req.Payload.(CreateSessionPayload)
		if !ok {
			return Result{}, invalidPayload()
		}
		sess, err := d.commands.CreateSession(ctx, engine.CreateSessionCommand{
			CommandID: req.CommandID,
			Snapshot:  p.Snapshot,
		})
		if err != nil {
			return Result{}, err
		}
		return d.committed(ctx, req, string(sess.ID), sess.Version, "")
	case CommandRequestAnalysis:
		p, ok := req.Payload.(RequestAnalysisPayload)
		if !ok {
			return Result{}, invalidPayload()
		}
		ref, err := d.commands.RequestAnalysis(ctx, engine.RequestAnalysisCommand{
			CommandID:  req.CommandID,
			SessionID:  engine.SessionID(req.SessionID),
			AnalysisID: p.AnalysisID,
		})
		if err != nil {
			return Result{}, err
		}
		return d.committed(ctx, req, req.SessionID, 0, string(ref.ID))
	case CommandCancelJob:
		p, ok := req.Payload.(JobPayload)
		if !ok {
			return Result{}, invalidPayload()
		}
		if err := d.commands.CancelJob(ctx, engine.JobID(p.JobID)); err != nil {
			return Result{}, err
		}
		return d.committed(ctx, req, req.SessionID, 0, p.JobID)
	case CommandResumeJob:
		p, ok := req.Payload.(JobPayload)
		if !ok {
			return Result{}, invalidPayload()
		}
		if err := d.commands.ResumeJob(ctx, engine.JobID(p.JobID)); err != nil {
			return Result{}, err
		}
		return d.committed(ctx, req, req.SessionID, 0, p.JobID)
	case CommandRecordDecision:
		p, ok := req.Payload.(DecisionPayload)
		if !ok {
			return Result{}, invalidPayload()
		}
		res, err := d.commands.RecordDecision(ctx, decisionCommand(req, p), actor)
		if err != nil {
			return Result{}, err
		}
		return d.committed(ctx, req, req.SessionID, res.Version, "")
	case CommandProposeDecision:
		p, ok := req.Payload.(DecisionPayload)
		if !ok {
			return Result{}, invalidPayload()
		}
		res, err := d.commands.ProposeDecision(ctx, decisionCommand(req, p), actor)
		if err != nil {
			return Result{}, err
		}
		return d.committed(ctx, req, req.SessionID, res.Version, "")
	case CommandRecordVisit:
		p, ok := req.Payload.(VisitPayload)
		if !ok {
			return Result{}, invalidPayload()
		}
		res, err := d.commands.RecordVisit(ctx, engine.VisitCommand{
			CommandID:       req.CommandID,
			SessionID:       engine.SessionID(req.SessionID),
			NodeID:          p.NodeID,
			Lens:            p.Lens,
			Depth:           p.Depth,
			Kind:            p.Kind,
			Projection:      p.Projection,
			ExpectedVersion: expectedVersion(req),
			Snapshot:        p.Snapshot,
		}, actor)
		if err != nil {
			return Result{}, err
		}
		return d.committed(ctx, req, req.SessionID, res.Version, "")
	case CommandRecordFeedback:
		p, ok := req.Payload.(FeedbackPayload)
		if !ok {
			return Result{}, invalidPayload()
		}
		res, err := d.commands.RecordFeedback(ctx, engine.FeedbackCommand{
			CommandID:       req.CommandID,
			SessionID:       engine.SessionID(req.SessionID),
			TargetID:        p.TargetID,
			Verdict:         p.Verdict,
			Comment:         p.Comment,
			ExpectedVersion: expectedVersion(req),
			Snapshot:        p.Snapshot,
		}, actor)
		if err != nil {
			return Result{}, err
		}
		return d.committed(ctx, req, req.SessionID, res.Version, "")
	case CommandUpdateSnapshot:
		p, ok := req.Payload.(UpdateSnapshotPayload)
		if !ok {
			return Result{}, invalidPayload()
		}
		res, err := d.commands.UpdateSnapshot(ctx, engine.UpdateSnapshotCommand{
			CommandID: req.CommandID,
			SessionID: engine.SessionID(req.SessionID),
			Snapshot:  p.Snapshot,
		})
		if err != nil {
			return Result{}, err
		}
		return d.committed(ctx, req, req.SessionID, res.Version, "")
	default:
		return Result{}, &Error{Code: CodeUnsupported, SuggestedAction: actionUnsupported}
	}
}

func (d *Dispatcher) committed(ctx context.Context, req Request, sessionID string, fallback engine.Version, jobID string) (Result, error) {
	ver := int64(fallback)
	var snap *review.SnapshotRef
	if d.sessions != nil && sessionID != "" {
		agg, err := d.sessions.Load(ctx, engine.SessionID(sessionID))
		if err != nil {
			return Result{}, err
		}
		if agg.State != "" {
			ver = int64(agg.Version)
			s := agg.Snapshot
			snap = &s
		}
	}
	if snap == nil {
		snap = payloadSnapshot(req.Payload)
	}
	gv := ver
	return Result{
		Data: commandBody{
			CommandID:     req.CommandID,
			CorrelationID: req.CorrelationID,
			SessionID:     sessionID,
			Version:       ver,
			JobID:         jobID,
		},
		Snapshot:     snap,
		GraphVersion: &gv,
	}, nil
}

func (d *Dispatcher) query(ctx context.Context, req Request) (Result, error) {
	switch QueryKind(req.Kind) {
	case QueryGetSession:
		return d.getSession(ctx, req)
	case QueryGetJob:
		p, ok := req.Payload.(JobPayload)
		if !ok {
			return Result{}, invalidPayload()
		}
		return d.getJob(ctx, req, p)
	case QueryGetView:
		p, ok := req.Payload.(GetViewPayload)
		if !ok {
			return Result{}, invalidPayload()
		}
		return d.getView(ctx, req, p)
	case QueryGetNode:
		p, ok := req.Payload.(GetNodePayload)
		if !ok {
			return Result{}, invalidPayload()
		}
		return d.getNode(ctx, req, p)
	case QueryGetEvidence:
		p, ok := req.Payload.(GetEvidencePayload)
		if !ok {
			return Result{}, invalidPayload()
		}
		return d.getEvidence(ctx, req, p)
	case QueryGetCoverage:
		return d.getCoverage(ctx, req)
	default:
		return Result{}, &Error{Code: CodeUnsupported, SuggestedAction: actionUnsupported}
	}
}

func (d *Dispatcher) getSession(ctx context.Context, req Request) (Result, error) {
	agg, err := d.loadSession(ctx, req.SessionID)
	if err != nil {
		return Result{}, err
	}
	return sessionResult(agg, sessionData(agg)), nil
}

func (d *Dispatcher) getNode(ctx context.Context, req Request, p GetNodePayload) (Result, error) {
	agg, err := d.loadSession(ctx, req.SessionID)
	if err != nil {
		return Result{}, err
	}
	for _, node := range agg.Graph.Nodes {
		if node.ID == p.NodeID {
			return sessionResult(agg, node), nil
		}
	}
	return Result{}, &Error{Code: CodeInvalidInput, SuggestedAction: actionNotFound, err: errors.New("node not found")}
}

func (d *Dispatcher) getJob(ctx context.Context, req Request, p JobPayload) (Result, error) {
	job, err := d.commands.GetJob(ctx, engine.JobID(p.JobID))
	if err != nil {
		return Result{}, err
	}
	if string(job.SessionID) != req.SessionID {
		return Result{}, engine.ErrJobNotFound
	}
	return Result{Data: jobBody{
		JobID:      string(job.ID),
		SessionID:  string(job.SessionID),
		AnalysisID: job.AnalysisID,
		State:      string(job.State),
	}}, nil
}

func (d *Dispatcher) getView(ctx context.Context, req Request, p GetViewPayload) (Result, error) {
	if d.views == nil {
		return Result{}, errors.New("presentation is required")
	}
	view, err := d.views.GetView(ctx, presentation.ViewQuery{
		SessionID: engine.SessionID(req.SessionID),
		Lens:      p.Lens,
		FocusID:   p.FocusID,
		Cursor:    req.Cursor,
		Limit:     req.Limit,
	})
	if err != nil {
		return Result{}, err
	}
	return sessionResult(engine.SessionAggregate{
		Version:  view.GraphVersion,
		Snapshot: view.Snapshot,
	}, viewData(view)), nil
}

func (d *Dispatcher) getEvidence(ctx context.Context, req Request, p GetEvidencePayload) (Result, error) {
	if d.views == nil {
		return Result{}, errors.New("presentation is required")
	}
	ev, err := d.views.GetEvidence(ctx, engine.SessionID(req.SessionID), p.EvidenceID)
	if err != nil {
		return Result{}, err
	}
	return Result{Data: evidenceData(ev)}, nil
}

func (d *Dispatcher) getCoverage(ctx context.Context, req Request) (Result, error) {
	report, err := d.commands.GetCoverage(ctx, engine.SessionID(req.SessionID))
	if err != nil {
		return Result{}, err
	}
	snap := report.Snapshot
	return Result{
		Data: coverageBody{
			StrictCoverageLabel: report.StrictCoverageLabel,
			Denominator:         report.Denominator,
			ReadinessOK:         report.ReadinessOK,
			VisitedDistinct:     report.VisitedDistinct,
		},
		Snapshot: &snap,
	}, nil
}

func (d *Dispatcher) loadSession(ctx context.Context, id string) (engine.SessionAggregate, error) {
	if d.sessions == nil {
		return engine.SessionAggregate{}, errors.New("session reader is required")
	}
	agg, err := d.sessions.Load(ctx, engine.SessionID(id))
	if err != nil {
		return engine.SessionAggregate{}, err
	}
	if agg.State == "" {
		return engine.SessionAggregate{}, presentation.ErrSessionNotFound
	}
	return agg, nil
}

func decisionCommand(req Request, p DecisionPayload) engine.DecisionCommand {
	return engine.DecisionCommand{
		CommandID:       req.CommandID,
		SessionID:       engine.SessionID(req.SessionID),
		NodeID:          p.NodeID,
		Status:          p.Status,
		Reason:          p.Reason,
		ExpectedVersion: expectedVersion(req),
		Snapshot:        p.Snapshot,
		ObligationIDs:   p.ObligationIDs,
	}
}

func expectedVersion(req Request) engine.Version {
	if req.ExpectedVersion == nil {
		return 0
	}
	return engine.Version(*req.ExpectedVersion)
}

func sessionResult(agg engine.SessionAggregate, data any) Result {
	snap := agg.Snapshot
	gv := int64(agg.Version)
	return Result{Data: data, Snapshot: &snap, GraphVersion: &gv}
}

func commandHash(req Request) (string, error) {
	raw, err := json.Marshal(struct {
		Kind    string `json:"kind"`
		Session string `json:"sessionId"`
		Payload any    `json:"payload"`
	}{Kind: req.Kind, Session: req.SessionID, Payload: req.Payload})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func cloneResult(in Result) Result {
	out := in
	if in.Snapshot != nil {
		s := *in.Snapshot
		out.Snapshot = &s
	}
	if in.GraphVersion != nil {
		v := *in.GraphVersion
		out.GraphVersion = &v
	}
	return out
}

func payloadSnapshot(payload any) *review.SnapshotRef {
	switch p := payload.(type) {
	case CreateSessionPayload:
		s := p.Snapshot
		return &s
	case UpdateSnapshotPayload:
		s := p.Snapshot
		return &s
	case DecisionPayload:
		s := p.Snapshot
		return &s
	case VisitPayload:
		s := p.Snapshot
		return &s
	case FeedbackPayload:
		s := p.Snapshot
		return &s
	default:
		return nil
	}
}

func invalidPayload() error {
	return &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid, err: errors.New("payload")}
}

func publicFailure(err error) (status int, code string, retryable bool, action string, ok bool) {
	switch {
	case errors.Is(err, engine.ErrVersionConflict):
		return http.StatusConflict, CodeVersionConflict, false, actionVersion, true
	case errors.Is(err, engine.ErrIdempotencyConflict):
		return http.StatusConflict, CodeIdempotencyConflict, false, actionIdempotency, true
	case errors.Is(err, engine.ErrHumanActorRequired):
		return http.StatusForbidden, CodeHumanActorRequired, false, actionHuman, true
	case errors.Is(err, engine.ErrAgentActorRequired):
		return http.StatusForbidden, CodeAgentActorRequired, false, actionAgent, true
	case errors.Is(err, engine.ErrNoValidCheckpoint):
		return http.StatusConflict, CodeNoValidCheckpoint, false, actionCheckpoint, true
	case errors.Is(err, engine.ErrJobNotFound):
		return http.StatusNotFound, CodeJobNotFound, false, actionJob, true
	case errors.Is(err, engine.ErrStaleSnapshot):
		return http.StatusConflict, CodeStaleSnapshot, false, actionVersion, true
	case errors.Is(err, engine.ErrRationaleRequired):
		return http.StatusBadRequest, CodeRationaleRequired, false, actionInvalid, true
	case errors.Is(err, presentation.ErrEvidenceNotFound):
		return http.StatusNotFound, CodeEvidenceNotFound, false, actionEvidence, true
	case errors.Is(err, presentation.ErrSessionNotFound):
		return http.StatusNotFound, CodeSessionNotFound, false, actionNotFound, true
	case errors.Is(err, presentation.ErrInvalidCursor):
		return http.StatusBadRequest, CodeStaleCursor, false, actionCursor, true
	}
	var apiErr *Error
	if errors.As(err, &apiErr) && apiErr.Code != "" {
		action = apiErr.SuggestedAction
		if action == "" {
			action = actionInvalid
		}
		return errorStatus(apiErr.Code), apiErr.Code, false, action, true
	}
	return 0, "", false, "", false
}

func errorStatus(code string) int {
	switch code {
	case CodeVersionConflict, CodeIdempotencyConflict, CodeStaleSnapshot, CodeNoValidCheckpoint:
		return http.StatusConflict
	case CodeHumanActorRequired, CodeAgentActorRequired:
		return http.StatusForbidden
	case CodeJobNotFound, CodeSessionNotFound, CodeEvidenceNotFound:
		return http.StatusNotFound
	default:
		return http.StatusBadRequest
	}
}

type commandBody struct {
	CommandID     string `json:"commandId"`
	CorrelationID string `json:"correlationId"`
	SessionID     string `json:"sessionId,omitempty"`
	Version       int64  `json:"version"`
	JobID         string `json:"jobId,omitempty"`
}

type sessionBody struct {
	SessionID string             `json:"sessionId"`
	Version   int64              `json:"version"`
	State     string             `json:"state"`
	Snapshot  review.SnapshotRef `json:"snapshot"`
	Decisions []decisionBody     `json:"decisions"`
	Feedback  []feedbackBody     `json:"feedback"`
	Visits    int                `json:"visits"`
}

type decisionBody struct {
	NodeID    string             `json:"nodeId"`
	Status    string             `json:"status"`
	ActorKind string             `json:"actorKind"`
	ActorID   string             `json:"actorId"`
	Reason    string             `json:"reason,omitempty"`
	Snapshot  review.SnapshotRef `json:"snapshot"`
}

type feedbackBody struct {
	TargetID  string             `json:"targetId"`
	Verdict   string             `json:"verdict"`
	Comment   string             `json:"comment,omitempty"`
	ActorKind string             `json:"actorKind"`
	ActorID   string             `json:"actorId"`
	Snapshot  review.SnapshotRef `json:"snapshot"`
}

type jobBody struct {
	JobID      string `json:"jobId"`
	SessionID  string `json:"sessionId"`
	AnalysisID string `json:"analysisId"`
	State      string `json:"state"`
}

type viewBody struct {
	SessionID      string             `json:"sessionId"`
	GraphVersion   int64              `json:"graphVersion"`
	Lens           string             `json:"lens"`
	Snapshot       review.SnapshotRef `json:"snapshot"`
	AllowedActions []string           `json:"allowedActions"`
	Entries        []viewEntryBody    `json:"entries"`
}

type viewEntryBody struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Title      string `json:"title"`
	Provenance string `json:"provenance"`
}

type evidenceBody struct {
	ID      string    `json:"id"`
	Before  *sideBody `json:"before,omitempty"`
	After   *sideBody `json:"after,omitempty"`
	Diff    string    `json:"diff,omitempty"`
	Outcome string    `json:"outcome"`
}

type sideBody struct {
	Side        string `json:"side"`
	Path        string `json:"path"`
	ContentHash string `json:"contentHash"`
	Text        string `json:"text"`
}

type coverageBody struct {
	StrictCoverageLabel string `json:"strictCoverageLabel"`
	Denominator         int    `json:"denominator"`
	ReadinessOK         bool   `json:"readinessOk"`
	VisitedDistinct     int    `json:"visitedDistinct"`
}

func sessionData(agg engine.SessionAggregate) sessionBody {
	body := sessionBody{
		SessionID: string(agg.ID),
		Version:   int64(agg.Version),
		State:     string(agg.State),
		Snapshot:  agg.Snapshot,
		Decisions: make([]decisionBody, 0, len(agg.Decisions)),
		Feedback:  make([]feedbackBody, 0, len(agg.Feedback)),
		Visits:    len(agg.Visits),
	}
	for _, d := range agg.Decisions {
		body.Decisions = append(body.Decisions, decisionBody{
			NodeID:    string(d.NodeID),
			Status:    d.Status,
			ActorKind: string(d.Actor.Kind),
			ActorID:   d.Actor.ID,
			Reason:    d.Reason,
			Snapshot:  d.Snapshot,
		})
	}
	for _, f := range agg.Feedback {
		body.Feedback = append(body.Feedback, feedbackBody{
			TargetID:  string(f.TargetID),
			Verdict:   string(f.Verdict),
			Comment:   f.Comment,
			ActorKind: string(f.Actor.Kind),
			ActorID:   f.Actor.ID,
			Snapshot:  f.Snapshot,
		})
	}
	return body
}

func viewData(view presentation.ReviewView) viewBody {
	actions := view.AllowedActions
	if actions == nil {
		actions = []string{}
	}
	entries := make([]viewEntryBody, 0, len(view.Entries))
	for _, e := range view.Entries {
		entries = append(entries, viewEntryBody{
			ID:         string(e.Node.ID),
			Type:       string(e.Node.Type),
			Title:      e.Node.Title,
			Provenance: string(e.Provenance),
		})
	}
	return viewBody{
		SessionID:      string(view.SessionID),
		GraphVersion:   int64(view.GraphVersion),
		Lens:           view.Lens,
		Snapshot:       view.Snapshot,
		AllowedActions: actions,
		Entries:        entries,
	}
}

func evidenceData(ev presentation.EvidenceView) evidenceBody {
	body := evidenceBody{
		ID:      string(ev.ID),
		Diff:    ev.Diff,
		Outcome: string(ev.Outcome),
	}
	if ev.Before != nil {
		body.Before = &sideBody{Side: string(ev.Before.Side), Path: ev.Before.Path, ContentHash: ev.Before.ContentHash, Text: ev.Before.Text}
	}
	if ev.After != nil {
		body.After = &sideBody{Side: string(ev.After.Side), Path: ev.After.Path, ContentHash: ev.After.ContentHash, Text: ev.After.Text}
	}
	return body
}

const (
	maxAuthorGraphBytes  int64 = 8 << 20
	maxAuthorGraphChunks       = 64
)

var errAuthorGraphTooLarge = errors.New("author graph too large")

type activatedGraph struct {
	graph review.Graph
	sum   string
	bytes int
}

type graphTransfer struct {
	count int
	parts map[int][]byte
}

type authorGraphs struct {
	mu        sync.Mutex
	active    *activatedGraph
	transfers map[string]*graphTransfer
}

func newAuthorGraphs() *authorGraphs {
	return &authorGraphs{transfers: map[string]*graphTransfer{}}
}

func (h *handler) serveActiveAuthorGraph(w http.ResponseWriter, r *http.Request) {
	if h.graphs == nil {
		writeError(w, http.StatusServiceUnavailable, "", CodeUnsupported, true, actionUnsupported)
		return
	}
	writeAuthorReceipt(w, "", h.graphs.current())
}

func (h *handler) serveAuthorGraph(w http.ResponseWriter, r *http.Request) {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.Contains(ct, "application/json") {
		writeError(w, http.StatusBadRequest, "", CodeInvalidInput, false, actionInvalid)
		return
	}
	if r.ContentLength > MaxBodyBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "", CodePayloadTooLarge, false, actionPayload)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, MaxBodyBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "", CodeInvalidInput, false, actionInvalid)
		return
	}
	if int64(len(body)) > MaxBodyBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "", CodePayloadTooLarge, false, actionPayload)
		return
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var env authorGraphRequest
	if err := dec.Decode(&env); err != nil || dec.More() {
		writeError(w, http.StatusBadRequest, "", CodeInvalidInput, false, actionInvalid)
		return
	}
	if env.Protocol != ProtocolMajor {
		writeError(w, http.StatusBadRequest, env.CorrelationID, CodeProtocolMismatch, false, actionUpgrade)
		return
	}
	major, err := schemaMajor(env.SchemaVersion)
	if err != nil {
		writeError(w, http.StatusBadRequest, env.CorrelationID, CodeInvalidInput, false, actionInvalid)
		return
	}
	if major != review.SupportedSchemaMajor {
		writeError(w, http.StatusBadRequest, env.CorrelationID, CodeUnsupportedSchema, false, actionUpgrade)
		return
	}
	if env.CorrelationID == "" {
		writeError(w, http.StatusBadRequest, "", CodeInvalidInput, false, actionInvalid)
		return
	}
	if h.graphs == nil {
		writeError(w, http.StatusServiceUnavailable, env.CorrelationID, CodeUnsupported, true, actionUnsupported)
		return
	}
	receipt, err := h.graphs.accept(r.Context(), env.Payload)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			writeError(w, http.StatusRequestTimeout, env.CorrelationID, CodeDeadline, true, actionDeadline)
			return
		}
		if errors.Is(err, errAuthorGraphTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, env.CorrelationID, CodePayloadTooLarge, false, actionPayload)
			return
		}
		writeError(w, http.StatusBadRequest, env.CorrelationID, CodeInvalidInput, false, actionInvalid)
		return
	}
	writeAuthorReceipt(w, env.CorrelationID, receipt)
}

func writeAuthorReceipt(w http.ResponseWriter, correlationID string, receipt AuthorGraphReceipt) {
	raw, err := json.Marshal(receipt)
	if err != nil {
		writeError(w, http.StatusBadRequest, correlationID, CodeInvalidInput, false, actionInvalid)
		return
	}
	writeJSON(w, http.StatusOK, Response{
		Protocol:      ProtocolMajor,
		SchemaVersion: SchemaVersion,
		CorrelationID: correlationID,
		Data:          raw,
	})
}

func (s *authorGraphs) current() AuthorGraphReceipt {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.receiptLocked()
}

func (s *authorGraphs) accept(ctx context.Context, p AuthorGraphPayload) (AuthorGraphReceipt, error) {
	if err := ctx.Err(); err != nil {
		return AuthorGraphReceipt{}, err
	}
	if p.Path != "" {
		raw, err := readAuthorGraphFile(p.WorkspaceRoot, p.Path)
		if err != nil {
			return AuthorGraphReceipt{}, err
		}
		if err := ctx.Err(); err != nil {
			return AuthorGraphReceipt{}, err
		}
		return s.activate(raw)
	}
	if p.Count <= 1 {
		return s.activate(p.Chunk)
	}
	return s.addChunk(p.TransferID, p.Index, p.Count, p.Chunk)
}

func (s *authorGraphs) activate(raw []byte) (AuthorGraphReceipt, error) {
	if int64(len(raw)) > maxAuthorGraphBytes {
		return AuthorGraphReceipt{}, errAuthorGraphTooLarge
	}
	g, err := parseAuthorGraph(raw)
	if err != nil {
		return AuthorGraphReceipt{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setActiveLocked(raw, g), nil
}

func (s *authorGraphs) addChunk(id string, index, count int, part []byte) (AuthorGraphReceipt, error) {
	if id == "" || count < 2 || count > maxAuthorGraphChunks || index < 0 || index >= count {
		return AuthorGraphReceipt{}, errors.New("author graph chunk")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tr, ok := s.transfers[id]
	if !ok {
		tr = &graphTransfer{count: count, parts: map[int][]byte{}}
		s.transfers[id] = tr
	}
	if tr.count != count {
		delete(s.transfers, id)
		return AuthorGraphReceipt{}, errors.New("author graph chunk")
	}
	if prev, exists := tr.parts[index]; exists && !bytes.Equal(prev, part) {
		delete(s.transfers, id)
		return AuthorGraphReceipt{}, errors.New("author graph chunk")
	}
	tr.parts[index] = append([]byte(nil), part...)
	if len(tr.parts) < count {
		return AuthorGraphReceipt{}, nil
	}
	var buf bytes.Buffer
	var total int
	for i := 0; i < count; i++ {
		total += len(tr.parts[i])
		if int64(total) > maxAuthorGraphBytes {
			delete(s.transfers, id)
			return AuthorGraphReceipt{}, errAuthorGraphTooLarge
		}
	}
	for i := 0; i < count; i++ {
		buf.Write(tr.parts[i])
	}
	delete(s.transfers, id)
	g, err := parseAuthorGraph(buf.Bytes())
	if err != nil {
		return AuthorGraphReceipt{}, err
	}
	return s.setActiveLocked(buf.Bytes(), g), nil
}

func (s *authorGraphs) setActiveLocked(raw []byte, g review.Graph) AuthorGraphReceipt {
	sum := sha256.Sum256(raw)
	s.active = &activatedGraph{
		graph: g,
		sum:   hex.EncodeToString(sum[:]),
		bytes: len(raw),
	}
	return s.receiptLocked()
}

func (s *authorGraphs) receiptLocked() AuthorGraphReceipt {
	if s.active == nil {
		return AuthorGraphReceipt{}
	}
	return AuthorGraphReceipt{
		Activated: true,
		GraphID:   string(s.active.graph.GraphID),
		SHA256:    s.active.sum,
		Bytes:     s.active.bytes,
	}
}

func readAuthorGraphFile(root, rel string) ([]byte, error) {
	if strings.TrimSpace(root) == "" || strings.TrimSpace(rel) == "" {
		return nil, errors.New("author graph path")
	}
	if err := git.ValidatePath(root, rel); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(filepath.Join(abs, filepath.FromSlash(rel)))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxAuthorGraphBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > maxAuthorGraphBytes {
		return nil, errAuthorGraphTooLarge
	}
	return raw, nil
}

func parseAuthorGraph(raw []byte) (review.Graph, error) {
	var g review.Graph
	if err := json.Unmarshal(raw, &g); err != nil {
		return review.Graph{}, err
	}
	major, err := schemaMajor(g.SchemaVersion)
	if err != nil || major != review.SupportedSchemaMajor {
		return review.Graph{}, errors.New("author graph schema")
	}
	if diags := review.ValidateStructure(g); len(diags) != 0 {
		return review.Graph{}, errors.New(diags[0].Code)
	}
	return g, nil
}
