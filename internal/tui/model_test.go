package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/transport/localapi"
	"github.com/jedrz/changegraph/internal/worker"
)

// q39 is the T36 paging fixture: behavior roots beh-1/beh-2, focus parent chg-1, next ev-1.
// Expected rows live here so the render check does not call presentation.GetView.

func q39Snapshot() review.SnapshotRef {
	return review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head"}
}

func q39Roots() presentation.ReviewView {
	return presentation.ReviewView{
		SessionID:    "sess-1",
		GraphVersion: 3,
		Snapshot:     q39Snapshot(),
		Lens:         "behavior",
		Roots: []presentation.ViewNodeRef{
			{ID: "beh-1", Type: review.NodeTypeBehavior, Title: "Retry policy"},
			{ID: "beh-2", Type: review.NodeTypeBehavior, Title: "Timeout"},
		},
		Entries: []presentation.ViewEntry{
			{
				Node:       presentation.ViewNodeRef{ID: "beh-1", Type: review.NodeTypeBehavior, Title: "Retry policy"},
				Assessment: review.ImpactAffected,
				Provenance: review.StatusInterpretation,
			},
			{
				Node:       presentation.ViewNodeRef{ID: "beh-2", Type: review.NodeTypeBehavior, Title: "Timeout"},
				Assessment: review.ImpactAffected,
				Provenance: review.StatusHypothesis,
			},
		},
		AllowedActions: []string{"record_decision", "record_visit", "record_feedback"},
	}
}

func q39Focus() presentation.ReviewView {
	parent := presentation.ViewNodeRef{ID: "chg-1", Type: review.NodeTypeChange, Title: "Payment change"}
	current := presentation.ViewNodeRef{ID: "beh-1", Type: review.NodeTypeBehavior, Title: "Retry policy"}
	base := q39Roots()
	base.Parent = &parent
	base.Current = &current
	base.Next = []presentation.ViewNodeRef{{ID: "ev-1", Type: review.NodeTypeEvidence, Title: "Test log"}}
	return base
}

func q39Page1() presentation.ReviewView {
	page := q39Roots()
	page.Entries = page.Entries[:1]
	page.HasMore = true
	page.NextCursor = "v3|behavior|1"
	return page
}

func q39Page2() presentation.ReviewView {
	page := q39Roots()
	page.Entries = page.Entries[1:]
	page.Roots = page.Roots[1:]
	return page
}

type fakeView struct {
	mu    sync.Mutex
	fn    func(context.Context, presentation.ViewQuery) (presentation.ReviewView, error)
	calls int
}

func (f *fakeView) GetView(ctx context.Context, query presentation.ViewQuery) (presentation.ReviewView, error) {
	f.mu.Lock()
	f.calls++
	fn := f.fn
	f.mu.Unlock()
	if fn == nil {
		return presentation.ReviewView{}, errors.New("no view")
	}
	return fn(ctx, query)
}

func (f *fakeView) Calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func q39Service() *fakeView {
	return &fakeView{fn: func(ctx context.Context, query presentation.ViewQuery) (presentation.ReviewView, error) {
		if err := ctx.Err(); err != nil {
			return presentation.ReviewView{}, err
		}
		if query.SessionID != "sess-1" {
			return presentation.ReviewView{}, errors.New("session mismatch")
		}
		if query.Lens == "behavior" && query.FocusID == "" && query.Cursor == "" {
			return q39Roots(), nil
		}
		if query.Lens == "behavior" && query.FocusID == "beh-1" {
			return q39Focus(), nil
		}
		return presentation.ReviewView{}, fmt.Errorf("unexpected query %+v", query)
	}}
}

