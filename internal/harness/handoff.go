package harness

import "github.com/santhosh-tekuri/jsonschema/v6"

// ExecutedCheck is one runner result cited by a handoff.
type ExecutedCheck struct {
	Name           string `json:"name"`
	Status         string `json:"status"`
	ExitCode       *int   `json:"exitCode"`
	Revision       string `json:"revision"`
	ArtifactRef    string `json:"artifactRef"`
	EvidenceURI    string `json:"evidenceUri"`
	EvidenceSHA256 string `json:"evidenceSha256"`
}

// Artifact is one producer export listed on a handoff.
type Artifact struct {
	ID              string   `json:"artifactId"`
	Kind            string   `json:"kind"`
	ContractVersion int      `json:"contractVersion"`
	URI             string   `json:"uri"`
	SHA256          string   `json:"sha256"`
	Compatibility   string   `json:"compatibility"`
	Requires        []string `json:"requires,omitempty"`
}

// Handoff is the transfer record from HARNESS §7.
type Handoff struct {
	SchemaVersion               int             `json:"schemaVersion"`
	TaskID                      string          `json:"taskId"`
	StageID                     string          `json:"stageId"`
	Status                      string          `json:"status"`
	Snapshot                    Snapshot        `json:"snapshot"`
	ChangedFiles                []string        `json:"changedFiles"`
	PublicInterfacesChanged     []string        `json:"publicInterfacesChanged"`
	CompletedAcceptanceCriteria []string        `json:"completedAcceptanceCriteria"`
	ExecutedChecks              []ExecutedCheck `json:"executedChecks"`
	RequiredCheckNames          []string        `json:"requiredCheckNames"`
	UnresolvedItems             []string        `json:"unresolvedItems"`
	NextAction                  string          `json:"nextAction"`
	BudgetConsumed              TokenEstimate   `json:"budgetConsumed"`
	CheckpointID                string          `json:"checkpointId"`
	Artifacts                   []Artifact      `json:"artifacts"`
}

// FileState is a host-observed file. Schema validation does not read it.
type FileState struct {
	Exists bool
	SHA256 string
}

// ProducerState is a host-observed producer. Planned and breaking stay here, not in the schema.
type ProducerState struct {
	Status          string
	Compatibility   string
	ContractVersion int
}

// HostFacts are semantic inputs the host resolves outside JSON Schema.
type HostFacts struct {
	ExpectedRevision string
	Files            map[string]FileState
	Producers        map[string]ProducerState
}

// ValidateHandoffSchema checks only the JSON Schema. It does not look at files or producer status.
func ValidateHandoffSchema(schema *jsonschema.Schema, doc any) []Diagnostic {
	if schema == nil {
		return []Diagnostic{{Code: DiagSchema, Message: "schema is nil"}}
	}
	if err := schema.Validate(doc); err != nil {
		return []Diagnostic{{Code: DiagSchema, Message: err.Error()}}
	}
	return nil
}

// ValidateHandoff applies semantic and file checks. It does not compile a schema.
func ValidateHandoff(h Handoff, facts HostFacts) []Diagnostic {
	var out []Diagnostic
	seen := map[string]int{}
	for _, artifact := range h.Artifacts {
		seen[artifact.ID]++
		if seen[artifact.ID] == 2 {
			out = append(out, Diagnostic{Code: DiagDuplicateID, Path: artifact.ID, Message: "duplicate artifact id"})
		}
		file, ok := facts.Files[artifact.URI]
		switch {
		case !ok || !file.Exists:
			out = append(out, Diagnostic{Code: DiagMissingArtifact, Path: artifact.URI, Message: "artifact file is missing"})
		case file.SHA256 != artifact.SHA256:
			out = append(out, Diagnostic{Code: DiagStale, Path: artifact.URI, Message: "artifact hash does not match the file"})
		}
		if artifact.Compatibility == "breaking" {
			out = append(out, Diagnostic{Code: DiagBreakingVersion, Path: artifact.ID, Message: "breaking contract"})
		}
		for _, req := range artifact.Requires {
			producer, ok := facts.Producers[req]
			if !ok {
				continue
			}
			if producer.Status == "planned" {
				out = append(out, Diagnostic{Code: DiagPlannedPrerequisite, Path: req, Message: "prerequisite is planned"})
			}
			if producer.Compatibility == "breaking" {
				out = append(out, Diagnostic{Code: DiagBreakingVersion, Path: req, Message: "prerequisite contract is breaking"})
			}
		}
	}
	if facts.ExpectedRevision != "" && h.Snapshot.Revision != facts.ExpectedRevision {
		out = append(out, Diagnostic{Code: DiagStale, Path: "snapshot.revision", Message: "revision does not match the expected snapshot"})
	}
	if h.Status == "done" {
		byName := map[string]ExecutedCheck{}
		for _, check := range h.ExecutedChecks {
			byName[check.Name] = check
		}
		for _, name := range h.RequiredCheckNames {
			check, ok := byName[name]
			if !ok || check.Status != "passed" || check.ExitCode == nil || *check.ExitCode != 0 ||
				check.Revision != h.Snapshot.Revision || check.EvidenceURI == "" || check.EvidenceSHA256 == "" || check.ArtifactRef == "" {
				out = append(out, Diagnostic{Code: DiagMissingRequiredCheck, Path: name, Message: "done handoff is missing a passed required check"})
				continue
			}
			file, ok := facts.Files[check.EvidenceURI]
			switch {
			case !ok || !file.Exists:
				out = append(out, Diagnostic{Code: DiagMissingArtifact, Path: check.EvidenceURI, Message: "evidence file is missing"})
			case file.SHA256 != check.EvidenceSHA256:
				out = append(out, Diagnostic{Code: DiagStale, Path: check.EvidenceURI, Message: "evidence hash does not match the file"})
			}
		}
	}
	return out
}
