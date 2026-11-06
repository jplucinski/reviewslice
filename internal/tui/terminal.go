package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Profile is the one documented terminal profile for a session.
type Profile struct {
	Unicode bool
	NoColor bool
	Mouse   bool
}

// Place is the focus and scroll a resize has to keep.
type Place struct {
	Width         int
	Height        int
	Focus         string
	Selection     int
	Scroll        int
	ViewY         int
	ViewX         int
	Evidence      string
	HistoryFocus  string
	HistoryScroll int
	HistoryLen    int
}

// TerminalError is a terminal failure with a code and a next step.
type TerminalError struct {
	Code   string
	Detail string
	Next   string
}

func (e *TerminalError) Error() string {
	if e == nil {
		return ""
	}
	return e.Code + ": " + e.Detail + " (" + e.Next + ")"
}

// Session applies resize, keys, optional mouse, and terminal restoration around the screen.
type Session struct {
	screen      Model
	nav         Navigator
	profile     Profile
	worker      Worker
	width       int
	height      int
	viewY       int
	viewX       int
	paletteText string
	paletteOn   bool
	restored    bool
	consumed    bool
	fault       *TerminalError
}

// Open starts a terminal session on an existing screen and navigation position.
func Open(screen Model, nav Navigator, profile Profile) Session {
	return Session{
		screen:  screen,
		nav:     nav,
		profile: profile,
		width:   screen.width,
		height:  screen.height,
	}
}

// WithScope selects the panel that receives the next key.
func (s Session) WithScope(scope InputScope) Session {
	s.screen = s.screen.WithInputScope(scope)
	return s
}

// WithWorker records the process that must keep running after the TUI closes.
func (s Session) WithWorker(worker Worker) Session {
	s.worker = worker
	return s
}

// Init does not claim the terminal. The first view does.
func (s Session) Init() tea.Cmd { return nil }

// Update handles resize, keyboard, mouse, and restoration for one event.
func (s Session) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := s.step(msg)
	return next, cmd
}

// View renders the screen and the terminal modes for this profile.
func (s Session) View() tea.View {
	body := s.screen.View().Content
	if s.profile.NoColor {
		body = stripANSI(body)
	}
	if !s.profile.Unicode {
		body = toASCII(body)
	}
	view := tea.NewView(body)
	view.KeyboardEnhancements = tea.KeyboardEnhancements{}
	if s.restored {
		view.AltScreen = false
		view.MouseMode = tea.MouseModeNone
		view.Cursor = tea.NewCursor(0, 0)
		return view
	}
	view.AltScreen = true
	view.Cursor = nil
	view.MouseMode = tea.MouseModeNone
	if s.profile.Mouse {
		view.MouseMode = tea.MouseModeCellMotion
	}
	return view
}

// Place is the focus and scroll after the last event.
func (s Session) Place() Place {
	return Place{
		Width:         s.width,
		Height:        s.height,
		Focus:         s.focused(),
		Selection:     s.selection(),
		Scroll:        s.scrollOf(),
		ViewY:         s.viewY,
		ViewX:         s.viewX,
		Evidence:      s.screen.evidenceMode,
		HistoryFocus:  string(s.nav.State().Focus),
		HistoryScroll: s.nav.State().Scroll,
		HistoryLen:    len(s.nav.State().History),
	}
}

// Err is the last terminal fault. A later successful resize clears it.
func (s Session) Err() error {
	if s.fault == nil {
		return nil
	}
	return s.fault
}

// Consumed reports whether the last key was handled by the session.
func (s Session) Consumed() bool { return s.consumed }

// Restored reports whether the alt screen was left and the cursor put back.
func (s Session) Restored() bool { return s.restored }

// OnSignal restores the terminal after an OS signal. A canceled context does not.
func (s Session) OnSignal(ctx context.Context) (Session, error) {
	if ctx == nil {
		return s, fmt.Errorf("context is required")
	}
	if err := ctx.Err(); err != nil {
		return s, err
	}
	if s.worker != nil {
		_ = s.worker.Running()
	}
	return s.restore(), nil
}

func (s Session) step(msg tea.Msg) (Session, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		return s.resize(msg)
	case tea.KeyReleaseMsg:
		s.consumed = false
		return s, nil
	case tea.PasteMsg, tea.PasteStartMsg, tea.PasteEndMsg:
		s.consumed = false
		return s, nil
	case tea.MouseClickMsg, tea.MouseReleaseMsg, tea.MouseMotionMsg:
		s.consumed = false
		return s, nil
	case tea.MouseWheelMsg:
		return s.wheel(msg)
	case tea.InterruptMsg:
		if s.worker != nil {
			_ = s.worker.Running()
		}
		return s.restore(), nil
	case tea.KeyPressMsg:
		return s.key(msg)
	default:
		next, cmd := s.screen.Update(msg)
		s.screen = next.(Model)
		return s.pin(), cmd
	}
}

