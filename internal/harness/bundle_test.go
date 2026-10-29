package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
