package harness

// Diagnostic is one schema or semantic finding. Code is stable for tests.
type Diagnostic struct {
	Code    string
	Path    string
	Message string
}

const (
	DiagUnknownRole          = "unknown_role"
	DiagPathRejected         = "path_rejected"
	DiagToolRejected         = "tool_rejected"
	DiagSplitRequired        = "split-required"
	DiagSchema               = "schema"
	DiagMissingRequiredCheck = "missing_required_check"
	DiagStale                = "stale"
	DiagMissingArtifact      = "missing_artifact"
	DiagDuplicateID          = "duplicate_id"
	DiagBreakingVersion      = "breaking_version"
	DiagPlannedPrerequisite  = "planned_prerequisite"
	DiagContextUnknown       = "CONTEXT_USAGE_UNKNOWN"
	DiagContextThreshold     = "context_threshold"
	DiagOutputReserve        = "output_reserve"
	DiagMissingOutputReserve = "missing_output_reserve"
	DiagTypeClosure          = "type_closure"
	DiagRefusedTruncate      = "refused_truncate"
	DiagOmissionsMissing     = "omissions_missing"
	DiagIncomplete           = "incomplete"
)

// Snapshot identifies the tree a manifest or handoff was built from.
type Snapshot struct {
	Revision   string `json:"revision"`
	TreeSHA256 string `json:"treeSha256"`
}

// SourceRef is one loaded locator. ContentHash is required for a complete package.
type SourceRef struct {
	Path        string `json:"path"`
	Selector    string `json:"selector"`
	ContentHash string `json:"contentHash"`
}

// ContractRef points at a producer export the packet actually loaded.
type ContractRef struct {
	ArtifactID string `json:"artifactId"`
	Version    int    `json:"version"`
	SHA256     string `json:"sha256"`
}

// CheckRef is a required check named by the task manifest.
type CheckRef struct {
	Name    string `json:"name"`
	Command string `json:"command"`
}

// TokenEstimate is a profile budget. Host is measured overhead, not a hard cap.
type TokenEstimate struct {
	Method          string `json:"method"`
	IsEstimate      bool   `json:"isEstimate"`
	Host            int    `json:"host"`
	SpecAndHandoffs int    `json:"specAndHandoffs"`
	Code            int    `json:"code"`
	ToolHistory     int    `json:"toolHistory"`
	OutputReserve   int    `json:"outputReserve"`
	Safety          int    `json:"safety"`
	Window          int    `json:"window"`
}

// InputTokens is host + spec + code + tool history.
func (e TokenEstimate) InputTokens() int {
	return e.Host + e.SpecAndHandoffs + e.Code + e.ToolHistory
}

// Subject is the proposed read/write/tool use checked against the manifest allowlist.
type Subject struct {
	Paths []string
	Tools []string
}

// Manifest is the context package declared in HARNESS §7.
type Manifest struct {
	SchemaVersion       int           `json:"schemaVersion"`
	TaskID              string        `json:"taskId"`
	Role                string        `json:"role"`
	Snapshot            Snapshot      `json:"snapshot"`
	Goal                string        `json:"goal"`
	AllowedPaths        []string      `json:"allowedPaths"`
	AllowedTools        []string      `json:"allowedTools"`
	ContractRefs        []ContractRef `json:"contractRefs"`
	SourceRefs          []SourceRef   `json:"sourceRefs"`
	TokenEstimate       TokenEstimate `json:"tokenEstimate"`
	Omissions           []string      `json:"omissions"`
	RequiredChecks      []CheckRef    `json:"requiredChecks"`
	OutputSchemaVersion int           `json:"outputSchemaVersion"`
	Subject             Subject       `json:"-"`
}

// ValidateManifest checks role, allowlists and the 16k budget.
// An empty diagnostic list means the package is accepted.
// Overflow yields split-required and does not rewrite the manifest.
func ValidateManifest(m Manifest) []Diagnostic {
	var out []Diagnostic
	if m.SchemaVersion != 1 || m.TaskID == "" || m.Goal == "" || m.OutputSchemaVersion < 1 ||
		m.Snapshot.Revision == "" || m.Snapshot.TreeSHA256 == "" ||
		len(m.AllowedPaths) == 0 || len(m.RequiredChecks) == 0 || len(m.SourceRefs) == 0 || len(m.ContractRefs) == 0 {
		out = append(out, Diagnostic{Code: DiagIncomplete, Message: "manifest is missing a required field"})
	}
	if m.Omissions == nil {
		out = append(out, Diagnostic{Code: DiagOmissionsMissing, Message: "omissions must be explicit"})
	}
	for _, ref := range m.SourceRefs {
		if ref.Path == "" || ref.ContentHash == "" {
			out = append(out, Diagnostic{Code: DiagIncomplete, Path: ref.Path, Message: "source ref missing content hash"})
		}
	}
	for _, check := range m.RequiredChecks {
		if check.Name == "" || check.Command == "" {
			out = append(out, Diagnostic{Code: DiagIncomplete, Path: check.Name, Message: "required check is incomplete"})
		}
	}

	perm, ok := Permissions(m.Role)
	if !ok {
		out = append(out, Diagnostic{Code: DiagUnknownRole, Path: m.Role, Message: "unknown role"})
	} else {
		for _, path := range m.AllowedPaths {
			if !pathAllowed(path, perm.AllowedPaths) {
				out = append(out, Diagnostic{Code: DiagPathRejected, Path: path, Message: "path outside role grant"})
			}
		}
		for _, tool := range m.AllowedTools {
			if !toolAllowed(tool, perm.AllowedTools) {
				out = append(out, Diagnostic{Code: DiagToolRejected, Path: tool, Message: "tool outside role grant"})
			}
		}
	}
	for _, path := range m.Subject.Paths {
		if !pathAllowed(path, m.AllowedPaths) {
			out = append(out, Diagnostic{Code: DiagPathRejected, Path: path, Message: "path outside manifest allowlist"})
		}
	}
	for _, tool := range m.Subject.Tools {
		if !toolAllowed(tool, m.AllowedTools) {
			out = append(out, Diagnostic{Code: DiagToolRejected, Path: tool, Message: "tool outside manifest allowlist"})
		}
	}

	est := m.TokenEstimate
	status := classifyBudget(est.InputTokens(), est.SpecAndHandoffs, est.Code, est.ToolHistory, est.OutputReserve, est.Safety, est.Window)
	if status.overHalf || status.overCap || status.overWindow || status.missingReserve || est.Window <= 0 {
		out = append(out, Diagnostic{Code: DiagSplitRequired, Message: "budget overflow requires a split"})
	}
	return out
}