func (s Session) resize(msg tea.WindowSizeMsg) (Session, tea.Cmd) {
	if msg.Width < 1 || msg.Height < 1 {
		s.fault = &TerminalError{
			Code:   "TERMINAL_SIZE",
			Detail: fmt.Sprintf("width %d height %d", msg.Width, msg.Height),
			Next:   "keep the previous terminal size",
		}
		return s, nil
	}
	focus := s.focused()
	selection := s.selection()
	scroll := s.scrollOf()
	viewY, viewX := s.viewY, s.viewX
	next, cmd := s.screen.Update(msg)
	s.screen = next.(Model)
	s.screen.logicalFocus = focus
	s = s.setSelection(selection)
	s = s.writeScroll(scroll)
	s.viewY, s.viewX = viewY, viewX
	nav, _ := s.nav.Update(msg)
	s.nav = nav
	s.width = msg.Width
	s.height = msg.Height
	s.fault = nil
	return s.pin(), cmd
}

func (s Session) key(k tea.KeyPressMsg) (Session, tea.Cmd) {
	if passthrough(k) {
		s.consumed = false
		return s, nil
	}
	if quitChord(k) {
		s.consumed = true
		return s.quit()
	}
	if s.paletteOn {
		s.consumed = true
		return s.takePalette(k)
	}
	scope := s.screen.inputScope
	if scope == "" {
		scope = ScopeList
	}
	action, consumed := DispatchAction(k, KeyContext{Panel: scope}, ActionAvailability{})
	if action == "" {
		s.consumed = consumed
		return s, nil
	}
	s.consumed = true
	if action == ActionQuit {
		return s.quit()
	}
	if k.IsRepeat && mutating(action) {
		s.fault = &TerminalError{
			Code:   "IN_FLIGHT",
			Detail: "repeat of a mutating action",
			Next:   "release the key",
		}
		return s, nil
	}
	if s.screen.cancel != nil && mutating(action) {
		s.fault = &TerminalError{
			Code:   "IN_FLIGHT",
			Detail: "command already running",
			Next:   "wait for the current command",
		}
		return s, nil
	}
	switch action {
	case ActionHistoryBack, ActionHistoryForward:
		nav, cmd := s.nav.Update(k)
		s.nav = nav
		s.fault = nil
		return s, cmd
	case ActionPaletteOpen:
		s.paletteOn = true
		s.paletteText = ""
		s.screen.notice = string(ActionPaletteOpen)
		s.fault = nil
		return s, nil
	case ActionViewportLineUp:
		if s.viewY > 0 {
			s.viewY--
		}
		return s.pin(), nil
	case ActionViewportLineDown:
		s.viewY++
		return s.pin(), nil
	case ActionViewportLeft:
		if s.viewX > 0 {
			s.viewX--
		}
		return s.pin(), nil
	case ActionViewportRight:
		s.viewX++
		return s.pin(), nil
	case ActionViewportPageUp:
		s.viewY -= viewportPage(s.screen.vp.Height())
		if s.viewY < 0 {
			s.viewY = 0
		}
		return s.pin(), nil
	case ActionViewportPageDown:
		s.viewY += viewportPage(s.screen.vp.Height())
		return s.pin(), nil
	case ActionViewportTop:
		s.viewY = 0
		return s.pin(), nil
	case ActionViewportBottom:
		s.viewY += s.screen.vp.Height()
		return s.pin(), nil
	default:
		next, cmd := s.screen.Update(k)
		s.screen = next.(Model)
		s = s.writeScroll(s.selection())
		s.fault = nil
		return s.pin(), cmd
	}
}

func (s Session) takePalette(k tea.KeyPressMsg) (Session, tea.Cmd) {
	switch k.Code {
	case tea.KeyEscape:
		s.paletteOn = false
		s.paletteText = ""
		return s, nil
	case tea.KeyEnter:
		return s.runPalette(s.paletteText)
	}
	if k.Text != "" && !k.Mod.Contains(tea.ModCtrl) && !k.Mod.Contains(tea.ModAlt) {
		s.paletteText += k.Text
		return s, nil
	}
	return s, nil
}

