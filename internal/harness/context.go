package harness

import "fmt"

const (
	budgetCapSpec    = 4500
	budgetCapCode    = 2500
	budgetCapHistory = 1500
)

// Usage is one measured or estimated model request.
// Counted input is the sum of host, tools, instructions, spec, code and history.
type Usage struct {
	TaskID        string
	StageID       string
	Model         string
	Window        int
	Host          int
	Tools         int
	Instructions  int
	Spec          int
	Code          int
	History       int
	OutputReserve int
	Safety        int
	Kind          string
	Method        string
	Snapshot      string
	Completed     []string
	Remaining     []string
	ClosureOK     bool
	Truncated     bool
	PacketBytes   int
}

// CountedInput includes host and tool overhead in the same total as the rest of the prompt.
func (u Usage) CountedInput() int {
	return u.Host + u.Tools + u.Instructions + u.Spec + u.Code + u.History
}

// Checkpoint is the resume record written when the 50% threshold is crossed.
type Checkpoint struct {
	ID         string
	TaskID     string
	StageID    string
	Snapshot   string
	Completed  []string
	Remaining  []string
	NextAction string
}

// Decision is the gate result for one observation. Pass is false when usage is unknown.
type Decision struct {
	Pass         bool
	Notified     bool
	Estimated    bool
	Unknown      bool
	CountedInput int
	Window       int
	Method       string
	Kind         string
	Message      string
	Action       string
	Checkpoint   *Checkpoint
	Diagnostics  []Diagnostic
	PacketBytes  int
}

// ThresholdState latches one notification episode and re-arms at or below 50%.
type ThresholdState struct {
	latched bool
}

type budgetStatus struct {
	overHalf       bool
	overCap        bool
	overWindow     bool
	missingReserve bool
}

func classifyBudget(input, spec, code, history, reserve, safety, window int) budgetStatus {
	status := budgetStatus{missingReserve: reserve <= 0}
	if window > 0 && int64(input)*2 > int64(window) {
		status.overHalf = true
	}
	if spec > budgetCapSpec || code > budgetCapCode || history > budgetCapHistory {
		status.overCap = true
	}
	if reserve > 0 && window > 0 && input+reserve+safety > window {
		status.overWindow = true
	}
	return status
}

// Observe applies the context gate. It never shrinks PacketBytes.
func (s *ThresholdState) Observe(u Usage) Decision {
	decision := Decision{
		CountedInput: u.CountedInput(),
		Window:       u.Window,
		Method:       u.Method,
		Kind:         u.Kind,
		Estimated:    u.Kind == "estimate",
		PacketBytes:  u.PacketBytes,
		Action:       "continue",
	}
	if u.Kind == "" || u.Kind == "unknown" {
		decision.Unknown = true
		decision.Pass = false
		decision.Action = "refuse"
		decision.Diagnostics = []Diagnostic{{
			Code:    DiagContextUnknown,
			Message: "CONTEXT_USAGE_UNKNOWN",
		}}
		return decision
	}

	if u.Truncated {
		decision.Diagnostics = append(decision.Diagnostics, Diagnostic{
			Code:    DiagRefusedTruncate,
			Message: "silent truncate is refused",
		})
	}
	if !u.ClosureOK {
		decision.Diagnostics = append(decision.Diagnostics, Diagnostic{
			Code:    DiagTypeClosure,
			Message: "type closure is incomplete",
		})
	}

	status := classifyBudget(decision.CountedInput, u.Spec, u.Code, u.History, u.OutputReserve, u.Safety, u.Window)
	if status.missingReserve {
		decision.Diagnostics = append(decision.Diagnostics, Diagnostic{
			Code:    DiagMissingOutputReserve,
			Message: "output reserve is missing",
		})
	}
	if status.overWindow {
		decision.Diagnostics = append(decision.Diagnostics, Diagnostic{
			Code:    DiagOutputReserve,
			Message: "input + outputReserve + safety exceeds the window",
		})
	}
	if status.overCap || status.overHalf {
		decision.Diagnostics = append(decision.Diagnostics, Diagnostic{
			Code:    DiagSplitRequired,
			Message: "budget overflow requires a split",
		})
	}
	if status.overHalf {
		decision.Diagnostics = append(decision.Diagnostics, Diagnostic{
			Code:    DiagContextThreshold,
			Message: "input exceeds 50% of the model window",
		})
		decision = notify(s, decision, u)
	} else if s != nil {
		s.latched = false
	}

	switch {
	case hasCode(decision.Diagnostics, DiagTypeClosure) || hasCode(decision.Diagnostics, DiagRefusedTruncate):
		decision.Action = "refuse"
	case status.overHalf:
		decision.Action = "checkpoint"
	case status.overCap || status.overWindow || status.missingReserve:
		decision.Action = "split"
	default:
		decision.Action = "continue"
	}
	decision.Pass = len(decision.Diagnostics) == 0
	return decision
}

func notify(s *ThresholdState, decision Decision, u Usage) Decision {
	if s == nil || s.latched {
		return decision
	}
	checkpoint := &Checkpoint{
		ID:         fmt.Sprintf("%s/%s/%d", u.TaskID, u.StageID, decision.CountedInput),
		TaskID:     u.TaskID,
		StageID:    u.StageID,
		Snapshot:   u.Snapshot,
		Completed:  copyStrings(u.Completed),
		Remaining:  copyStrings(u.Remaining),
		NextAction: "reduce the packet before continuing",
	}
	s.latched = true
	decision.Notified = true
	decision.Checkpoint = checkpoint
	decision.Message = thresholdMessage(u, decision.CountedInput)
	return decision
}

func thresholdMessage(u Usage, input int) string {
	label := "pomiar"
	if u.Kind == "estimate" {
		label = "szacunek"
	}
	percent := 100 * float64(input) / float64(u.Window)
	return fmt.Sprintf(
		"Kontekst %s przekroczył próg 50%%: %d / %d tokenów (%.1f%%; %s). Zapisuję checkpoint i zmniejszam pakiet przed kontynuacją.",
		u.StageID, input, u.Window, percent, label,
	)
}

func copyStrings(in []string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func hasCode(ds []Diagnostic, code string) bool {
	for _, d := range ds {
		if d.Code == code {
			return true
		}
	}
	return false
}
