package analysis

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jedrz/changegraph/internal/definition"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

// Fragment is one semantic interpretation of a fact batch.
type Fragment struct {
	Graph review.Graph
}

// ValidatedFragment is a fragment whose graph structure passed review.ValidateStructure.
type ValidatedFragment struct {
	Graph review.Graph
}

// Validate returns the fragment when its graph structure is acceptable.
func (f Fragment) Validate() (ValidatedFragment, []review.Diagnostic) {
	diags := review.ValidateStructure(f.Graph)
	if len(diags) != 0 {
		return ValidatedFragment{}, diags
	}
	return ValidatedFragment{Graph: f.Graph}, nil
}

// Interpret turns validated facts into a graph fragment.
// The model does not invent intent without a review spec, and empty context stays unknown.
func (s *Service) Interpret(ctx context.Context, facts source.FactBatch, pkg ContextPackage, def definition.ReviewDefinition) (Fragment, error) {
	if err := ctx.Err(); err != nil {
		return Fragment{}, err
	}
	if s == nil || s.client == nil {
		return Fragment{}, fmt.Errorf("model client is required")
	}
	resp, err := s.client.Analyze(ctx, interpretRequest(facts, pkg, def))
	if err != nil {
		return Fragment{}, err
	}
	if resp.FinishReason != "" && resp.FinishReason != "stop" {
		return Fragment{}, ErrIncomplete
	}
	doc, err := parseInterpretation(resp.Content)
	if err != nil {
		return Fragment{}, err
	}
	return buildFragment(facts, pkg, def, doc), nil
}

func interpretRequest(facts source.FactBatch, pkg ContextPackage, def definition.ReviewDefinition) Request {
	body, err := json.Marshal(struct {
		Facts  []source.Fact               `json:"facts"`
		Policy definition.ReviewDefinition `json:"policy"`
	}{Facts: facts.Facts, Policy: def})
	if err != nil {
		body = []byte("{}")
	}
	return Request{
		AnalysisID: string(pkg.Snapshot.RepoID),
		MaxTokens:  3000,
		Schema:     interpretSchema,
		Messages: []Message{
			{Role: "system", Content: interpretSystem},
			{Role: "user", Content: string(body)},
		},
	}
}

const interpretSystem = "Return schema 1.0 interpretation JSON. Before is BASE and after is HEAD. Do not invent intent when no spec is present. Missing context is unknown. Unaffected requires analysis."

var interpretSchema = []byte(`{"type":"object","required":["schemaVersion","behavior"],"properties":{"schemaVersion":{"const":"1.0"}}}`)

type interpretation struct {
	SchemaVersion string            `json:"schemaVersion"`
	Behavior      interpretBehavior `json:"behavior"`
	Impact        interpretImpact   `json:"impact"`
	Question      interpretQuestion `json:"question"`
	Intent        interpretIntent   `json:"intent"`
}

type interpretBehavior struct {
	ID      string           `json:"id"`
	Title   string           `json:"title"`
	Summary string           `json:"summary"`
	Before  review.SourceRef `json:"before"`
	After   review.SourceRef `json:"after"`
}

type interpretImpact struct {
	Dimension string `json:"dimension"`
	Status    string `json:"status"`
	Rationale string `json:"rationale"`
}

type interpretQuestion struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
}

type interpretIntent struct {
	Title   string `json:"title"`
	Summary string `json:"summary"`
}

func parseInterpretation(content string) (interpretation, error) {
	if content == "" {
		return interpretation{}, fmt.Errorf("%w: empty content", ErrIncomplete)
	}
	var doc interpretation
	if err := json.Unmarshal([]byte(content), &doc); err != nil {
		return interpretation{}, fmt.Errorf("%w: %v", ErrIncomplete, err)
	}
	if doc.SchemaVersion != "" && doc.SchemaVersion != source.SchemaVersion {
		major := doc.SchemaVersion
		if len(major) > 0 && major[0] != '1' {
			return interpretation{}, fmt.Errorf("%w: schema %s", ErrIncomplete, doc.SchemaVersion)
		}
	}
	return doc, nil
}

func buildFragment(facts source.FactBatch, pkg ContextPackage, def definition.ReviewDefinition, doc interpretation) Fragment {
	snap := pkg.Snapshot
	if snap.RepoID == "" {
		snap = facts.Snapshot
	}
	known := hasAnalysisContext(facts, pkg)
	behavior := behaviorNode(doc.Behavior, pkg.Sources, snap, known)
	intent := intentNode(doc.Intent, def, snap, known)
	nodes := []review.Node{behavior, intent}
	var edges []review.Edge
	if intent.Provenance.Status != review.StatusUnknown {
		change := review.Node{
			ID:         "change",
			Type:       review.NodeTypeChange,
			Title:      def.ID,
			Provenance: agentProvenance(snap, review.StatusFact),
		}
		nodes = append(nodes, change)
		edges = append(edges, review.Edge{
			ID:         "intent-change",
			FromID:     intent.ID,
			Relation:   "motivates",
			ToID:       change.ID,
			Provenance: agentProvenance(snap, review.StatusHypothesis),
		})
	}
	if known && doc.Question.Title != "" {
		id := doc.Question.ID
		if id == "" {
			id = "question"
		}
		nodes = append(nodes, review.Node{
			ID:         review.NodeID(id),
			Type:       review.NodeTypeQuestion,
			Title:      doc.Question.Title,
			Summary:    doc.Question.Summary,
			Provenance: agentProvenance(snap, review.StatusHypothesis),
		})
	}
	graphID := def.ID
	if graphID == "" {
		graphID = "fragment"
	}
	return Fragment{Graph: review.Graph{
		SchemaVersion: source.SchemaVersion,
		GraphID:       review.GraphID(graphID),
		Snapshot:      snap,
		Nodes:         nodes,
		Edges:         edges,
		Assessments:   impactAssessments(doc.Impact, facts, known),
		Completeness:  "partial",
	}}
}

