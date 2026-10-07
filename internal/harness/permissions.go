package harness

import "strings"

const (
	accessWrite = "write"
	accessRead  = "read"
)

// RolePermissions is the routing grant for one known role.
type RolePermissions struct {
	Role         string
	Access       string
	AllowedPaths []string
	AllowedTools []string
	Routes       []Route
}

// Route is an explicit skill trigger and the paths that skill may touch.
type Route struct {
	Skill        string
	Trigger      string
	AllowedPaths []string
}

var (
	toolsWrite   = []string{"read", "write", "check"}
	toolsRead    = []string{"read", "check"}
	toolsRuntime = []string{"read", "retrieve"}

	pathsDocs    = []string{"docs"}
	pathsCode    = []string{"internal", "cmd", "evals", "docs"}
	pathsHarness = []string{"internal/harness", "harness", ".agents", "docs", "AGENTS.md"}
	pathsRead    = []string{"internal", "cmd", "evals", "docs", "harness", ".agents", "AGENTS.md"}
)

// Permissions returns the catalog entry for a role.
func Permissions(role string) (RolePermissions, bool) {
	for _, item := range roleCatalog {
		if item.Role == role {
			return item, true
		}
	}
	return RolePermissions{}, false
}

func route(skill, trigger string, paths []string) Route {
	return Route{Skill: skill, Trigger: trigger, AllowedPaths: paths}
}

var roleCatalog = []RolePermissions{
	{Role: "Product Owner", Access: accessRead, AllowedPaths: pathsDocs, AllowedTools: toolsRead, Routes: []Route{
		route("write-review-spec", "New requirement", pathsDocs),
	}},
	{Role: "Tech Lead/Architect", Access: accessWrite, AllowedPaths: pathsCode, AllowedTools: toolsWrite, Routes: []Route{
		route("clarify-change", "Unknown goal or conflicting requirements", pathsCode),
		route("split-work", "Task does not fit the packet", pathsCode),
		route("verify-contract", "Public port changed", pathsCode),
	}},
	{Role: "Protocol Engineer", Access: accessWrite, AllowedPaths: pathsCode, AllowedTools: toolsWrite, Routes: []Route{
		route("verify-contract", "Public port changed", pathsCode),
	}},
	{Role: "Go Engineer — analiza Java/Spring", Access: accessWrite, AllowedPaths: pathsCode, AllowedTools: toolsWrite, Routes: []Route{
		route("implement-task", "Task ready and a role is selected", pathsCode),
	}},
	{Role: "LLM/Harness Engineer", Access: accessWrite, AllowedPaths: pathsHarness, AllowedTools: toolsWrite, Routes: []Route{
		route("implement-task", "Task ready and a role is selected", pathsHarness),
		route("handoff-task", "Session change or checkpoint", pathsHarness),
	}},
	{Role: "Backend/Storage Engineer", Access: accessWrite, AllowedPaths: pathsCode, AllowedTools: toolsWrite, Routes: []Route{
		route("implement-task", "Task ready and a role is selected", pathsCode),
	}},
	{Role: "TUI/UX Engineer", Access: accessWrite, AllowedPaths: pathsCode, AllowedTools: toolsWrite, Routes: []Route{
		route("implement-task", "Task ready and a role is selected", pathsCode),
	}},
	{Role: "Integration Engineer", Access: accessWrite, AllowedPaths: pathsCode, AllowedTools: toolsWrite, Routes: []Route{
		route("implement-task", "Task ready and a role is selected", pathsCode),
	}},
	{Role: "QA Automation Engineer", Access: accessWrite, AllowedPaths: pathsCode, AllowedTools: toolsWrite, Routes: []Route{
		route("diagnose-failure", "Check is red", pathsCode),
	}},
	{Role: "Security Reviewer", Access: accessWrite, AllowedPaths: pathsRead, AllowedTools: toolsWrite, Routes: []Route{
		route("review-diff", "Task handed to review", pathsRead),
	}},
	{Role: "Release/Operations Engineer", Access: accessWrite, AllowedPaths: pathsRead, AllowedTools: toolsWrite, Routes: []Route{
		route("qualify-release", "Release candidate", pathsRead),
	}},
	{Role: "Independent Reviewer", Access: accessRead, AllowedPaths: pathsRead, AllowedTools: toolsRead, Routes: []Route{
		route("review-diff", "Task handed to review", pathsRead),
	}},
	{Role: "Context Planner", Access: accessRead, AllowedPaths: pathsRead, AllowedTools: toolsRuntime},
	{Role: "Fact Extractor", Access: accessRead, AllowedPaths: pathsRead, AllowedTools: toolsRuntime},
	{Role: "Semantic Analyst", Access: accessRead, AllowedPaths: pathsRead, AllowedTools: toolsRuntime},
	{Role: "Java Runtime Specialist", Access: accessRead, AllowedPaths: pathsRead, AllowedTools: toolsRuntime},
	{Role: "Contract/Data Specialist", Access: accessRead, AllowedPaths: pathsRead, AllowedTools: toolsRuntime},
	{Role: "Graph Verifier", Access: accessRead, AllowedPaths: pathsRead, AllowedTools: toolsRuntime},
	{Role: "Review Summarizer", Access: accessRead, AllowedPaths: pathsRead, AllowedTools: toolsRuntime},
}

func pathAllowed(path string, grants []string) bool {
	path = strings.TrimSuffix(strings.ReplaceAll(path, "\\", "/"), "/")
	for _, grant := range grants {
		grant = strings.TrimSuffix(strings.ReplaceAll(grant, "\\", "/"), "/")
		if path == grant || strings.HasPrefix(path, grant+"/") {
			return true
		}
	}
	return false
}

func toolAllowed(tool string, grants []string) bool {
	for _, grant := range grants {
		if tool == grant {
			return true
		}
	}
	return false
}
