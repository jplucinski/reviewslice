package harness

import "testing"

func baseUsage(input int) Usage {
	return Usage{
		TaskID:        "T03",
		StageID:       "T03.1",
		Model:         "dev-16k",
		Window:        16000,
		Instructions:  input,
		OutputReserve: 3000,
		Safety:        1500,
		Kind:          "counter",
		Method:        "model",
		Snapshot:      "rev-1",
		Completed:     []string{"schema"},
		Remaining:     []string{"checks"},
		ClosureOK:     true,
		PacketBytes:   400,
	}
}

func TestContextManifest(t *testing.T) {
	t.Run("7999 is under the threshold", func(t *testing.T) {
		d := (&ThresholdState{}).Observe(baseUsage(7999))
		if d.Notified || !d.Pass {
			t.Fatalf("7999/16000 alarmed: %+v", d)
		}
	})

	t.Run("8000 is exactly half", func(t *testing.T) {
		d := (&ThresholdState{}).Observe(baseUsage(8000))
		if d.Notified || !d.Pass {
			t.Fatalf("8000/16000 alarmed: %+v", d)
		}
	})

	t.Run("8001 notifies", func(t *testing.T) {
		d := (&ThresholdState{}).Observe(baseUsage(8001))
		if !d.Notified || d.Pass {
			t.Fatalf("8001/16000 did not notify: %+v", d)
		}
		if d.CountedInput != 8001 || d.Window != 16000 || d.Method != "model" || d.Kind != "counter" {
			t.Fatalf("evidence fields missing: %+v", d)
		}
		if d.Checkpoint == nil || d.Checkpoint.TaskID != "T03" || d.Checkpoint.StageID != "T03.1" {
			t.Fatalf("checkpoint missing: %+v", d.Checkpoint)
		}
		if d.Checkpoint.NextAction == "" || d.Checkpoint.Snapshot != "rev-1" {
			t.Fatalf("checkpoint cannot restore the task: %+v", d.Checkpoint)
		}
	})

	t.Run("estimate above the threshold notifies and is marked", func(t *testing.T) {
		u := baseUsage(8001)
		u.Kind = "estimate"
		u.Method = "ceil(UTF-8 bytes/3)"
		d := (&ThresholdState{}).Observe(u)
		if !d.Notified || !d.Estimated {
			t.Fatalf("estimate did not alarm: %+v", d)
		}
		if d.Method != "ceil(UTF-8 bytes/3)" {
			t.Fatalf("method not recorded: %+v", d)
		}
	})

	t.Run("host and tool overhead count toward the threshold", func(t *testing.T) {
		u := baseUsage(7900)
		u.Host = 100
		u.Tools = 1
		d := (&ThresholdState{}).Observe(u)
		if d.CountedInput != 8001 || !d.Notified {
			t.Fatalf("overhead excluded from the counter: %+v", d)
		}
	})

	t.Run("tool result that crosses the threshold checkpoints", func(t *testing.T) {
		state := &ThresholdState{}
		before := state.Observe(baseUsage(7000))
		if before.Notified {
			t.Fatal("baseline already over")
		}
		afterTool := baseUsage(7000)
		afterTool.Tools = 2000
		got := state.Observe(afterTool)
		if !got.Notified || got.Checkpoint == nil || got.Action == "continue" {
			t.Fatalf("tool result did not checkpoint: %+v", got)
		}
	})

	t.Run("model change recalculates the threshold", func(t *testing.T) {
		wide := baseUsage(8001)
		wide.Window = 32000
		if (&ThresholdState{}).Observe(wide).Notified {
			t.Fatal("8001/32000 alarmed")
		}
		if !(&ThresholdState{}).Observe(baseUsage(8001)).Notified {
			t.Fatal("8001/16000 silent after model change case")
		}
	})

	t.Run("notification is deduped and re-armed at or below half", func(t *testing.T) {
		state := &ThresholdState{}
		first := state.Observe(baseUsage(8001))
		second := state.Observe(baseUsage(8001))
		if !first.Notified || second.Notified {
			t.Fatalf("dedupe failed: first=%v second=%v", first.Notified, second.Notified)
		}
		under := state.Observe(baseUsage(8000))
		if under.Notified {
			t.Fatal("at-threshold observation notified")
		}
		third := state.Observe(baseUsage(8001))
		if !third.Notified {
			t.Fatal("episode did not re-arm")
		}
	})

	t.Run("missing telemetry is CONTEXT_USAGE_UNKNOWN", func(t *testing.T) {
		u := baseUsage(100)
		u.Kind = "unknown"
		u.Method = ""
		d := (&ThresholdState{}).Observe(u)
		if d.Pass || !d.Unknown || !codes(d.Diagnostics)[DiagContextUnknown] {
			t.Fatalf("unknown usage treated as fit: %+v", d)
		}
	})

	t.Run("checkpoint restores the task", func(t *testing.T) {
		d := (&ThresholdState{}).Observe(baseUsage(8001))
		if d.Checkpoint == nil {
			t.Fatal("no checkpoint")
		}
		cp := *d.Checkpoint
		if cp.TaskID != "T03" || cp.StageID != "T03.1" || cp.Snapshot != "rev-1" {
			t.Fatalf("restore fields lost: %+v", cp)
		}
		if len(cp.Completed) != 1 || cp.Completed[0] != "schema" || len(cp.Remaining) != 1 || cp.Remaining[0] != "checks" {
			t.Fatalf("criteria lost: %+v", cp)
		}
	})

	t.Run("output reserve is checked against the whole window", func(t *testing.T) {
		u := baseUsage(1000)
		u.OutputReserve = 15000
		u.Safety = 1500
		d := (&ThresholdState{}).Observe(u)
		if d.Notified {
			t.Fatal("reserve failure raised the 50% alarm")
		}
		if d.Pass || !codes(d.Diagnostics)[DiagOutputReserve] {
			t.Fatalf("reserve not checked against the window: %+v", d)
		}
	})

	t.Run("missing output reserve is rejected", func(t *testing.T) {
		u := baseUsage(1000)
		u.OutputReserve = 0
		d := (&ThresholdState{}).Observe(u)
		if d.Pass || !codes(d.Diagnostics)[DiagMissingOutputReserve] {
			t.Fatalf("zero reserve accepted: %+v", d)
		}
	})

	t.Run("host growth consumes the input budget", func(t *testing.T) {
		over := baseUsage(0)
		over.Host = 5000
		over.Spec = 4000
		if !codes((&ThresholdState{}).Observe(over).Diagnostics)[DiagSplitRequired] {
			t.Fatal("grown host still fit")
		}
		fit := baseUsage(0)
		fit.Host = 5000
		fit.Spec = 2000
		fit.OutputReserve = 3000
		fit.Safety = 1500
		d := (&ThresholdState{}).Observe(fit)
		if !d.Pass {
			t.Fatalf("reduced spec did not fit after host growth: %+v", d)
		}
	})

	t.Run("spec overflow requires a split", func(t *testing.T) {
		u := baseUsage(100)
		u.Spec = 4501
		if !codes((&ThresholdState{}).Observe(u).Diagnostics)[DiagSplitRequired] {
			t.Fatal("spec above 4500 accepted")
		}
	})

	t.Run("history overflow requires a split", func(t *testing.T) {
		u := baseUsage(100)
		u.History = 1501
		if !codes((&ThresholdState{}).Observe(u).Diagnostics)[DiagSplitRequired] {
			t.Fatal("history above 1500 accepted")
		}
	})

	t.Run("missing type closure refuses before the request", func(t *testing.T) {
		u := baseUsage(1000)
		u.ClosureOK = false
		d := (&ThresholdState{}).Observe(u)
		if d.Pass || d.Action == "continue" || !codes(d.Diagnostics)[DiagTypeClosure] {
			t.Fatalf("missing closure was sent: %+v", d)
		}
		if d.PacketBytes != u.PacketBytes {
			t.Fatalf("packet was truncated: got %d want %d", d.PacketBytes, u.PacketBytes)
		}
	})

	t.Run("truncated packet is refused unchanged", func(t *testing.T) {
		u := baseUsage(1000)
		u.Truncated = true
		u.PacketBytes = 999
		d := (&ThresholdState{}).Observe(u)
		if d.PacketBytes != 999 || !codes(d.Diagnostics)[DiagRefusedTruncate] || d.Pass {
			t.Fatalf("truncate was accepted or rewritten: %+v", d)
		}
	})
}