func behaviorNode(in interpretBehavior, sources []SourceSlice, snap review.SnapshotRef, known bool) review.Node {
	id := in.ID
	if id == "" {
		id = "behavior"
	}
	node := review.Node{
		ID:         review.NodeID(id),
		Type:       review.NodeTypeBehavior,
		Provenance: agentProvenance(snap, review.StatusUnknown),
	}
	if !known {
		return node
	}
	before, beforeOK := placeProjection(in.Before, review.SideBase, sources)
	after, afterOK := placeProjection(in.After, review.SideHead, sources)
	if !beforeOK || !afterOK {
		return node
	}
	node.Title = in.Title
	node.Summary = in.Summary
	node.Before = &before
	node.After = &after
	node.SourceRefs = []review.SourceRef{before, after}
	node.Provenance.Status = review.StatusHypothesis
	return node
}

func intentNode(in interpretIntent, def definition.ReviewDefinition, snap review.SnapshotRef, known bool) review.Node {
	node := review.Node{
		ID:         "intent",
		Type:       review.NodeTypeIntent,
		Provenance: agentProvenance(snap, review.StatusUnknown),
	}
	if !known || !hasSpec(def) {
		return node
	}
	node.Title = in.Title
	node.Summary = in.Summary
	node.Provenance.Status = review.StatusHypothesis
	return node
}

func placeProjection(ref review.SourceRef, want review.Side, sources []SourceSlice) (review.SourceRef, bool) {
	if ref.Path == "" {
		return review.SourceRef{}, false
	}
	adopt := ref.Side != want
	ref.Side = want
	got, code := matchSource(ref, sources, adopt)
	if code != "" || got.Side != want {
		return review.SourceRef{}, false
	}
	return got, true
}

func impactAssessments(in interpretImpact, facts source.FactBatch, known bool) []review.Assessment {
	dims := review.RequiredAssessmentDimensions()
	out := make([]review.Assessment, 0, len(dims))
	for _, dim := range dims {
		status := review.ImpactNotAnalyzed
		rationale := ""
		if !known {
			status = review.ImpactUnknown
		} else if string(dim) == in.Dimension {
			status, rationale = acceptedImpact(review.ImpactStatus(in.Status), in.Rationale, dimensionAnalyzed(dim, facts))
		}
		out = append(out, review.Assessment{Dimension: dim, Status: status, Rationale: rationale})
	}
	return out
}

func acceptedImpact(status review.ImpactStatus, rationale string, analyzed bool) (review.ImpactStatus, string) {
	switch status {
	case review.ImpactAffected:
		if analyzed {
			return review.ImpactAffected, rationale
		}
		return review.ImpactUnknown, ""
	case review.ImpactUnaffected:
		if analyzed {
			return review.ImpactUnaffected, rationale
		}
		return review.ImpactNotAnalyzed, ""
	case review.ImpactUnknown:
		return review.ImpactUnknown, ""
	default:
		return review.ImpactNotAnalyzed, ""
	}
}

func dimensionAnalyzed(dim review.AssessmentDimension, facts source.FactBatch) bool {
	switch dim {
	case review.DimBehavior:
		return hasKind(facts, "method") || hasKind(facts, "call") || hasKind(facts, "transaction")
	case review.DimData:
		return hasKind(facts, "entity") || hasKind(facts, "constraint") || hasKind(facts, "migration")
	case review.DimContracts:
		return hasKind(facts, "route") || hasKind(facts, "signature") || hasKind(facts, "consumer")
	default:
		return false
	}
}

func hasKind(facts source.FactBatch, kind string) bool {
	for _, f := range facts.Facts {
		if f.Kind == kind && f.Certainty == source.CertaintyFact && len(f.SourceRefs) > 0 {
			return true
		}
	}
	return false
}

func hasAnalysisContext(facts source.FactBatch, pkg ContextPackage) bool {
	if len(pkg.Sources) > 0 {
		return true
	}
	for _, f := range facts.Facts {
		if len(f.SourceRefs) > 0 {
			return true
		}
	}
	return false
}

func hasSpec(def definition.ReviewDefinition) bool {
	return def.ID != "" || len(def.Rules) > 0
}

func agentProvenance(snap review.SnapshotRef, status review.ProvenanceStatus) review.Provenance {
	return review.Provenance{
		AuthorKind:    review.AuthorAgent,
		AuthorID:      "analysis",
		CreatedAt:     time.Now().UTC(),
		SchemaVersion: source.SchemaVersion,
		Snapshot:      snap,
		Status:        status,
	}
}