func TestColumns(t *testing.T) {
	t.Run("positive", testColumnsPositive)
	t.Run("stale_result", testColumnsStaleResult)
	t.Run("stale_graph_version", testColumnsStaleGraphVersion)
	t.Run("unknown_provenance", testColumnsUnknownProvenance)
	t.Run("partial_page", testColumnsPartialPage)
	t.Run("view_error", testColumnsViewError)
	t.Run("session_mismatch", testColumnsSessionMismatch)
	t.Run("unavailable_action", testColumnsUnavailableAction)
	t.Run("resize_focus", testColumnsResizeFocus)
	t.Run("paste_is_text", testColumnsPasteIsText)
	t.Run("ctrl_c_quits", testColumnsCtrlCQuits)
	t.Run("cancel_fetch", testColumnsCancelFetch)
	t.Run("protocol_mismatch", testColumnsProtocolMismatch)
	t.Run("integration_worker", testColumnsIntegrationWorker)
}

func testColumnsPositive(t *testing.T) {
	client := q39Service()
	m := New(engine.SessionID("sess-1"), client)
	if cmd := m.Init(); cmd != nil {
		t.Fatal("Init issued I/O before a category was opened")
	}
	m = sized(t, m, 120, 32)
	_ = m.View()
	if client.Calls() != 0 {
		t.Fatalf("View called the client %d times", client.Calls())
	}
	body := content(m)
	requireContains(t, body, "categories", "goal", "behavior", "focus:categories")
	requireAbsent(t, body, "Retry policy")

	m, _ = update(t, m, press(tea.KeyDown))
	requireContains(t, content(m), "> behavior")
	if client.Calls() != 0 {
		t.Fatal("Down fetched a view")
	}

	m, cmd := update(t, m, press(tea.KeyEnter))
	m, extra := step(t, m, cmd)
	if extra != nil {
		t.Fatal("roots page requested another command")
	}
	if client.Calls() != 1 {
		t.Fatalf("calls = %d", client.Calls())
	}
	first := content(m)
	second := content(m)
	if first != second {
		t.Fatal("View changed without Update")
	}
	requireContains(t, first,
		"categories", "roots", "> Retry policy", "Timeout",
		"INTERPRETATION", "HYPOTHESIS", "affected",
		"focus:roots", "graph:3", "session:sess-1", "╔",
	)
	m, _ = update(t, m, press(tea.KeyUp))
	if client.Calls() != 1 {
		t.Fatal("focus movement fetched a view")
	}
	requireContains(t, content(m), "already at the top", "> Retry policy")

	m, cmd = update(t, m, press(tea.KeyRight))
	m, extra = step(t, m, cmd)
	if extra != nil {
		t.Fatal("focus view requested another command")
	}
	opened := content(m)
	requireContains(t, opened,
		"parent", "Payment change", "roots", "> Retry policy", "Timeout",
		"next", "> Test log", "focus:next", "graph:3",
	)

	m, _ = update(t, m, press(tea.KeyTab))
	requireContains(t, content(m), "focus:categories")
	requireContains(t, content(m), "Test log")
	m, _ = update(t, m, shiftTab())
	requireContains(t, content(m), "focus:next")

	m, cmd = update(t, m, press(tea.KeyLeft))
	if cmd != nil {
		t.Fatal("Back issued a command")
	}
	closed := content(m)
	requireContains(t, closed, "focus:roots", "> Retry policy", "Timeout")
	requireAbsent(t, closed, "Test log", "Payment change")
}

