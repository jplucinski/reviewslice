package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var developmentSkillNames = []string{
	"clarify-change",
	"write-review-spec",
	"split-work",
	"implement-task",
	"verify-contract",
	"review-diff",
	"diagnose-failure",
	"handoff-task",
	"qualify-release",
}

func TestT68Stage2(t *testing.T) {
	root := filepath.Join("..", "..")
	requiredSections := []string{
		"## Trigger",
		"## Required input",
		"## Steps",
		"## Output",
		"## Completion",
		"## Stop",
		"## Links",
	}

	t.Run("skill_bundle", func(t *testing.T) {
		dir := filepath.Join(root, ".agents", "skills")
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != len(developmentSkillNames) {
			t.Fatalf("skill dirs = %d, want %d", len(entries), len(developmentSkillNames))
		}
		for _, name := range developmentSkillNames {
			if _, err := os.Stat(filepath.Join(dir, name, "SKILL.md")); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
	})

	t.Run("skill_structure", func(t *testing.T) {
		for _, name := range developmentSkillNames {
			path := filepath.Join(".agents", "skills", name, "SKILL.md")
			body := readRepo(t, root, path)
			for _, section := range requiredSections {
				if !strings.Contains(body, section) {
					t.Fatalf("%s missing %s", name, section)
				}
			}
			steps := countNumberedSteps(body)
			if steps < 3 || steps > 7 {
				t.Fatalf("%s steps = %d, want 3-7", name, steps)
			}
			if !strings.Contains(body, "docs/SOURCES.md") {
				t.Fatalf("%s missing provenance link", name)
			}
			if !hasContractReference(body) {
				t.Fatalf("%s missing shared contract reference", name)
			}
			refDir := filepath.Join(root, ".agents", "skills", name, "references")
			refEntries, err := os.ReadDir(refDir)
			if err != nil || len(refEntries) == 0 {
				t.Fatalf("%s references: %v", name, err)
			}
		}
	})

	t.Run("routed_skills", func(t *testing.T) {
		text := readRepo(t, root, filepath.Join("harness", "role-permissions.yaml"))
		for _, skill := range skillsFromRoutes(text) {
			path := filepath.Join(root, ".agents", "skills", skill, "SKILL.md")
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("route skill %s: %v", skill, err)
			}
		}
	})
}

