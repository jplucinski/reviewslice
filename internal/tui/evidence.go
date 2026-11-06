package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/transport/localapi"
)

const evidenceHeight = 4

// EvidenceAPI loads one evidence projection. The local API client satisfies it.
type EvidenceAPI interface {
	GetEvidence(ctx context.Context, session engine.SessionID, id review.EvidenceID) (presentation.EvidenceView, error)
}

// EvidenceViewer renders BASE, HEAD, and diff from a snapshot, not the working tree.
type EvidenceViewer struct {
	api      EvidenceAPI
	session  engine.SessionID
	id       review.EvidenceID
	loaded   *presentation.EvidenceView
	mode     string
	vp       viewport.Model
	returned bool
	path     []review.NodeID
	focus    review.NodeID
	checkout string
	err      string
}

type evidenceLoaded struct {
	view presentation.EvidenceView
	err  error
}

// NewEvidence starts a viewer for one evidence id.
func NewEvidence(session engine.SessionID, id review.EvidenceID, api EvidenceAPI) EvidenceViewer {
	vp := viewport.New(viewport.WithWidth(24), viewport.WithHeight(evidenceHeight))
	vp.SoftWrap = false
	vp.KeyMap = viewport.KeyMap{}
	vp.MouseWheelEnabled = false
	return EvidenceViewer{api: api, session: session, id: id, vp: vp}
}

// NewEvidenceClient loads evidence through the loopback client.
func NewEvidenceClient(session engine.SessionID, id review.EvidenceID, client *localapi.Client) EvidenceViewer {
	return NewEvidence(session, id, clientEvidence{client: client})
}

// WithLocation records the graph path the viewer must not change.
func (v EvidenceViewer) WithLocation(path []review.NodeID, focus review.NodeID) EvidenceViewer {
	v.path = append([]review.NodeID(nil), path...)
	v.focus = focus
	return v
}

// Checkout notes a working-tree branch. The loaded snapshot stays in place.
func (v EvidenceViewer) Checkout(branch string) EvidenceViewer {
	v.checkout = branch
	return v
}

// Load fetches the evidence projection.
func (v EvidenceViewer) Load() tea.Cmd {
	api := v.api
	session := v.session
	id := v.id
	return func() tea.Msg {
		if api == nil {
			return evidenceLoaded{err: fmt.Errorf("evidence api is required")}
		}
		view, err := api.GetEvidence(context.Background(), session, id)
		return evidenceLoaded{view: view, err: err}
	}
}

// Update applies a load result or a viewport key.
func (v EvidenceViewer) Update(msg tea.Msg) (EvidenceViewer, tea.Cmd) {
	switch msg := msg.(type) {
	case evidenceLoaded:
		if msg.err != nil {
			v.err = msg.err.Error()
			return v, nil
		}
		v.loaded = &msg.view
		v.mode = v.firstMode()
		v.setContent()
		return v, nil
	case tea.KeyPressMsg:
		return v.onKey(msg)
	default:
		return v, nil
	}
}

func (v EvidenceViewer) onKey(k tea.KeyPressMsg) (EvidenceViewer, tea.Cmd) {
	action, consumed := DispatchAction(k, KeyContext{Panel: ScopeViewport}, ActionAvailability{})
	if !consumed || action == "" {
		return v, nil
	}
	switch action {
	case ActionViewportLineUp:
		v.vp.ScrollUp(1)
	case ActionViewportLineDown:
		v.vp.ScrollDown(1)
	case ActionViewportLeft:
		v.vp.ScrollLeft(4)
	case ActionViewportRight:
		v.vp.ScrollRight(4)
	case ActionViewportPageUp:
		v.vp.ScrollUp(v.Page())
	case ActionViewportPageDown:
		v.vp.ScrollDown(v.Page())
	case ActionViewportTop:
		v.vp.GotoTop()
	case ActionViewportBottom:
		v.vp.GotoBottom()
	case ActionEvidenceModeNext:
		v.mode = v.nextMode()
		v.setContent()
	case ActionEvidenceReturn:
		v.returned = true
	}
	return v, nil
}

// Text is the sanitized body of the active mode.
func (v EvidenceViewer) Text() string {
	if v.loaded == nil {
		return ""
	}
	return sanitizeSource(v.modeText())
}

// Render shows the snapshot SHAs, the outcome label, and both sides.
func (v EvidenceViewer) Render() string {
	if v.loaded == nil {
		return v.err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "tryb %s %s %s\n", v.mode, v.loaded.Outcome, outcomeLabel(v.loaded.Outcome))
	if v.loaded.Before != nil {
		fmt.Fprintf(&b, "BASE %s\n%s\n", v.loaded.Before.Snapshot.BaseSHA, sanitizeSource(v.loaded.Before.Text))
	}
	if v.loaded.After != nil {
		fmt.Fprintf(&b, "HEAD %s\n%s\n", v.loaded.After.Snapshot.HeadSHA, sanitizeSource(v.loaded.After.Text))
	}
	b.WriteString(v.vp.View())
	return b.String()
}