func testColumnsStaleResult(t *testing.T) {
	release := make(chan struct{})
	client := &fakeView{fn: func(_ context.Context, query presentation.ViewQuery) (presentation.ReviewView, error) {
		if query.Lens == "goal" {
			<-release
			return presentation.ReviewView{
				SessionID: "sess-1", GraphVersion: 9, Lens: "goal",
				Entries: []presentation.ViewEntry{{
					Node: presentation.ViewNodeRef{ID: "stale", Title: "Stale title"}, Provenance: review.StatusFact,
				}},
			}, nil
		}
		return presentation.ReviewView{
			SessionID: "sess-1", GraphVersion: 3, Lens: "behavior",
			Entries: []presentation.ViewEntry{{
				Node: presentation.ViewNodeRef{ID: "beh-2", Title: "Timeout"}, Provenance: review.StatusHypothesis,
			}},
		}, nil
	}}
	m := sized(t, New(engine.SessionID("sess-1"), client), 120, 32)
	m, cmd := update(t, m, press(tea.KeyEnter))
	if cmd == nil {
		t.Fatal("missing command")
	}
	done := make(chan tea.Msg, 1)
	first := cmd
	go func() { done <- first() }()

	m, _ = update(t, m, press(tea.KeyDown))
	m, cmd = update(t, m, press(tea.KeyEnter))
	m, _ = step(t, m, cmd)
	requireContains(t, content(m), "Timeout", "graph:3")

	close(release)
	select {
	case msg := <-done:
		m, extra := update(t, m, msg)
		if extra != nil {
			t.Fatal("stale result started a command")
		}
		_ = m
	case <-time.After(3 * time.Second):
		t.Fatal("late result did not return")
	}
	body := content(m)
	requireContains(t, body, "Timeout", "graph:3")
	requireAbsent(t, body, "Stale title", "graph:9")
}

func testColumnsStaleGraphVersion(t *testing.T) {
	var n int
	client := &fakeView{fn: func(context.Context, presentation.ViewQuery) (presentation.ReviewView, error) {
		n++
		if n == 1 {
			return presentation.ReviewView{
				SessionID: "sess-1", GraphVersion: 5, Lens: "behavior",
				Entries: []presentation.ViewEntry{{
					Node: presentation.ViewNodeRef{ID: "cur", Title: "Current node"}, Provenance: review.StatusFact,
				}},
			}, nil
		}
		return presentation.ReviewView{
			SessionID: "sess-1", GraphVersion: 4, Lens: "behavior",
			Entries: []presentation.ViewEntry{{
				Node: presentation.ViewNodeRef{ID: "old", Title: "Old node"}, Provenance: review.StatusFact,
			}},
		}, nil
	}}
	m := sized(t, New(engine.SessionID("sess-1"), client), 120, 32)
	m, _ = update(t, m, press(tea.KeyDown))
	m, cmd := update(t, m, press(tea.KeyEnter))
	m, _ = step(t, m, cmd)
	requireContains(t, content(m), "Current node", "graph:5")

	m, cmd = update(t, m, press(tea.KeyEnter))
	m, extra := step(t, m, cmd)
	if extra != nil {
		t.Fatal("stale graph started a command")
	}
	body := content(m)
	requireContains(t, body, "Current node", "graph:5")
	requireAbsent(t, body, "Old node")
}

func testColumnsUnknownProvenance(t *testing.T) {
	client := &fakeView{fn: func(context.Context, presentation.ViewQuery) (presentation.ReviewView, error) {
		return presentation.ReviewView{
			SessionID: "sess-1", GraphVersion: 3, Lens: "behavior",
			Entries: []presentation.ViewEntry{{
				Node:       presentation.ViewNodeRef{ID: "gap", Title: "Gap"},
				Provenance: review.StatusUnknown,
				Assessment: review.ImpactUnknown,
			}},
		}, nil
	}}
	m := sized(t, New(engine.SessionID("sess-1"), client), 120, 32)
	m, _ = update(t, m, press(tea.KeyDown))
	m, cmd := update(t, m, press(tea.KeyEnter))
	m, _ = step(t, m, cmd)
	body := content(m)
	requireContains(t, body, "Gap", "UNKNOWN", "unknown")
	requireAbsent(t, body, "FACT")
}

