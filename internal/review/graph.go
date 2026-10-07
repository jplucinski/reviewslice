package review

// NodeID identifies a node within one review graph.
type NodeID string

// EdgeID identifies an edge within one review graph.
type EdgeID string

// GraphID identifies a review graph instance for a snapshot.
type GraphID string

// NodeType is the canonical IR node classification (FR02).
type NodeType string

const (
	NodeTypeChange         NodeType = "change"
	NodeTypeIntent         NodeType = "intent"
	NodeTypeBehavior       NodeType = "behavior"
	NodeTypeInvariant      NodeType = "invariant"
	NodeTypeArchitecture   NodeType = "architecture"
	NodeTypeData           NodeType = "data"
	NodeTypeContract       NodeType = "contract"
	NodeTypeIntegration    NodeType = "integration"
	NodeTypeRuntime        NodeType = "runtime"
	NodeTypeImplementation NodeType = "implementation"
	NodeTypeEvidence       NodeType = "evidence"
	NodeTypeRisk           NodeType = "risk"
	NodeTypeQuestion       NodeType = "question"
	NodeTypeDecision       NodeType = "decision"
)

// CanonicalNodeTypes lists every FR02 node type in stable order.
func CanonicalNodeTypes() []NodeType {
	return []NodeType{
		NodeTypeChange,
		NodeTypeIntent,
		NodeTypeBehavior,
		NodeTypeInvariant,
		NodeTypeArchitecture,
		NodeTypeData,
		NodeTypeContract,
		NodeTypeIntegration,
		NodeTypeRuntime,
		NodeTypeImplementation,
		NodeTypeEvidence,
		NodeTypeRisk,
		NodeTypeQuestion,
		NodeTypeDecision,
	}
}

// Relation names a directed edge semantics between nodes.
type Relation string

// AssessmentDimension is one mandatory impact lens (CONTRACTS §2).
type AssessmentDimension string

const (
	DimBehavior     AssessmentDimension = "behavior"
	DimArchitecture AssessmentDimension = "architecture"
	DimData         AssessmentDimension = "data"
	DimContracts    AssessmentDimension = "contracts"
	DimIntegrations AssessmentDimension = "integrations"
	DimRuntime      AssessmentDimension = "runtime"
)

// RequiredAssessmentDimensions returns the six always-required dimensions.
func RequiredAssessmentDimensions() []AssessmentDimension {
	return []AssessmentDimension{
		DimBehavior,
		DimArchitecture,
		DimData,
		DimContracts,
		DimIntegrations,
		DimRuntime,
	}
}

// ImpactStatus describes assessed change impact (FR06).
type ImpactStatus string

const (
	ImpactAffected    ImpactStatus = "affected"
	ImpactUnaffected  ImpactStatus = "unaffected"
	ImpactUnknown     ImpactStatus = "unknown"
	ImpactNotAnalyzed ImpactStatus = "not_analyzed"
)

// Node is one typed vertex with optional before/after source projections.
type Node struct {
	ID         NodeID      `json:"id"`
	Type       NodeType    `json:"type"`
	Subtype    string      `json:"subtype,omitempty"`
	Title      string      `json:"title"`
	Summary    string      `json:"summary"`
	Before     *SourceRef  `json:"before,omitempty"`
	After      *SourceRef  `json:"after,omitempty"`
	Provenance Provenance  `json:"provenance"`
	SourceRefs []SourceRef `json:"sourceRefs"`
}

// Edge links two existing nodes.
type Edge struct {
	ID         EdgeID     `json:"id"`
	FromID     NodeID     `json:"fromId"`
	Relation   Relation   `json:"relation"`
	ToID       NodeID     `json:"toId"`
	Provenance Provenance `json:"provenance"`
}

// Assessment records impact along one required dimension.
type Assessment struct {
	Dimension  AssessmentDimension `json:"dimension"`
	Status     ImpactStatus        `json:"status"`
	Rationale  string              `json:"rationale"`
	SourceRefs []SourceRef         `json:"sourceRefs"`
}

// Graph is the versioned review IR for one snapshot.
type Graph struct {
	SchemaVersion string       `json:"schemaVersion"`
	GraphID       GraphID      `json:"graphId"`
	Snapshot      SnapshotRef  `json:"snapshot"`
	Nodes         []Node       `json:"nodes"`
	Edges         []Edge       `json:"edges"`
	Assessments   []Assessment `json:"assessments"`
	Completeness  string       `json:"completeness,omitempty"`
}