func TestT68Stage1(t *testing.T) {
	root := filepath.Join("..", "..")
	roles := []struct {
		name string
		file string
	}{
		{"Product Owner", "product-owner.md"},
		{"Tech Lead/Architect", "tech-lead.md"},
		{"Protocol Engineer", "protocol-engineer.md"},
		{"Go Engineer — analiza Java/Spring", "go-java-spring.md"},
		{"LLM/Harness Engineer", "llm-harness-engineer.md"},
		{"Backend/Storage Engineer", "backend-storage-engineer.md"},
		{"TUI/UX Engineer", "tui-ux-engineer.md"},
		{"Integration Engineer", "integration-engineer.md"},
		{"QA Automation Engineer", "qa-automation-engineer.md"},
		{"Security Reviewer", "security-reviewer.md"},
		{"Release/Operations Engineer", "release-operations-engineer.md"},
		{"Independent Reviewer", "independent-reviewer.md"},
	}

	t.Run("agents_one_role_per_package", func(t *testing.T) {
		body := readRepo(t, root, "AGENTS.md")
		if n := len(strings.Fields(body)); n > 600 {
			t.Fatalf("AGENTS.md has %d words", n)
		}
		if !strings.Contains(body, "jedną rolę") || !strings.Contains(body, "unknown_role") || !strings.Contains(body, "tool_rejected") {
			t.Fatal("AGENTS.md missing routing or explicit denial")
		}
	})

	t.Run("role_files", func(t *testing.T) {
		entries, err := os.ReadDir(filepath.Join(root, ".agents", "roles"))
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != len(roles) {
			t.Fatalf("role files = %d, want %d", len(entries), len(roles))
		}
		for _, role := range roles {
			body := readRepo(t, root, filepath.Join(".agents", "roles", role.file))
			if n := len(strings.Fields(body)); n > 500 {
				t.Fatalf("%s has %d words", role.file, n)
			}
			headings := 0
			for _, line := range strings.Split(body, "\n") {
				line = strings.TrimRight(line, "\r")
				if strings.HasPrefix(line, "# ") {
					headings++
					if strings.TrimPrefix(line, "# ") != role.name {
						t.Fatalf("%s heading = %q", role.file, line)
					}
				}
			}
			if headings != 1 {
				t.Fatalf("%s headings = %d", role.file, headings)
			}
		}
	})

	t.Run("permissions", func(t *testing.T) {
		grants := parseRoleGrants(readRepo(t, root, filepath.Join("harness", "role-permissions.yaml")))
		if len(grants) != len(roles) {
			t.Fatalf("yaml roles = %d", len(grants))
		}
		for _, role := range roles {
			fileGrant, ok := grants[role.name]
			if !ok {
				t.Fatalf("yaml missing %s", role.name)
			}
			catalog, ok := Permissions(role.name)
			if !ok {
				t.Fatalf("catalog missing %s", role.name)
			}
			if fileGrant.access != catalog.Access {
				t.Fatalf("%s access yaml=%s catalog=%s", role.name, fileGrant.access, catalog.Access)
			}
			if !sameStrings(fileGrant.tools, catalog.AllowedTools) {
				t.Fatalf("%s tools yaml=%v catalog=%v", role.name, fileGrant.tools, catalog.AllowedTools)
			}
		}
		reviewer := grants["Independent Reviewer"]
		if reviewer.access != accessRead || containsString(reviewer.tools, accessWrite) {
			t.Fatalf("reviewer grant = %+v", reviewer)
		}
	})

	t.Run("missing_permission_is_explicit", func(t *testing.T) {
		m := acceptedManifest()
		m.Role = "Independent Reviewer"
		m.AllowedPaths = []string{"docs"}
		m.AllowedTools = []string{accessRead, accessWrite}
		m.Subject.Paths = []string{"docs"}
		m.Subject.Tools = []string{accessWrite}
		var denied Diagnostic
		for _, d := range ValidateManifest(m) {
			if d.Code == DiagToolRejected {
				denied = d
			}
		}
		if denied.Code == "" || denied.Message == "" || denied.Path != accessWrite {
			t.Fatalf("write denial = %+v", ValidateManifest(m))
		}

		m.Role = "Wizard"
		m.AllowedTools = []string{accessRead}
		var unknown Diagnostic
		for _, d := range ValidateManifest(m) {
			if d.Code == DiagUnknownRole {
				unknown = d
			}
		}
		if unknown.Code == "" || unknown.Message == "" {
			t.Fatalf("unknown role = %+v", ValidateManifest(m))
		}
	})
}

type roleGrant struct {
	access string
	tools  []string
}

func parseRoleGrants(text string) map[string]roleGrant {
	out := map[string]roleGrant{}
	var name string
	var current roleGrant
	flush := func() {
		if name != "" {
			out[name] = current
		}
	}
	for _, line := range strings.Split(text, "\n") {
		trim := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trim, "- role:"):
			flush()
			name = strings.TrimSpace(strings.TrimPrefix(trim, "- role:"))
			current = roleGrant{}
		case strings.HasPrefix(trim, "access:"):
			current.access = strings.TrimSpace(strings.TrimPrefix(trim, "access:"))
		case strings.HasPrefix(trim, "tools:"):
			current.tools = bracketList(trim)
		}
	}
	flush()
	return out
}