func testColumnsPartialPage(t *testing.T) {
	client := &fakeView{fn: func(_ context.Context, query presentation.ViewQuery) (presentation.ReviewView, error) {
		if query.Lens != "behavior" || query.FocusID != "" {
			return presentation.ReviewView{}, fmt.Errorf("unexpected query %+v", query)
		}
		switch query.Cursor {
		case "":
			return q39Page1(), nil
		case "v3|behavior|1":
			return q39Page2(), nil
		default:
			return presentation.ReviewView{}, fmt.Errorf("cursor %q", query.Cursor)
		}
	}}
	m := sized(t, New(engine.SessionID("sess-1"), client), 120, 32)
	m, _ = update(t, m, press(tea.KeyDown))
	m, cmd := update(t, m, press(tea.KeyEnter))
	m, cmd = step(t, m, cmd)
	body := content(m)
	requireContains(t, body, "Retry policy", "INTERPRETATION", "partial")
	requireAbsent(t, body, "Timeout")
	if cmd == nil {
		t.Fatal("partial page did not request the next cursor")
	}
	m, cmd = step(t, m, cmd)
	if cmd != nil {
		t.Fatal("finished page requested another command")
	}
	body = content(m)
	requireContains(t, body, "Retry policy", "Timeout", "INTERPRETATION", "HYPOTHESIS")
	requireAbsent(t, body, "partial")
}

func testColumnsViewError(t *testing.T) {
	client := &fakeView{fn: func(context.Context, presentation.ViewQuery) (presentation.ReviewView, error) {
		return presentation.ReviewView{}, errors.New("unknown lens")
	}}
	m := sized(t, New(engine.SessionID("sess-1"), client), 120, 32)
	m, _ = update(t, m, press(tea.KeyDown))
	m, cmd := update(t, m, press(tea.KeyEnter))
	m, extra := step(t, m, cmd)
	if extra != nil {
		t.Fatal("error started a command")
	}
	body := content(m)
	requireContains(t, body, "unknown lens", "categories", "> behavior", "graph:0")
	requireAbsent(t, body, "Retry policy")
}

func testColumnsSessionMismatch(t *testing.T) {
	client := &fakeView{fn: func(context.Context, presentation.ViewQuery) (presentation.ReviewView, error) {
		return presentation.ReviewView{
			SessionID: "other", GraphVersion: 4, Lens: "behavior",
			Entries: []presentation.ViewEntry{{
				Node: presentation.ViewNodeRef{ID: "x", Title: "Foreign"}, Provenance: review.StatusFact,
			}},
		}, nil
	}}
	m := sized(t, New(engine.SessionID("sess-1"), client), 120, 32)
	m, _ = update(t, m, press(tea.KeyDown))
	m, cmd := update(t, m, press(tea.KeyEnter))
	m, _ = step(t, m, cmd)
	body := content(m)
	requireContains(t, body, "session mismatch", "categories", "graph:0")
	requireAbsent(t, body, "Foreign")
}

func testColumnsUnavailableAction(t *testing.T) {
	m := sized(t, New(engine.SessionID("sess-1"), &fakeView{}), 120, 32)
	m, cmd := update(t, m, press(tea.KeyUp))
	if cmd != nil {
		t.Fatal("unavailable key issued a command")
	}
	requireContains(t, content(m), "already at the top", "> goal", "focus:categories")
	m, cmd = update(t, m, tea.KeyPressMsg{Code: 'x', Text: "x"})
	if cmd != nil {
		t.Fatal("unbound key issued a command")
	}
	requireContains(t, content(m), "no binding", "> goal")
}

func testColumnsResizeFocus(t *testing.T) {
	m := sized(t, New(engine.SessionID("sess-1"), q39Service()), 120, 32)
	m, _ = update(t, m, press(tea.KeyDown))
	m, cmd := update(t, m, press(tea.KeyEnter))
	m, _ = step(t, m, cmd)
	m, cmd = update(t, m, press(tea.KeyRight))
	m, _ = step(t, m, cmd)
	m, _ = update(t, m, shiftTab())
	requireContains(t, content(m), "focus:roots")

	m = sized(t, m, 36, 20)
	narrow := content(m)
	requireContains(t, narrow, "focus:next")
	requireAbsent(t, narrow, "focus:roots")

	m = sized(t, m, 120, 32)
	wide := content(m)
	requireContains(t, wide, "focus:roots", "Test log", "Retry policy")
	requireAbsent(t, wide, "focus:next")
}