// Mode is BASE, HEAD, or DIFF.
func (v EvidenceViewer) Mode() string { return v.mode }

// Line is the vertical scroll offset.
func (v EvidenceViewer) Line() int { return v.vp.YOffset() }

// Column is the horizontal scroll offset.
func (v EvidenceViewer) Column() int { return v.vp.XOffset() }

// Page is the viewport height minus one line.
func (v EvidenceViewer) Page() int {
	if v.vp.Height() <= 1 {
		return 1
	}
	return v.vp.Height() - 1
}

// Path is the graph path captured when the viewer opened.
func (v EvidenceViewer) Path() []review.NodeID { return v.path }

// Focus is the node that opened the viewer.
func (v EvidenceViewer) Focus() review.NodeID { return v.focus }

// Returned reports that Esc gave focus back to the column.
func (v EvidenceViewer) Returned() bool { return v.returned }

func (v *EvidenceViewer) setContent() {
	v.vp.SetContent(sanitizeSource(v.modeText()))
}

func (v EvidenceViewer) modeText() string {
	if v.loaded == nil {
		return ""
	}
	switch v.mode {
	case "HEAD":
		if v.loaded.After != nil {
			return v.loaded.After.Text
		}
	case "DIFF":
		return v.loaded.Diff
	case "BASE":
		if v.loaded.Before != nil {
			return v.loaded.Before.Text
		}
	}
	return ""
}

func (v EvidenceViewer) modes() []string {
	if v.loaded == nil {
		return nil
	}
	var out []string
	if v.loaded.Before != nil {
		out = append(out, "BASE")
	}
	if v.loaded.After != nil {
		out = append(out, "HEAD")
	}
	if v.loaded.Diff != "" {
		out = append(out, "DIFF")
	}
	return out
}

func (v EvidenceViewer) firstMode() string {
	modes := v.modes()
	if len(modes) == 0 {
		return ""
	}
	return modes[0]
}

func (v EvidenceViewer) nextMode() string {
	modes := v.modes()
	if len(modes) == 0 {
		return ""
	}
	for i, mode := range modes {
		if mode == v.mode {
			return modes[(i+1)%len(modes)]
		}
	}
	return modes[0]
}

func outcomeLabel(outcome review.EvidenceOutcome) string {
	switch outcome {
	case review.OutcomePassed:
		return "zaliczony"
	case review.OutcomeFailed:
		return "niezaliczony"
	case review.OutcomeNotRun:
		return "nieuruchomiony"
	case review.OutcomeStale:
		return "nieaktualny"
	default:
		return string(outcome)
	}
}

var (
	oscPattern = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
	csiPattern = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
)

func sanitizeSource(text string) string {
	text = oscPattern.ReplaceAllString(text, "")
	text = csiPattern.ReplaceAllString(text, "")
	return strings.ReplaceAll(text, "\x1b", "")
}

type clientEvidence struct {
	client *localapi.Client
}

func (c clientEvidence) GetEvidence(ctx context.Context, session engine.SessionID, id review.EvidenceID) (presentation.EvidenceView, error) {
	if c.client == nil {
		return presentation.EvidenceView{}, fmt.Errorf("local api client is required")
	}
	if err := ctx.Err(); err != nil {
		return presentation.EvidenceView{}, err
	}
	resp, err := c.client.Call(ctx, localapi.Request{
		Op:            localapi.OpQuery,
		CorrelationID: "tui-evidence",
		SessionID:     string(session),
		Kind:          string(localapi.QueryGetEvidence),
		Payload:       localapi.GetEvidencePayload{EvidenceID: id},
	})
	if err != nil {
		return presentation.EvidenceView{}, err
	}
	if resp.Error != nil {
		return presentation.EvidenceView{}, fmt.Errorf("%s", resp.Error.Code)
	}
	var wire struct {
		ID      string    `json:"id"`
		Before  *wireSide `json:"before"`
		After   *wireSide `json:"after"`
		Diff    string    `json:"diff"`
		Outcome string    `json:"outcome"`
	}
	if len(resp.Data) > 0 {
		if err := json.Unmarshal(resp.Data, &wire); err != nil {
			return presentation.EvidenceView{}, err
		}
	}
	view := presentation.EvidenceView{
		ID:      review.EvidenceID(wire.ID),
		Diff:    wire.Diff,
		Outcome: review.EvidenceOutcome(wire.Outcome),
	}
	view.Before = sideFromWire(wire.Before, resp.Snapshot)
	view.After = sideFromWire(wire.After, resp.Snapshot)
	return view, nil
}

type wireSide struct {
	Side        string `json:"side"`
	Path        string `json:"path"`
	ContentHash string `json:"contentHash"`
	Text        string `json:"text"`
}

func sideFromWire(in *wireSide, snap *review.SnapshotRef) *presentation.EvidenceSide {
	if in == nil {
		return nil
	}
	side := &presentation.EvidenceSide{
		Side:        review.Side(in.Side),
		Path:        in.Path,
		ContentHash: in.ContentHash,
		Text:        in.Text,
	}
	if snap != nil {
		side.Snapshot = *snap
	}
	return side
}
