package harness

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func exit0() *int {
	n := 0
	return &n
}

func acceptedHandoff() Handoff {
	return Handoff{
		SchemaVersion: 1,
		TaskID:        "T01",
		StageID:       "T01.1",
		Status:        "done",
		Snapshot:      Snapshot{Revision: "rev-1", TreeSHA256: repeatHash('a')},
		ChangedFiles:  []string{"go.mod"},
		PublicInterfacesChanged: []string{
			"module github.com/jedrz/changegraph",
		},
		CompletedAcceptanceCriteria: []string{"module builds"},
		ExecutedChecks: []ExecutedCheck{{
			Name:           "T01:check:1",
			Status:         "passed",
			ExitCode:       exit0(),
			Revision:       "rev-1",
			ArtifactRef:    "evidence/t01.txt",
			EvidenceURI:    "evidence/t01.txt",
			EvidenceSHA256: repeatHash('e'),
		}},
		RequiredCheckNames: []string{"T01:check:1"},
		UnresolvedItems:    []string{},
		NextAction:         "review",
		BudgetConsumed: TokenEstimate{
			Method:          "ceil(UTF-8 bytes/3)",
			IsEstimate:      true,
			Host:            100,
			SpecAndHandoffs: 100,
			Code:            100,
			ToolHistory:     10,
			OutputReserve:   3000,
			Safety:          1500,
			Window:          16000,
		},
		CheckpointID: "cp-1",
		Artifacts: []Artifact{{
			ID:              "T01:contract",
			Kind:            "contract",
			ContractVersion: 1,
			URI:             "go.mod",
			SHA256:          repeatHash('b'),
			Compatibility:   "initial",
			Requires:        []string{"T00"},
		}},
	}
}

func acceptedFacts() HostFacts {
	return HostFacts{
		ExpectedRevision: "rev-1",
		Files: map[string]FileState{
			"go.mod":           {Exists: true, SHA256: repeatHash('b')},
			"evidence/t01.txt": {Exists: true, SHA256: repeatHash('e')},
		},
		Producers: map[string]ProducerState{
			"T00": {Status: "done", Compatibility: "initial", ContractVersion: 1},
		},
	}
}

func handoffSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	path := filepath.Join("..", "..", "harness", "handoff.schema.json")
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("schema file: %v", err)
	}
	defer f.Close()
	doc, err := jsonschema.UnmarshalJSON(f)
	if err != nil {
		t.Fatalf("schema json: %v", err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("handoff.schema.json", doc); err != nil {
		t.Fatal(err)
	}
	sch, err := c.Compile("handoff.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	return sch
}

func TestHandoff(t *testing.T) {
	schema := handoffSchema(t)

	t.Run("schema accepts a document that fails a file check", func(t *testing.T) {
		doc := map[string]any{
			"schemaVersion":               1,
			"taskId":                      "T01",
			"stageId":                     "T01.1",
			"status":                      "done",
			"snapshot":                    map[string]any{"revision": "rev-1", "treeSha256": repeatHash('a')},
			"changedFiles":                []any{"go.mod"},
			"publicInterfacesChanged":     []any{"module"},
			"completedAcceptanceCriteria": []any{"module builds"},
			"executedChecks": []any{map[string]any{
				"name": "T01:check:1", "status": "passed", "exitCode": 0, "revision": "rev-1",
				"artifactRef": "evidence/t01.txt", "evidenceUri": "evidence/t01.txt", "evidenceSha256": repeatHash('e'),
			}},
			"requiredCheckNames": []any{"T01:check:1"},
			"unresolvedItems":    []any{},
			"nextAction":         "review",
			"budgetConsumed": map[string]any{
				"method": "ceil(UTF-8 bytes/3)", "isEstimate": true,
				"host": 100, "specAndHandoffs": 100, "code": 100, "toolHistory": 10,
				"outputReserve": 3000, "safety": 1500, "window": 16000,
			},
			"checkpointId": "cp-1",
			"artifacts": []any{map[string]any{
				"artifactId": "T01:contract", "kind": "contract", "contractVersion": 1,
				"uri": "missing.go", "sha256": repeatHash('b'), "compatibility": "initial",
			}},
		}
		if got := ValidateHandoffSchema(schema, doc); len(got) != 0 {
			t.Fatalf("schema rejected a structurally valid document: %+v", got)
		}
		h := acceptedHandoff()
		h.Artifacts[0].URI = "missing.go"
		facts := acceptedFacts()
		sem := ValidateHandoff(h, facts)
		if !codes(sem)[DiagMissingArtifact] {
			t.Fatalf("semantic check ignored the missing file: %+v", sem)
		}
		if codes(sem)[DiagSchema] {
			t.Fatal("semantic result used the schema code")
		}
	})

	t.Run("done without required check", func(t *testing.T) {
		h := acceptedHandoff()
		h.ExecutedChecks = nil
		if !codes(ValidateHandoff(h, acceptedFacts()))[DiagMissingRequiredCheck] {
			t.Fatal("done handoff without the required check was accepted")
		}
	})

	t.Run("stale revision", func(t *testing.T) {
		facts := acceptedFacts()
		facts.ExpectedRevision = "rev-2"
		if !codes(ValidateHandoff(acceptedHandoff(), facts))[DiagStale] {
			t.Fatal("stale revision accepted")
		}
	})

	t.Run("stale hash", func(t *testing.T) {
		facts := acceptedFacts()
		facts.Files["go.mod"] = FileState{Exists: true, SHA256: repeatHash('f')}
		if !codes(ValidateHandoff(acceptedHandoff(), facts))[DiagStale] {
			t.Fatal("stale hash accepted")
		}
	})

	t.Run("missing artifact", func(t *testing.T) {
		facts := acceptedFacts()
		delete(facts.Files, "go.mod")
		if !codes(ValidateHandoff(acceptedHandoff(), facts))[DiagMissingArtifact] {
			t.Fatal("missing artifact accepted")
		}
	})

	t.Run("duplicate id", func(t *testing.T) {
		h := acceptedHandoff()
		h.Artifacts = append(h.Artifacts, h.Artifacts[0])
		doc := map[string]any{
			"schemaVersion": 1, "taskId": "T01", "stageId": "T01.1", "status": "in_progress",
			"snapshot":                    map[string]any{"revision": "rev-1", "treeSha256": repeatHash('a')},
			"changedFiles":                []any{"go.mod"},
			"publicInterfacesChanged":     []any{},
			"completedAcceptanceCriteria": []any{},
			"executedChecks":              []any{},
			"requiredCheckNames":          []any{"T01:check:1"},
			"unresolvedItems":             []any{"open"},
			"nextAction":                  "continue",
			"budgetConsumed": map[string]any{
				"method": "ceil(UTF-8 bytes/3)", "isEstimate": true,
				"host": 1, "specAndHandoffs": 1, "code": 1, "toolHistory": 1,
				"outputReserve": 1, "safety": 1, "window": 16000,
			},
			"checkpointId": "cp-1",
			"artifacts": []any{
				map[string]any{"artifactId": "T01:contract", "kind": "contract", "contractVersion": 1, "uri": "go.mod", "sha256": repeatHash('b'), "compatibility": "initial"},
				map[string]any{"artifactId": "T01:contract", "kind": "contract", "contractVersion": 1, "uri": "go.mod", "sha256": repeatHash('b'), "compatibility": "initial"},
			},
		}
		if got := ValidateHandoffSchema(schema, doc); len(got) != 0 {
			t.Fatalf("schema treated duplicate ids as a schema error: %+v", got)
		}
		if !codes(ValidateHandoff(h, acceptedFacts()))[DiagDuplicateID] {
			t.Fatal("duplicate artifact id accepted")
		}
	})

	t.Run("breaking version", func(t *testing.T) {
		facts := acceptedFacts()
		facts.Producers["T00"] = ProducerState{Status: "done", Compatibility: "breaking", ContractVersion: 2}
		if !codes(ValidateHandoff(acceptedHandoff(), facts))[DiagBreakingVersion] {
			t.Fatal("breaking producer accepted")
		}
	})

	t.Run("planned prerequisite", func(t *testing.T) {
		facts := acceptedFacts()
		facts.Producers["T00"] = ProducerState{Status: "planned", Compatibility: "initial", ContractVersion: 1}
		if !codes(ValidateHandoff(acceptedHandoff(), facts))[DiagPlannedPrerequisite] {
			t.Fatal("planned prerequisite accepted")
		}
	})

	t.Run("complete handoff accepted", func(t *testing.T) {
		if got := ValidateHandoff(acceptedHandoff(), acceptedFacts()); len(got) != 0 {
			t.Fatalf("complete handoff rejected: %+v", got)
		}
	})
}
