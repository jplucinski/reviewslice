package harness

import (
	"fmt"
	"strings"
)

const (
	runtimeSkillBuildContext      = "build-context"
	runtimeSkillExtractFacts      = "extract-facts"
	runtimeSkillInterpretChange   = "interpret-change"
	runtimeSkillVerifyAuthorGraph = "verify-author-graph"
	runtimeSkillAssessReviewGaps  = "assess-review-gaps"
)

// RuntimeRouteRequest selects one runtime skill and optional lens/policy overrides.
type RuntimeRouteRequest struct {
	Skill  string
	Lens   string
	Policy string
}

// RuntimeManifest is the single-skill package loaded before a model request.
type RuntimeManifest struct {
	Role            string
	Skill           string
	SkillFile       string
	PromptFile      string
	SchemaFile      string
	SchemaVersion   int
	Omissions       []string
	DenyHumanPassed bool
}

type runtimeSkillSpec struct {
	role   string
	prompt string
	schema string
}

var runtimeSkillCatalog = map[string]runtimeSkillSpec{
	runtimeSkillBuildContext: {
		role:   "Context Planner",
		prompt: "runtime/prompts/build-context.md",
		schema: "runtime/schemas/build-context.json",
	},
	runtimeSkillExtractFacts: {
		role:   "Fact Extractor",
		prompt: "runtime/prompts/extract-facts.md",
		schema: "runtime/schemas/extract-facts.json",
	},
	runtimeSkillInterpretChange: {
		role:   "Semantic Analyst",
		prompt: "runtime/prompts/interpret-change.md",
		schema: "runtime/schemas/interpret-change.json",
	},
	runtimeSkillVerifyAuthorGraph: {
		role:   "Graph Verifier",
		prompt: "runtime/prompts/verify-author-graph.md",
		schema: "runtime/schemas/verify-author-graph.json",
	},
	runtimeSkillAssessReviewGaps: {
		role:   "Review Summarizer",
		prompt: "runtime/prompts/assess-review-gaps.md",
		schema: "runtime/schemas/assess-review-gaps.json",
	},
}

var runtimeSkillOrder = []string{
	runtimeSkillBuildContext,
	runtimeSkillExtractFacts,
	runtimeSkillInterpretChange,
	runtimeSkillVerifyAuthorGraph,
	runtimeSkillAssessReviewGaps,
}

// RouteRuntime resolves lens/policy to one runtime role, prompt, schema, and explicit omissions.
func RouteRuntime(req RuntimeRouteRequest) (RuntimeManifest, error) {
	skill := strings.TrimSpace(req.Skill)
	if skill == "" {
		skill = skillForPolicy(strings.TrimSpace(req.Policy))
	}
	if skill == "" {
		return RuntimeManifest{}, fmt.Errorf("runtime skill is required")
	}
	spec, ok := runtimeSkillCatalog[skill]
	if !ok {
		return RuntimeManifest{}, fmt.Errorf("unknown runtime skill %q", skill)
	}
	prompt := spec.prompt
	if skill == runtimeSkillInterpretChange {
		if alt := interpretPromptForLens(strings.TrimSpace(req.Lens)); alt != "" {
			prompt = alt
		}
	}
	if _, ok := Permissions(spec.role); !ok {
		return RuntimeManifest{}, fmt.Errorf("unknown runtime role %q", spec.role)
	}
	return RuntimeManifest{
		Role:            spec.role,
		Skill:           skill,
		SkillFile:       skillFilePath(skill),
		PromptFile:      prompt,
		SchemaFile:      spec.schema,
		SchemaVersion:   1,
		Omissions:       omittedRuntimeSkills(skill),
		DenyHumanPassed: true,
	}, nil
}

func skillForPolicy(policy string) string {
	switch policy {
	case "author-graph", "verify-author":
		return runtimeSkillVerifyAuthorGraph
	case "gaps", "coverage-gaps":
		return runtimeSkillAssessReviewGaps
	case "facts":
		return runtimeSkillExtractFacts
	case "context", "planner":
		return runtimeSkillBuildContext
	default:
		return runtimeSkillInterpretChange
	}
}

func interpretPromptForLens(lens string) string {
	switch lens {
	case "behavior":
		return "runtime/prompts/interpret-behavior.md"
	case "contracts":
		return "runtime/prompts/interpret-contracts.md"
	case "data":
		return "runtime/prompts/interpret-data.md"
	default:
		return ""
	}
}

func skillFilePath(skill string) string {
	return ".agents/skills/" + skill + "/SKILL.md"
}

func omittedRuntimeSkills(active string) []string {
	var out []string
	for _, skill := range runtimeSkillOrder {
		if skill == active {
			continue
		}
		out = append(out, skillFilePath(skill))
	}
	return out
}

func RuntimeSkills() []string {
	out := make([]string, len(runtimeSkillOrder))
	copy(out, runtimeSkillOrder)
	return out
}
