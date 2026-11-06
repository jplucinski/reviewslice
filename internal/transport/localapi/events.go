package localapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
)

const (
	// EventResyncRequired is the event a reader receives when the retained
	// buffer does not cover lastVersion. The resume point is SessionVersion.
	EventResyncRequired = "resync-required"
	// CodeWriterHeld means another owner already holds the single session writer.
	CodeWriterHeld = "WRITER_HELD"
)

// ErrWriterHeld means the session writer is already held by someone else.
var ErrWriterHeld = errors.New("WRITER_HELD")

// EventsAPI is the consumer port for GET /v1/events.
// lastVersion is the session version the caller has already applied.
type EventsAPI interface {
	Events(ctx context.Context, lastVersion int64) (EventBatch, error)
}

// Event is one versioned session change retained for reconnect.
type Event struct {
	Version        int64  `json:"version"`
	SessionID      string `json:"sessionId,omitempty"`
	SessionVersion int64  `json:"sessionVersion"`
	Kind           string `json:"kind"`
	AuthorKind     string `json:"authorKind,omitempty"`
	ActorID        string `json:"actorId,omitempty"`
	NodeID         string `json:"nodeId,omitempty"`
	Status         string `json:"status,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

// Subscriber is the durable cursor of one channel.
// Restart restores these cursors. It does not restore the dropped buffer.
type Subscriber struct {
	Channel     string `json:"channel"`
	LastVersion int64  `json:"lastVersion"`
}

// EventBatch is a contiguous suffix of the retained buffer, or a resync marker.
type EventBatch struct {
	Protocol       int     `json:"protocol,omitempty"`
	SchemaVersion  string  `json:"schemaVersion,omitempty"`
	SessionVersion int64   `json:"sessionVersion"`
	Events         []Event `json:"events"`
	ResyncRequired bool    `json:"resyncRequired"`
}

// EventLog is a bounded in-memory session-version buffer.
// Publish does not wait on readers. A reader that falls outside the retained
// range is told to resync the view. Restart keeps only the session version.
type EventLog struct {
	mu             sync.Mutex
	capacity       int
	items          []Event
	start          int
	count          int
	sessionVersion int64
	subs           map[string]int64
	writer         string
}

// NewEventLog returns a buffer that retains at most capacity events.
func NewEventLog(capacity int) (*EventLog, error) {
	if capacity < 1 {
		return nil, &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	return &EventLog{
		capacity: capacity,
		items:    make([]Event, capacity),
		subs:     map[string]int64{},
	}, nil
}

// Publish appends one committed session version.
// SessionVersion must be greater than the version already retained or restored.
func (l *EventLog) Publish(ctx context.Context, event Event) (Event, error) {
	if err := ctx.Err(); err != nil {
		return Event{}, err
	}
	if l == nil {
		return Event{}, &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	event.SessionID = strings.TrimSpace(event.SessionID)
	event.Kind = strings.TrimSpace(event.Kind)
	if event.SessionID == "" || event.Kind == "" || event.Kind == EventResyncRequired || event.SessionVersion <= 0 {
		return Event{}, &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sessionVersion > 0 && event.SessionVersion <= l.sessionVersion {
		return Event{}, &Error{Code: CodeVersionConflict, SuggestedAction: actionVersion}
	}
	event.Version = event.SessionVersion
	if l.count == l.capacity {
		l.start = (l.start + 1) % l.capacity
		l.count--
	}
	l.items[(l.start+l.count)%l.capacity] = event
	l.count++
	l.sessionVersion = event.SessionVersion
	return event, nil
}

// Restore records the durable session version after a restart.
// The new log has no subscribers and no retained events.
func (l *EventLog) Restore(ctx context.Context, sessionVersion int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if l == nil || sessionVersion < 0 {
		return &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.count != 0 || l.sessionVersion != 0 {
		return &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	l.sessionVersion = sessionVersion
	return nil
}

// ClaimWriter takes the single writer for owner.
// The same owner may claim again. Queries and reads do not need the claim.
func (l *EventLog) ClaimWriter(ctx context.Context, owner string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	owner = strings.TrimSpace(owner)
	if l == nil || owner == "" {
		return &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.writer != "" && l.writer != owner {
		return ErrWriterHeld
	}
	l.writer = owner
	return nil
}

// ReleaseWriter drops the claim when owner holds it.
func (l *EventLog) ReleaseWriter(ctx context.Context, owner string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	owner = strings.TrimSpace(owner)
	if l == nil || owner == "" {
		return &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.writer != owner {
		return ErrWriterHeld
	}
	l.writer = ""
	return nil
}

// Writer reports the current owner. An empty owner means the log is free.
func (l *EventLog) Writer(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if l == nil {
		return "", &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.writer, nil
}

// Follow records the version a channel has applied.
func (l *EventLog) Follow(ctx context.Context, channel string, lastVersion int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	channel = strings.TrimSpace(channel)
	if l == nil || !knownChannel(channel) || lastVersion < 0 {
		return &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.subs[channel] = lastVersion
	return nil
}

// Subscribers returns the cursors retained for restart.
func (l *EventLog) Subscribers(ctx context.Context) ([]Subscriber, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if l == nil {
		return nil, &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return subscriberSnapshot(l.subs), nil
}

// RestoreSubscribers loads cursors into a log that has no retained events.
func (l *EventLog) RestoreSubscribers(ctx context.Context, subs []Subscriber) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if l == nil {
		return &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	next := make(map[string]int64, len(subs))
	for _, sub := range subs {
		channel := strings.TrimSpace(sub.Channel)
		if !knownChannel(channel) || sub.LastVersion < 0 {
			return &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
		}
		if _, ok := next[channel]; ok {
			return &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
		}
		next[channel] = sub.LastVersion
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.count != 0 || len(l.subs) != 0 {
		return &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	l.subs = next
	return nil
}

func knownChannel(channel string) bool {
	return channel == "tui" || channel == "agent"
}

func subscriberSnapshot(subs map[string]int64) []Subscriber {
	out := make([]Subscriber, 0, len(subs))
	for _, channel := range []string{"tui", "agent"} {
		version, ok := subs[channel]
		if !ok {
			continue
		}
		out = append(out, Subscriber{Channel: channel, LastVersion: version})
	}
	return out
}

// Read returns events with a session version above lastVersion.
// A gap, an empty log after a newer durable version, or a cursor past the
// buffer yields one resync-required event and the current session version.
func (l *EventLog) Read(ctx context.Context, lastVersion int64) (EventBatch, error) {
	if err := ctx.Err(); err != nil {
		return EventBatch{}, err
	}
	if l == nil || lastVersion < 0 {
		return EventBatch{}, &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	batch := EventBatch{SessionVersion: l.sessionVersion, Events: []Event{}}
	if l.count == 0 {
		if lastVersion != l.sessionVersion {
			return l.resync(), nil
		}
		return batch, nil
	}
	oldest := l.items[l.start].Version
	newest := l.items[(l.start+l.count-1)%l.capacity].Version
	if lastVersion > newest || lastVersion+1 < oldest {
		return l.resync(), nil
	}
	if lastVersion == newest {
		return batch, nil
	}
	expect := lastVersion + 1
	out := make([]Event, 0, l.count)
	for i := 0; i < l.count; i++ {
		ev := l.items[(l.start+i)%l.capacity]
		if ev.Version <= lastVersion {
			continue
		}
		if ev.Version != expect {
			return l.resync(), nil
		}
		out = append(out, ev)
		expect = ev.Version + 1
	}
	batch.Events = out
	return batch, nil
}

func (l *EventLog) resync() EventBatch {
	return EventBatch{
		SessionVersion: l.sessionVersion,
		ResyncRequired: true,
		Events: []Event{{
			Kind:           EventResyncRequired,
			SessionVersion: l.sessionVersion,
		}},
	}
}

// NewEventsHandler serves GET /v1/events from log and delegates every other
// route to the loopback handler.
func NewEventsHandler(services Services, credentials Credentials, log *EventLog) http.Handler {
	inner, ok := NewHandler(services, credentials).(*handler)
	if !ok || log == nil {
		return NewHandler(services, credentials)
	}
	return &eventsHandler{inner: inner, log: log}
}

type eventsHandler struct {
	inner *handler
	log   *EventLog
}

func (h *eventsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1/commands" && r.Method == http.MethodPost {
		h.serveCommand(w, r)
		return
	}
	if r.URL.Path != "/v1/events" {
		h.inner.ServeHTTP(w, r)
		return
	}
	if !fromLoopback(r) {
		writeError(w, http.StatusForbidden, "", CodeLoopback, false, actionLoopback)
		return
	}
	if _, ok := h.inner.actor(r); !ok {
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
	if r.Method != http.MethodGet {
		writeError(w, http.StatusNotFound, "", CodeUnsupported, false, actionUnsupported)
		return
	}
	lastVersion, err := parseLastVersion(r.URL.Query().Get("lastVersion"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "", CodeInvalidInput, false, actionInvalid)
		return
	}
	batch, err := h.log.Read(r.Context(), lastVersion)
	if err != nil {
		writeEventError(w, err)
		return
	}
	if actor, ok := h.inner.actor(r); ok {
		_ = h.log.Follow(r.Context(), channelFor(actor), appliedVersion(lastVersion, batch))
	}
	batch.Protocol = ProtocolMajor
	batch.SchemaVersion = SchemaVersion
	if batch.Events == nil {
		batch.Events = []Event{}
	}
	writeJSON(w, http.StatusOK, batch)
}

func parseLastVersion(raw string) (int64, error) {
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return 0, &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	return n, nil
}

func writeEventError(w http.ResponseWriter, err error) {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		writeError(w, http.StatusRequestTimeout, "", CodeDeadline, true, actionDeadline)
		return
	}
	var wire *Error
	if errors.As(err, &wire) && wire.Code != "" {
		writeError(w, http.StatusBadRequest, "", wire.Code, false, wire.SuggestedAction)
		return
	}
	writeError(w, http.StatusBadRequest, "", CodeInvalidInput, false, actionInvalid)
}

func (h *eventsHandler) serveCommand(w http.ResponseWriter, r *http.Request) {
	raw, err := bufferBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "", CodeInvalidInput, false, actionInvalid)
		return
	}
	if !fromLoopback(r) || strings.TrimSpace(r.Header.Get("Origin")) != "" {
		h.inner.ServeHTTP(w, r)
		return
	}
	if actor, ok := h.inner.actor(r); ok {
		owner, err := h.log.Writer(r.Context())
		if err != nil {
			writeEventError(w, err)
			return
		}
		if owner != "" && owner != actor.ID {
			writeError(w, http.StatusConflict, correlationOf(raw), CodeWriterHeld, true, "retry when the current writer releases the session")
			return
		}
	}
	cw := &statusWriter{ResponseWriter: w}
	h.inner.ServeHTTP(cw, r)
	if cw.code == http.StatusOK {
		h.publishCommitted(r, raw, cw.body.Bytes())
	}
}

func (h *eventsHandler) publishCommitted(r *http.Request, raw, response []byte) {
	actor, ok := h.inner.actor(r)
	if !ok {
		return
	}
	var env wireEnvelope
	if json.Unmarshal(raw, &env) != nil {
		return
	}
	kind := strings.TrimSpace(env.Kind)
	if kind == "" || kind == EventResyncRequired {
		return
	}
	var resp Response
	if json.Unmarshal(response, &resp) != nil || resp.Error != nil {
		return
	}
	var body commandBody
	if json.Unmarshal(resp.Data, &body) != nil || body.SessionID == "" || body.Version <= 0 {
		return
	}
	event := Event{
		SessionID:      body.SessionID,
		SessionVersion: body.Version,
		Kind:           kind,
		AuthorKind:     string(actor.Kind),
		ActorID:        actor.ID,
	}
	if kind == string(CommandRecordDecision) || kind == string(CommandProposeDecision) {
		var payload DecisionPayload
		if json.Unmarshal(env.Payload, &payload) == nil {
			event.NodeID = string(payload.NodeID)
			event.Status = payload.Status
			event.Reason = payload.Reason
		}
	}
	_, _ = h.log.Publish(r.Context(), event)
}

func bufferBody(r *http.Request) ([]byte, error) {
	if r.Body == nil {
		r.Body = io.NopCloser(bytes.NewReader(nil))
		return nil, nil
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, MaxBodyBytes+1))
	_ = r.Body.Close()
	if err != nil {
		return nil, err
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	return raw, nil
}

func correlationOf(raw []byte) string {
	var env wireEnvelope
	if json.Unmarshal(raw, &env) != nil {
		return ""
	}
	return env.CorrelationID
}

func channelFor(actor engine.Actor) string {
	if actor.Kind == review.AuthorHuman {
		return "tui"
	}
	return "agent"
}

func appliedVersion(lastVersion int64, batch EventBatch) int64 {
	if batch.ResyncRequired {
		return lastVersion
	}
	if n := len(batch.Events); n > 0 {
		return batch.Events[n-1].Version
	}
	return batch.SessionVersion
}

type statusWriter struct {
	http.ResponseWriter
	code int
	body bytes.Buffer
}

func (w *statusWriter) WriteHeader(code int) {
	if w.code != 0 {
		return
	}
	w.code = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.code == 0 {
		w.code = http.StatusOK
		w.ResponseWriter.WriteHeader(http.StatusOK)
	}
	w.body.Write(p)
	return w.ResponseWriter.Write(p)
}

// Events reads GET /v1/events?lastVersion=. A resync-required batch is not an error.
func (c *Client) Events(ctx context.Context, lastVersion int64) (EventBatch, error) {
	if c == nil {
		return EventBatch{}, &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	if err := ctx.Err(); err != nil {
		return EventBatch{}, err
	}
	if lastVersion < 0 {
		return EventBatch{}, &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	if c.endpoint.Protocol != ProtocolMajor {
		return EventBatch{}, &Error{Code: CodeProtocolMismatch, SuggestedAction: actionUpgrade}
	}
	if c.endpoint.Port <= 0 {
		return EventBatch{}, &Error{Code: CodeInvalidInput, SuggestedAction: actionLoopback}
	}
	query := url.Values{}
	query.Set("lastVersion", strconv.FormatInt(lastVersion, 10))
	endpoint := "http://127.0.0.1:" + strconv.Itoa(c.endpoint.Port) + "/v1/events?" + query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return EventBatch{}, scrubToken(c.endpoint.Token, err)
	}
	req.Close = true
	if c.endpoint.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.endpoint.Token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return EventBatch{}, scrubToken(c.endpoint.Token, err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		return EventBatch{}, &Error{Code: CodeUnsupported, SuggestedAction: "redirect refused", err: ErrRedirect}
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, MaxBodyBytes+1))
	if err != nil {
		return EventBatch{}, scrubToken(c.endpoint.Token, err)
	}
	var batch EventBatch
	if err := json.Unmarshal(raw, &batch); err != nil {
		return EventBatch{}, scrubToken(c.endpoint.Token, err)
	}
	if res.StatusCode != http.StatusOK {
		if batch.Events == nil {
			var failure Response
			if json.Unmarshal(raw, &failure) == nil && failure.Error != nil {
				return EventBatch{}, &Error{Code: failure.Error.Code, SuggestedAction: failure.Error.SuggestedAction}
			}
		}
		return EventBatch{}, &Error{Code: CodeUnsupported, SuggestedAction: actionUnsupported}
	}
	if batch.Protocol != ProtocolMajor {
		return EventBatch{}, &Error{Code: CodeProtocolMismatch, SuggestedAction: actionUpgrade}
	}
	if batch.Events == nil {
		batch.Events = []Event{}
	}
	return batch, nil
}

var _ EventsAPI = (*Client)(nil)