// Diagnostic is one structural finding from ValidateStructure.
type Diagnostic struct {
	Code    string
	Path    string
	Message string
}

const (
	DiagEdgeMissingEndpoint = "edge_missing_endpoint"
	DiagDuplicateNodeID     = "duplicate_node_id"
	DiagBeforeNotBase       = "before_not_base"
	DiagAfterNotHead        = "after_not_head"
	DiagIntentUnsettled     = "intent_unsettled"
	DiagMissingAssessment   = "missing_assessment_dimension"
)

// IntentProvenance returns the intent node status, or UNKNOWN when no intent exists.
func (g Graph) IntentProvenance() ProvenanceStatus {
	for _, n := range g.Nodes {
		if n.Type == NodeTypeIntent {
			return n.Provenance.Status
		}
	}
	return StatusUnknown
}

// ValidateStructure checks graph shape: node IDs, edge endpoints, projection sides,
// intent epistemics, and required assessment dimensions.
func ValidateStructure(g Graph) []Diagnostic {
	var out []Diagnostic

	seen := make(map[NodeID]int, len(g.Nodes))
	for i, n := range g.Nodes {
		if prev, ok := seen[n.ID]; ok {
			out = append(out, Diagnostic{
				Code:    DiagDuplicateNodeID,
				Path:    nodePath(i),
				Message: "duplicate node id " + string(n.ID) + " also at nodes[" + itoa(prev) + "]",
			})
			continue
		}
		seen[n.ID] = i

		if n.Before != nil && n.Before.Side != SideBase {
			out = append(out, Diagnostic{
				Code:    DiagBeforeNotBase,
				Path:    nodePath(i) + ".before",
				Message: "before projection must use side BASE",
			})
		}
		if n.After != nil && n.After.Side != SideHead {
			out = append(out, Diagnostic{
				Code:    DiagAfterNotHead,
				Path:    nodePath(i) + ".after",
				Message: "after projection must use side HEAD",
			})
		}
		if n.Type == NodeTypeIntent && n.Provenance.Status != StatusUnknown && !intentHasTaskOrSpec(g, n.ID) {
			out = append(out, Diagnostic{
				Code:    DiagIntentUnsettled,
				Path:    nodePath(i),
				Message: "intent without linked task or spec must be marked UNKNOWN",
			})
		}
	}

	index := make(map[NodeID]NodeType, len(g.Nodes))
	for _, n := range g.Nodes {
		index[n.ID] = n.Type
	}
	for i, e := range g.Edges {
		if _, ok := index[e.FromID]; !ok {
			out = append(out, Diagnostic{
				Code:    DiagEdgeMissingEndpoint,
				Path:    edgePath(i) + ".fromId",
				Message: "missing from node " + string(e.FromID),
			})
		}
		if _, ok := index[e.ToID]; !ok {
			out = append(out, Diagnostic{
				Code:    DiagEdgeMissingEndpoint,
				Path:    edgePath(i) + ".toId",
				Message: "missing to node " + string(e.ToID),
			})
		}
	}

	present := make(map[AssessmentDimension]bool, len(g.Assessments))
	for _, a := range g.Assessments {
		present[a.Dimension] = true
	}
	for _, dim := range RequiredAssessmentDimensions() {
		if !present[dim] {
			out = append(out, Diagnostic{
				Code:    DiagMissingAssessment,
				Path:    "assessments",
				Message: "missing dimension " + string(dim),
			})
		}
	}

	return out
}

func intentHasTaskOrSpec(g Graph, intentID NodeID) bool {
	for _, e := range g.Edges {
		if e.FromID != intentID {
			continue
		}
		target, ok := nodeType(g, e.ToID)
		if !ok {
			continue
		}
		if target == NodeTypeChange || target == NodeTypeContract || target == NodeTypeDecision {
			return true
		}
	}
	return false
}

func nodeType(g Graph, id NodeID) (NodeType, bool) {
	for _, n := range g.Nodes {
		if n.ID == id {
			return n.Type, true
		}
	}
	return "", false
}

func nodePath(i int) string { return "nodes[" + itoa(i) + "]" }
func edgePath(i int) string { return "edges[" + itoa(i) + "]" }

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [20]byte
	pos := len(b)
	n := i
	for n > 0 {
		pos--
		b[pos] = byte('0' + n%10)
		n /= 10
	}
	return string(b[pos:])
}
