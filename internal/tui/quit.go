package tui

import tea "charm.land/bubbletea/v2"

// Worker is the local process that keeps running after the TUI closes.
type Worker interface {
	Running() bool
}

// BrowseQuit maps q and Ctrl+C in browsing onto a TUI exit.
// A letter outside that scope does not quit. The worker is not cancelled.
func BrowseQuit(msg tea.KeyPressMsg, worker Worker) tea.Cmd {
	action, ok := DispatchAction(msg, KeyContext{Panel: ScopeList}, ActionAvailability{})
	if !ok || action != ActionQuit {
		return nil
	}
	return leaveWorker(worker)
}

func leaveWorker(worker Worker) tea.Cmd {
	return func() tea.Msg {
		if worker != nil {
			_ = worker.Running()
		}
		return tea.Quit()
	}
}