func (s Session) runPalette(command string) (Session, tea.Cmd) {
	switch command {
	case "parent":
		s.screen = s.screen.back().sync()
	case "home":
		s.screen = s.screen.moveSelectionTo(0).sync()
	case "end":
		s.screen = s.screen.moveSelectionTo(1 << 30).sync()
	case "panel":
		s.screen = s.screen.moveFocus(1).sync()
	case "evidence":
		s.screen.evidenceMode = nextEvidenceMode(s.screen.evidenceMode)
		s.screen.inputScope = ScopeViewport
		s.screen = s.screen.sync()
	default:
		s.paletteOn = false
		s.paletteText = ""
		s.fault = &TerminalError{
			Code:   "PALETTE_COMMAND",
			Detail: "unknown command " + command,
			Next:   "type parent, home, end, panel, or evidence",
		}
		return s, nil
	}
	s.paletteOn = false
	s.paletteText = ""
	s = s.writeScroll(s.selection())
	s.fault = nil
	return s.pin(), nil
}

func (s Session) wheel(msg tea.MouseWheelMsg) (Session, tea.Cmd) {
	if !s.profile.Mouse || s.screen.inputScope != ScopeViewport {
		s.consumed = false
		return s, nil
	}
	switch msg.Button {
	case tea.MouseWheelDown:
		s.viewY++
	case tea.MouseWheelUp:
		if s.viewY > 0 {
			s.viewY--
		}
	}
	s.consumed = true
	return s.pin(), nil
}

func (s Session) quit() (Session, tea.Cmd) {
	if s.screen.cancel != nil {
		s.screen.cancel()
		s.screen.cancel = nil
	}
	return s.restore(), leaveWorker(s.worker)
}

func (s Session) restore() Session {
	s.restored = true
	s.screen.vp.MouseWheelEnabled = false
	return s
}

func (s Session) pin() Session {
	s.screen.vp.SetYOffset(s.viewY)
	s.screen.vp.SetXOffset(s.viewX)
	return s
}

func (s Session) focused() string {
	if s.screen.logicalFocus == "" {
		return idCategories
	}
	return s.screen.logicalFocus
}

func (s Session) selection() int {
	if s.focused() == idCategories {
		return s.screen.catIndex
	}
	col := s.screen.columnPtr(s.focused())
	if col == nil {
		return 0
	}
	return col.selected
}

func (s Session) setSelection(index int) Session {
	if s.focused() == idCategories {
		s.screen.catIndex = index
		return s
	}
	if col := s.screen.columnPtr(s.focused()); col != nil {
		col.selected = index
	}
	return s
}

func (s Session) scrollOf() int {
	if s.focused() == idCategories {
		return s.screen.catScroll
	}
	col := s.screen.columnPtr(s.focused())
	if col == nil {
		return 0
	}
	return col.scroll
}

func (s Session) writeScroll(scroll int) Session {
	if scroll < 0 {
		scroll = 0
	}
	if s.focused() == idCategories {
		s.screen.catScroll = scroll
		return s
	}
	if col := s.screen.columnPtr(s.focused()); col != nil {
		col.scroll = scroll
	}
	return s
}

func mutating(action ActionID) bool {
	switch action {
	case ActionNavigationOpen, ActionReviewOpen, ActionWaiverOpen, ActionAnalysisOpen,
		ActionFeedbackOpen, ActionJobCancelOpen, ActionFormActivate, ActionConfirmActivate:
		return true
	default:
		return false
	}
}

func passthrough(k tea.KeyPressMsg) bool {
	if !k.Mod.Contains(tea.ModCtrl) || k.Mod.Contains(tea.ModAlt) {
		return false
	}
	switch k.Code {
	case 's', 'S', 'q', 'Q', 'z', 'Z':
		return true
	case 'c', 'C', 'v', 'V':
		return k.Mod.Contains(tea.ModShift)
	default:
		return false
	}
}

func stripANSI(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != 0x1b {
			b.WriteByte(s[i])
			continue
		}
		if i+1 >= len(s) {
			break
		}
		next := s[i+1]
		i++
		if next == '[' {
			for i+1 < len(s) {
				i++
				if s[i] >= 0x40 && s[i] <= 0x7e {
					break
				}
			}
			continue
		}
		if next == ']' {
			for i+1 < len(s) {
				i++
				if s[i] == 0x07 {
					break
				}
				if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\' {
					i++
					break
				}
			}
		}
	}
	return b.String()
}

func toASCII(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r > 127 {
			b.WriteByte('?')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