func testColumnsPasteIsText(t *testing.T) {
	m := sized(t, New(engine.SessionID("sess-1"), &fakeView{}), 120, 32)
	m, cmd := update(t, m, tea.PasteMsg{Content: "down\nenter"})
	if cmd != nil {
		t.Fatal("paste issued a command")
	}
	body := content(m)
	requireContains(t, body, "> goal", "focus:categories")
	requireAbsent(t, body, "> behavior")
}

func testColumnsCtrlCQuits(t *testing.T) {
	m := sized(t, New(engine.SessionID("sess-1"), &fakeView{}), 120, 32)
	_, cmd := update(t, m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("ctrl+c produced no command")
	}
	msg := cmd()
	if _, ok := msg.(tea.QuitMsg); !ok {
		t.Fatalf("command message %T", msg)
	}
}

func testColumnsCancelFetch(t *testing.T) {
	entered := make(chan struct{})
	client := &fakeView{fn: func(ctx context.Context, query presentation.ViewQuery) (presentation.ReviewView, error) {
		if query.Lens == "goal" {
			close(entered)
			<-ctx.Done()
			return presentation.ReviewView{}, ctx.Err()
		}
		return presentation.ReviewView{
			SessionID: "sess-1", GraphVersion: 2, Lens: query.Lens,
			Entries: []presentation.ViewEntry{{
				Node: presentation.ViewNodeRef{ID: "beh-2", Title: "Timeout"}, Provenance: review.StatusHypothesis,
			}},
		}, nil
	}}
	m := sized(t, New(engine.SessionID("sess-1"), client), 120, 32)
	m, cmd := update(t, m, press(tea.KeyEnter))
	if cmd == nil {
		t.Fatal("missing command")
	}
	done := make(chan tea.Msg, 1)
	first := cmd
	go func() { done <- first() }()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("fetch did not start")
	}
	m, _ = update(t, m, press(tea.KeyDown))
	m, cmd = update(t, m, press(tea.KeyEnter))
	select {
	case msg := <-done:
		m, _ = update(t, m, msg)
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled fetch did not return")
	}
	m, _ = step(t, m, cmd)
	body := content(m)
	requireContains(t, body, "Timeout", "graph:2")
	requireAbsent(t, body, "context canceled", "context cancelled")
}

func testColumnsProtocolMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"protocol": localapi.ProtocolMajor + 1})
	}))
	t.Cleanup(srv.Close)
	port := srvPort(t, srv.URL)
	client := NewViewClient(localapi.NewClient(localapi.Endpoint{
		Port: port, Protocol: localapi.ProtocolMajor, Token: "token",
	}, srv.Client()))
	_, err := client.GetView(context.Background(), presentation.ViewQuery{SessionID: "sess-1", Lens: "behavior"})
	if err == nil || !strings.Contains(err.Error(), "protocol") {
		t.Fatalf("err = %v", err)
	}
}