func bracketList(line string) []string {
	start := strings.Index(line, "[")
	end := strings.Index(line, "]")
	if start < 0 || end < start {
		return nil
	}
	parts := strings.Split(line[start+1:end], ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func readRepo(t *testing.T, root, name string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func containsString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func countNumberedSteps(body string) int {
	start := strings.Index(body, "## Steps")
	if start < 0 {
		return 0
	}
	rest := body[start+len("## Steps"):]
	if end := strings.Index(rest, "\n## "); end >= 0 {
		rest = rest[:end]
	}
	count := 0
	for _, line := range strings.Split(rest, "\n") {
		line = strings.TrimSpace(line)
		if len(line) >= 2 && line[0] >= '1' && line[0] <= '9' && strings.HasPrefix(line[1:], ". ") {
			count++
		}
	}
	return count
}

func hasContractReference(body string) bool {
	for _, marker := range []string{"HANDOFF-CONTRACT", "CONTEXT-PROTOCOL", "GO-EXECUTION", "GO-DESIGN"} {
		if strings.Contains(body, marker) {
			return true
		}
	}
	return false
}

func skillsFromRoutes(text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, line := range strings.Split(text, "\n") {
		trim := strings.TrimSpace(line)
		if !strings.HasPrefix(trim, "- skill:") {
			continue
		}
		skill := strings.TrimSpace(strings.TrimPrefix(trim, "- skill:"))
		if skill != "" && !seen[skill] {
			seen[skill] = true
			out = append(out, skill)
		}
	}
	return out
}

type contextProfilesFile struct {
	SchemaVersion int                           `json:"schemaVersion"`
	Profiles      map[string]taskBudgetProfile  `json:"profiles"`
	Tasks         map[string]contextProfileTask `json:"tasks"`
}

type taskBudgetProfile struct {
	Window                      int     `json:"window"`
	HostReference               int     `json:"hostReference"`
	SpecAndHandoffs             int     `json:"specAndHandoffs"`
	Code                        int     `json:"code"`
	ToolHistory                 int     `json:"toolHistory"`
	Output                      int     `json:"output"`
	Safety                      int     `json:"safety"`
	HandoffSummariesMax         int     `json:"handoffSummariesMax"`
	CheckpointMax               int     `json:"checkpointMax"`
	MaxInputWindowRatio         float64 `json:"maxInputWindowRatio"`
	NotifyAboveInputWindowRatio float64 `json:"notifyAboveInputWindowRatio"`
	OnThresholdExceeded         string  `json:"onThresholdExceeded"`
	MeasurementMethod           string  `json:"measurementMethod"`
}

type contextProfileTask struct {
	Profile       string `json:"profile"`
	Manifest      string `json:"manifest"`
	ExecutionRole string `json:"executionRole"`
	TrialPacket   string `json:"trialPacket"`
	TrialStage    string `json:"trialStageId"`
}

type taskManifestFixture struct {
	TaskID       string              `json:"taskId"`
	Profile      string              `json:"profile"`
	Role         string              `json:"role"`
	AllowedPaths []string            `json:"allowedPaths"`
	Budget       taskBudgetProfile   `json:"budget"`
	Measurement  manifestMeasurement `json:"measurement"`
	Phases       []taskManifestPhase `json:"phases"`
}

type manifestMeasurement struct {
	Method                    string `json:"method"`
	IsEstimate                bool   `json:"isEstimate"`
	ModelTokenizer            any    `json:"modelTokenizer"`
	MaterializedRequestTokens any    `json:"materializedRequestTokens"`
}

type taskManifestPhase struct {
	ID                    string `json:"id"`
	Packet                string `json:"packet"`
	PacketEstimatedTokens int    `json:"packetEstimatedTokens"`
}

type trialEvidence struct {
	TaskID      string              `json:"taskId"`
	StageID     string              `json:"stageId"`
	Measurement manifestMeasurement `json:"measurement"`
	PeakRequest struct {
		CountedInput int `json:"countedInput"`
		Window       int `json:"window"`
		Host         int `json:"host"`
		Spec         int `json:"spec"`
		PacketBytes  int `json:"packetBytes"`
	} `json:"peakRequest"`
	Omissions  []string    `json:"omissions"`
	Checkpoint *Checkpoint `json:"checkpoint,omitempty"`
}

func repoRoot(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..")
}

func loadContextProfiles(t *testing.T, root string) contextProfilesFile {
	t.Helper()
	var out contextProfilesFile
	decodeRepoJSON(t, root, filepath.Join("harness", "context-profiles.json"), &out)
	return out
}

func loadTaskManifestFixture(t *testing.T, root, rel string) taskManifestFixture {
	t.Helper()
	var out taskManifestFixture
	decodeRepoJSON(t, root, rel, &out)
	return out
}

func decodeRepoJSON(t *testing.T, root, rel string, out any) {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, out); err != nil {
		t.Fatal(err)
	}
}

func estimateUTF8Tokens(text string) int {
	n := len([]byte(text))
	return (n + 2) / 3
}

func budgetsMatch(a, b taskBudgetProfile) bool {
	return a.Window == b.Window &&
		a.HostReference == b.HostReference &&
		a.SpecAndHandoffs == b.SpecAndHandoffs &&
		a.Code == b.Code &&
		a.ToolHistory == b.ToolHistory &&
		a.Output == b.Output &&
		a.Safety == b.Safety &&
		a.HandoffSummariesMax == b.HandoffSummariesMax &&
		a.CheckpointMax == b.CheckpointMax &&
		a.OnThresholdExceeded == b.OnThresholdExceeded
}

func manifestForFixture(task taskManifestFixture, profile taskBudgetProfile, specTokens int, role string) Manifest {
	if role == "" {
		role = task.Role
	}
	return Manifest{
		SchemaVersion: 1,
		TaskID:        task.TaskID,
		Role:          role,
		Snapshot:      Snapshot{Revision: "trial", TreeSHA256: repeatHash('d')},
		Goal:          "development bundle fixture",
		AllowedPaths:  task.AllowedPaths,
		AllowedTools:  []string{accessRead, accessWrite, accessCheck},
		ContractRefs: []ContractRef{{
			ArtifactID: task.TaskID + ":contract",
			Version:    1,
			SHA256:     repeatHash('e'),
		}},
		SourceRefs: []SourceRef{{
			Path:        task.AllowedPaths[0],
			Selector:    "symbol",
			ContentHash: repeatHash('f'),
		}},
		TokenEstimate: TokenEstimate{
			Method:          task.Measurement.Method,
			IsEstimate:      task.Measurement.IsEstimate,
			Host:            profile.HostReference,
			SpecAndHandoffs: specTokens,
			Code:            500,
			ToolHistory:     100,
			OutputReserve:   profile.Output,
			Safety:          profile.Safety,
			Window:          profile.Window,
		},
		Omissions:           []string{"chat history", "full parent task card"},
		RequiredChecks:      []CheckRef{{Name: task.TaskID + ":check:1", Command: "go test ./..."}},
		OutputSchemaVersion: 1,
		Subject: Subject{
			Paths: []string{task.AllowedPaths[0]},
			Tools: []string{accessRead, accessCheck},
		},
	}
}

const accessCheck = "check"

func validateFixtureAllowedPaths(t *testing.T, root string, taskID string) {
	t.Helper()
	profiles := loadContextProfiles(t, root)
	taskRef, ok := profiles.Tasks[taskID]
	if !ok {
		t.Fatalf("context-profiles missing %s", taskID)
	}
	profile := profiles.Profiles[taskRef.Profile]
	task := loadTaskManifestFixture(t, root, taskRef.Manifest)
	if task.Profile != taskRef.Profile {
		t.Fatalf("%s profile = %s, want %s", taskID, task.Profile, taskRef.Profile)
	}
	if !budgetsMatch(task.Budget, profile) {
		t.Fatalf("%s budget differs from profile %s", taskID, taskRef.Profile)
	}
	for _, phase := range task.Phases {
		packetPath := filepath.Join("docs", phase.Packet)
		if _, err := os.Stat(filepath.Join(root, packetPath)); err != nil {
			t.Fatalf("%s packet %s: %v", taskID, packetPath, err)
		}
	}
	m := manifestForFixture(task, profile, task.Phases[0].PacketEstimatedTokens, taskRef.ExecutionRole)
	if ds := ValidateManifest(m); len(ds) > 0 {
		t.Fatalf("%s manifest rejected: %+v", taskID, ds)
	}
}

func collectMarkdownLinks(body string) []string {
	var links []string
	for _, part := range strings.Split(body, "](") {
		if i := strings.Index(part, ")"); i >= 0 {
			link := strings.TrimSpace(part[:i])
			if link != "" && !strings.HasPrefix(link, "http") {
				links = append(links, link)
			}
		}
	}
	return links
}

func resolveRepoLink(root, baseFile, link string) string {
	link = strings.Split(link, "#")[0]
	if link == "" {
		return ""
	}
	if strings.HasPrefix(link, "/") {
		return filepath.Join(root, strings.TrimPrefix(link, "/"))
	}
	return filepath.Clean(filepath.Join(filepath.Dir(baseFile), link))
}

func TestDevelopmentBundle(t *testing.T) {
	root := repoRoot(t)
	profiles := loadContextProfiles(t, root)

	t.Run("profile_matches_T28", func(t *testing.T) {
		validateFixtureAllowedPaths(t, root, "T28")
	})

	t.Run("profile_matches_T40", func(t *testing.T) {
		validateFixtureAllowedPaths(t, root, "T40")
	})

	t.Run("allowed_paths_fixture_T28", func(t *testing.T) {
		task := loadTaskManifestFixture(t, root, profiles.Tasks["T28"].Manifest)
		perm, ok := Permissions(task.Role)
		if !ok {
			t.Fatalf("unknown role %q", task.Role)
		}
		for _, path := range task.AllowedPaths {
			if !pathAllowed(path, perm.AllowedPaths) {
				t.Fatalf("allowed path %q outside role grant", path)
			}
		}
	})

	t.Run("allowed_paths_fixture_T40", func(t *testing.T) {
		task := loadTaskManifestFixture(t, root, profiles.Tasks["T40"].Manifest)
		perm, ok := Permissions(task.Role)
		if !ok {
			t.Fatalf("unknown role %q", task.Role)
		}
		for _, path := range task.AllowedPaths {
			if !pathAllowed(path, perm.AllowedPaths) {
				t.Fatalf("allowed path %q outside role grant", path)
			}
		}
	})

	t.Run("routing_role_grants", func(t *testing.T) {
		for _, name := range developmentSkillNames {
			found := false
			for _, item := range roleCatalog {
				for _, route := range item.Routes {
					if route.Skill == name && route.Trigger != "" {
						found = true
						break
					}
				}
			}
			if !found {
				t.Fatalf("skill %s missing routed trigger", name)
			}
		}
	})

	t.Run("development_refs_resolve", func(t *testing.T) {
		for _, name := range developmentSkillNames {
			skillPath := filepath.Join(root, ".agents", "skills", name, "SKILL.md")
			body := readRepo(t, root, filepath.Join(".agents", "skills", name, "SKILL.md"))
			for _, link := range collectMarkdownLinks(body) {
				target := resolveRepoLink(root, skillPath, link)
				if target == "" {
					continue
				}
				if _, err := os.Stat(target); err != nil {
					t.Fatalf("%s broken link %q -> %s: %v", name, link, target, err)
				}
			}
			refPath := filepath.Join(root, ".agents", "skills", name, "references", "contracts.md")
			if _, err := os.Stat(refPath); err != nil {
				t.Fatalf("%s missing references/contracts.md: %v", name, err)
			}
		}
	})

	t.Run("T68_packet_without_history", func(t *testing.T) {
		taskRef := profiles.Tasks["T68"]
		task := loadTaskManifestFixture(t, root, taskRef.Manifest)
		profile := profiles.Profiles[taskRef.Profile]
		agents := readRepo(t, root, "AGENTS.md")
		packet := readRepo(t, root, taskRef.TrialPacket)
		specTokens := estimateUTF8Tokens(agents) + estimateUTF8Tokens(packet)
		if specTokens > profile.SpecAndHandoffs {
			t.Fatalf("starter packet spec estimate = %d, cap = %d", specTokens, profile.SpecAndHandoffs)
		}
		input := profile.HostReference + specTokens
		if input*2 > profile.Window {
			t.Fatalf("starter input = %d exceeds 50%% of %d without history", input, profile.Window)
		}
		m := manifestForFixture(task, profile, specTokens, taskRef.ExecutionRole)
		if ds := ValidateManifest(m); len(ds) > 0 {
			t.Fatalf("T68 trial manifest rejected: %+v", ds)
		}
	})
}

func TestT68Stage3(t *testing.T) {
	root := repoRoot(t)
	profiles := loadContextProfiles(t, root)
	taskRef := profiles.Tasks["T68"]
	profile := profiles.Profiles[taskRef.Profile]
	task := loadTaskManifestFixture(t, root, taskRef.Manifest)

	t.Run("trial_evidence", func(t *testing.T) {
		agents := readRepo(t, root, "AGENTS.md")
		packet := readRepo(t, root, taskRef.TrialPacket)
		host := profile.HostReference
		specTokens := estimateUTF8Tokens(agents + packet)
		packetBytes := len([]byte(agents)) + len([]byte(packet))
		counted := host + specTokens

		evidence := trialEvidence{
			TaskID:  task.TaskID,
			StageID: taskRef.TrialStage,
			Measurement: manifestMeasurement{
				Method:                    profile.MeasurementMethod,
				IsEstimate:                true,
				ModelTokenizer:            nil,
				MaterializedRequestTokens: nil,
			},
			Omissions: []string{"chat history", "full docs/tasks/T68.md", "prior model turns"},
		}
		evidence.PeakRequest.CountedInput = counted
		evidence.PeakRequest.Window = profile.Window
		evidence.PeakRequest.Host = host
		evidence.PeakRequest.Spec = specTokens
		evidence.PeakRequest.PacketBytes = packetBytes

		u := Usage{
			TaskID:        task.TaskID,
			StageID:       taskRef.TrialStage,
			Model:         "dev-16k-trial",
			Window:        profile.Window,
			Host:          host,
			Spec:          specTokens,
			OutputReserve: profile.Output,
			Safety:        profile.Safety,
			Kind:          "estimate",
			Method:        profile.MeasurementMethod,
			Snapshot:      "trial",
			Completed:     []string{"T68.1", "T68.2"},
			Remaining:     []string{"T68:check:1", "T68:check:2"},
			ClosureOK:     true,
			PacketBytes:   packetBytes,
		}
		counted = u.CountedInput()
		evidence.PeakRequest.CountedInput = counted
		d := (&ThresholdState{}).Observe(u)
		if counted <= profile.Window/2 {
			if d.Notified {
				t.Fatalf("trial packet should fit under threshold: %+v", d)
			}
		}
		if counted > profile.Window/2 && !d.Notified {
			t.Fatalf("expected checkpoint when over threshold: %+v", d)
		}
		evidence.Checkpoint = d.Checkpoint

		dir := t.TempDir()
		body, err := json.MarshalIndent(evidence, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "trial-evidence.json"), body, 0o644); err != nil {
			t.Fatal(err)
		}
		if evidence.Measurement.MaterializedRequestTokens != nil {
			t.Fatal("real tokenizer measurement must stay pending")
		}
		if evidence.PeakRequest.PacketBytes != packetBytes || evidence.PeakRequest.Window != profile.Window {
			t.Fatal("peak request evidence incomplete")
		}
		if len(evidence.Omissions) == 0 {
			t.Fatal("omissions must be explicit")
		}
	})

	t.Run("profiles_align_with_T68_manifest", func(t *testing.T) {
		if !budgetsMatch(task.Budget, profile) {
			t.Fatalf("T68 manifest budget != context profile")
		}
		if task.Measurement.Method != profile.MeasurementMethod {
			t.Fatalf("measurement method mismatch")
		}
	})
}
