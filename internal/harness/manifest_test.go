package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func repeatHash(c byte) string {
	return strings.Repeat(string(c), 64)
}

func acceptedManifest() Manifest {
	return Manifest{
		SchemaVersion: 1,
		TaskID:        "T03",
		Role:          "LLM/Harness Engineer",
		Snapshot:      Snapshot{Revision: "rev-1", TreeSHA256: repeatHash('a')},
		Goal:          "validate a small context package",
		AllowedPaths:  []string{"internal/harness/manifest.go"},
		AllowedTools:  []string{"read", "write", "check"},
		ContractRefs: []ContractRef{{
			ArtifactID: "T01:contract",
			Version:    1,
			SHA256:     repeatHash('b'),
		}},
		SourceRefs: []SourceRef{{
			Path:        "go.mod",
			Selector:    "module",
			ContentHash: repeatHash('c'),
		}},
		TokenEstimate: TokenEstimate{
			Method:          "ceil(UTF-8 bytes/3)",
			IsEstimate:      true,
			Host:            100,
			SpecAndHandoffs: 200,
			Code:            200,
			ToolHistory:     50,
			OutputReserve:   3000,
			Safety:          1500,
			Window:          16000,
		},
		Omissions:           []string{},
		RequiredChecks:      []CheckRef{{Name: "T03:check:1", Command: "go test ./internal/harness"}},
		OutputSchemaVersion: 1,
		Subject: Subject{
			Paths: []string{"internal/harness/manifest.go"},
			Tools: []string{"check"},
		},
	}
}

func codes(ds []Diagnostic) map[string]bool {
	out := map[string]bool{}
	for _, d := range ds {
		out[d.Code] = true
	}
	return out
}

func TestManifest(t *testing.T) {
	t.Run("outside allowed path", func(t *testing.T) {
		m := acceptedManifest()
		m.Subject.Paths = []string{"cmd/changegraph/main.go"}
		got := codes(ValidateManifest(m))
		if !got[DiagPathRejected] {
			t.Fatalf("path outside allowlist accepted: %+v", ValidateManifest(m))
		}
	})

	t.Run("outside allowed tool", func(t *testing.T) {
		m := acceptedManifest()
		m.Subject.Tools = []string{"exec"}
		if !codes(ValidateManifest(m))[DiagToolRejected] {
			t.Fatal("tool outside allowlist accepted")
		}
	})

	t.Run("unknown role", func(t *testing.T) {
		m := acceptedManifest()
		m.Role = "Wizard"
		if !codes(ValidateManifest(m))[DiagUnknownRole] {
			t.Fatal("unknown role accepted")
		}
	})

	t.Run("budget overflow", func(t *testing.T) {
		m := acceptedManifest()
		m.TokenEstimate.SpecAndHandoffs = 9000
		got := codes(ValidateManifest(m))
		if !got[DiagSplitRequired] {
			t.Fatalf("overflow missing %s: %+v", DiagSplitRequired, ValidateManifest(m))
		}
	})

	t.Run("small package accepted", func(t *testing.T) {
		got := ValidateManifest(acceptedManifest())
		if len(got) != 0 {
			t.Fatalf("small package rejected: %+v", got)
		}
	})

	t.Run("schema accepts the small package", func(t *testing.T) {
		path := filepath.Join("..", "..", "harness", "context-manifest.schema.json")
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		doc, err := jsonschema.UnmarshalJSON(f)
		if err != nil {
			t.Fatal(err)
		}
		c := jsonschema.NewCompiler()
		if err := c.AddResource("context-manifest.schema.json", doc); err != nil {
			t.Fatal(err)
		}
		schema, err := c.Compile("context-manifest.schema.json")
		if err != nil {
			t.Fatal(err)
		}
		m := acceptedManifest()
		instance := map[string]any{
			"schemaVersion": 1,
			"taskId":        m.TaskID,
			"role":          m.Role,
			"snapshot": map[string]any{
				"revision":   m.Snapshot.Revision,
				"treeSha256": m.Snapshot.TreeSHA256,
			},
			"goal":         m.Goal,
			"allowedPaths": []any{m.AllowedPaths[0]},
			"allowedTools": []any{"read", "write", "check"},
			"contractRefs": []any{map[string]any{
				"artifactId": m.ContractRefs[0].ArtifactID,
				"version":    m.ContractRefs[0].Version,
				"sha256":     m.ContractRefs[0].SHA256,
			}},
			"sourceRefs": []any{map[string]any{
				"path":        m.SourceRefs[0].Path,
				"selector":    m.SourceRefs[0].Selector,
				"contentHash": m.SourceRefs[0].ContentHash,
			}},
			"tokenEstimate": map[string]any{
				"method": m.TokenEstimate.Method, "isEstimate": true,
				"host": 100, "specAndHandoffs": 200, "code": 200, "toolHistory": 50,
				"outputReserve": 3000, "safety": 1500, "window": 16000,
			},
			"omissions":           []any{},
			"requiredChecks":      []any{map[string]any{"name": "T03:check:1", "command": "go test ./internal/harness"}},
			"outputSchemaVersion": 1,
		}
		if err := schema.Validate(instance); err != nil {
			t.Fatal(err)
		}
		instance["extra"] = true
		if err := schema.Validate(instance); err == nil {
			t.Fatal("schema accepted an unknown field")
		}
	})

	t.Run("routing triggers", func(t *testing.T) {
		perm, ok := Permissions("LLM/Harness Engineer")
		if !ok {
			t.Fatal("known role missing from catalog")
		}
		var found bool
		for _, route := range perm.Routes {
			if route.Skill == "implement-task" && route.Trigger != "" && len(route.AllowedPaths) > 0 {
				found = true
			}
		}
		if !found {
			t.Fatalf("implement-task route missing trigger or paths: %+v", perm.Routes)
		}
	})
}