func testColumnsIntegrationWorker(t *testing.T) {
	bin := buildWorker(t)
	dir := t.TempDir()
	ep := connectWorker(t, bin, dir)
	pid := discoveryPID(t, dir)
	t.Cleanup(func() { stopWorker(t, dir, pid) })

	token := readToken(t, dir, ep.Credentials.Human)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	raw := localapi.NewClient(localapi.Endpoint{
		Port: ep.Port, Protocol: ep.Protocol, InstanceID: ep.InstanceID, Token: token,
	}, nil)
	created, err := raw.Call(ctx, localapi.Request{
		Op: localapi.OpCommand, CommandID: "t39-create", CorrelationID: "corr-t39",
		Kind: string(localapi.CommandCreateSession),
		Payload: localapi.CreateSessionPayload{Snapshot: review.SnapshotRef{
			RepoID: "repo", BaseSHA: "base", HeadSHA: "head",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Error != nil || created.StatusCode != http.StatusOK {
		t.Fatalf("create status %d err %+v", created.StatusCode, created.Error)
	}
	var opened struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(created.Data, &opened); err != nil {
		t.Fatal(err)
	}
	if opened.SessionID == "" {
		t.Fatal("worker did not return a session id")
	}

	m := sized(t, New(engine.SessionID(opened.SessionID), NewViewClient(raw)), 120, 32)
	m, _ = update(t, m, press(tea.KeyDown))
	m, cmd := update(t, m, press(tea.KeyEnter))
	m, extra := step(t, m, cmd)
	if extra != nil {
		t.Fatal("empty session requested another page")
	}
	body := content(m)
	requireContains(t, body, "categories", "behavior", "roots", "focus:roots", "graph:1", "session:"+opened.SessionID)
	requireAbsent(t, body, "unknown lens", "session mismatch")
}

func press(code rune) tea.Msg {
	return tea.KeyPressMsg{Code: code}
}

func shiftTab() tea.Msg {
	return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
}

func sized(t *testing.T, m Model, width, height int) Model {
	t.Helper()
	next, cmd := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	if cmd != nil {
		t.Fatal("resize issued a command")
	}
	return next.(Model)
}

func update(t *testing.T, m Model, msg tea.Msg) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(msg)
	return next.(Model), cmd
}

func step(t *testing.T, m Model, cmd tea.Cmd) (Model, tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("missing command")
	}
	return update(t, m, cmd())
}

func content(m Model) string {
	return m.View().Content
}

func requireContains(t *testing.T, body string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(body, part) {
			t.Fatalf("missing %q in:\n%s", part, body)
		}
	}
}

func requireAbsent(t *testing.T, body string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if strings.Contains(body, part) {
			t.Fatalf("found %q in:\n%s", part, body)
		}
	}
}

func srvPort(t *testing.T, raw string) int {
	t.Helper()
	host := strings.TrimPrefix(raw, "http://")
	_, port, err := net.SplitHostPort(host)
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}

func buildWorker(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "changegraph.exe")
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/changegraph")
	cmd.Dir = moduleRoot(t)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build worker: %v\n%s", err, out)
	}
	return bin
}

func connectWorker(t *testing.T, bin, dir string) worker.Endpoint {
	t.Helper()
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(), "CHANGEGRAPH_WORKER_MODE=connect", "CHANGEGRAPH_STATE_DIR="+dir)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("connect: %v\n%s\n%s", err, stderr.String(), stdout.String())
	}
	var ep worker.Endpoint
	if err := json.Unmarshal([]byte(stdout.String()), &ep); err != nil {
		t.Fatalf("endpoint: %v\n%s", err, stdout.String())
	}
	if ep.Port <= 0 || ep.InstanceID == "" {
		t.Fatalf("endpoint %+v", ep)
	}
	return ep
}

func discoveryPID(t *testing.T, dir string) int {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(dir, "discovery.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		PID int `json:"pid"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.PID <= 1 {
		t.Fatalf("pid %d", doc.PID)
	}
	return doc.PID
}

func readToken(t *testing.T, dir, name string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(body))
}

func stopWorker(t *testing.T, dir string, pid int) {
	t.Helper()
	proc, err := os.FindProcess(pid)
	if err != nil {
		t.Error(err)
		return
	}
	_ = proc.Kill()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		_, err := worker.Discover(ctx, dir)
		cancel()
		held, lockErr := worker.LockHeld(dir)
		if err != nil && lockErr == nil && !held {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Errorf("worker %d still ready", pid)
}
