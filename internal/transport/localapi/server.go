package localapi

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

// NewHandler serves the loopback wire. Auth, protocol, origin, size, and deadline
// are decided before Services is called.
func NewHandler(services Services, credentials Credentials) http.Handler {
	return &handler{services: services, credentials: credentials}
}

type handler struct {
	services    Services
	credentials Credentials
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
