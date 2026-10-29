package harness

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/analysis"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

func TestT24Stage1(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "acme/repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	ref := review.SourceRef{Snapshot: snap, Side: review.SideHead, Path: "src/Main.java", ContentHash: "c1"}
	agent := review.Provenance{
		AuthorKind:    review.AuthorAgent,
		AuthorID:      "runtime",
		CreatedAt:     time.Now().UTC(),
		SchemaVersion: source.SchemaVersion,
		Snapshot:      snap,
		Status:        review.StatusHypothesis,
	}
	assessments := make([]review.Assessment, 0, len(review.RequiredAssessmentDimensions()))
	for _, dim := range review.RequiredAssessmentDimensions() {
		assessments = append(assessments, review.Assessment{Dimension: dim, Status: review.ImpactNotAnalyzed})
	}

	t.Run("merge_contract_fixture", func(t *testing.T) {
		node := review.Node{
			ID: "behavior-1", Type: review.NodeTypeBehavior, Title: "Refund", Summary: "partial",
			SourceRefs: []review.SourceRef{ref}, Provenance: agent,
		}
		current := review.Graph{
			SchemaVersion: source.SchemaVersion,
			GraphID:       "session",
			Snapshot:      snap,
			Nodes:         []review.Node{node},
			Assessments:   assessments,
		}
		frag := analysis.ValidatedFragment{Graph: review.Graph{
			SchemaVersion: source.SchemaVersion,
			Snapshot:      snap,
			Nodes:         []review.Node{node},
			Assessments:   assessments,
		}}
		got, err := analysis.Merge(current, []analysis.ValidatedFragment{frag})
		if err != nil {
			t.Fatal(err)
		}
		if got.DedupedClaims != 1 {
			t.Fatalf("deduped = %d", got.DedupedClaims)
		}
	})

	t.Run("human_passed_guard", func(t *testing.T) {
		human := agent
		human.AuthorKind = review.AuthorHuman
		frag := analysis.ValidatedFragment{Graph: review.Graph{
			SchemaVersion: source.SchemaVersion,
			Snapshot:      snap,
			Nodes:         []review.Node{{ID: "bad", Type: review.NodeTypeDecision, Provenance: human}},
		}}
		_, err := analysis.Merge(review.Graph{SchemaVersion: source.SchemaVersion, Snapshot: snap}, []analysis.ValidatedFragment{frag})
		if !errors.Is(err, analysis.ErrForgedHuman) {
			t.Fatalf("human guard = %v", err)
		}
	})
}

func TestRuntimeRouting(t *testing.T) {
	root := repoRoot(t)

	t.Run("build_context_planner", func(t *testing.T) {
		got, err := RouteRuntime(RuntimeRouteRequest{Skill: runtimeSkillBuildContext})
		if err != nil {
			t.Fatal(err)
		}
		if got.Role != "Context Planner" || got.Skill != runtimeSkillBuildContext {
			t.Fatalf("plan = %+v", got)
		}
		assertRuntimeFiles(t, root, got)
	})

	t.Run("interpret_lens_contracts", func(t *testing.T) {
		got, err := RouteRuntime(RuntimeRouteRequest{Skill: runtimeSkillInterpretChange, Lens: "contracts"})
		if err != nil {
			t.Fatal(err)
		}
		if got.PromptFile != "runtime/prompts/interpret-contracts.md" {
			t.Fatalf("prompt = %q", got.PromptFile)
		}
		if got.Role != "Semantic Analyst" {
			t.Fatalf("role = %q", got.Role)
		}
	})

	t.Run("author_graph_policy", func(t *testing.T) {
		got, err := RouteRuntime(RuntimeRouteRequest{Policy: "author-graph"})
		if err != nil {
			t.Fatal(err)
		}
		if got.Skill != runtimeSkillVerifyAuthorGraph || got.Role != "Graph Verifier" {
			t.Fatalf("plan = %+v", got)
		}
	})

	t.Run("single_skill_omissions", func(t *testing.T) {
		got, err := RouteRuntime(RuntimeRouteRequest{Skill: runtimeSkillExtractFacts})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Omissions) != len(RuntimeSkills())-1 {
			t.Fatalf("omissions = %d", len(got.Omissions))
		}
		for _, path := range got.Omissions {
			if path == got.SkillFile {
				t.Fatalf("active skill listed in omissions: %s", path)
			}
		}
	})

	t.Run("schema_forbids_human_passed", func(t *testing.T) {
		for _, skill := range RuntimeSkills() {
			spec := runtimeSkillCatalog[skill]
			body := readRepo(t, root, spec.schema)
			if !strings.Contains(body, "HUMAN") || !strings.Contains(body, "PASSED") {
				t.Fatalf("%s schema missing forbids", spec.schema)
			}
		}
		got, err := RouteRuntime(RuntimeRouteRequest{Skill: runtimeSkillBuildContext})
		if err != nil {
			t.Fatal(err)
		}
		if !got.DenyHumanPassed {
			t.Fatal("manifest must deny human/passed injection")
		}
	})
}

func TestT24Stage2(t *testing.T) {
	root := repoRoot(t)
	requiredSections := []string{"## Trigger", "## Required input", "## Steps", "## Output", "## Completion", "## Stop", "## Links"}

	t.Run("runtime_skill_bundle", func(t *testing.T) {
		skills := RuntimeSkills()
		dir := filepath.Join(root, ".agents", "skills")
		for _, skill := range skills {
			path := filepath.Join(dir, skill, "SKILL.md")
			if _, err := os.Stat(path); err != nil {
				t.Fatal(err)
			}
			body := readRepo(t, root, filepath.Join(".agents", "skills", skill, "SKILL.md"))
			for _, section := range requiredSections {
				if !strings.Contains(body, section) {
					t.Fatalf("%s missing %s", skill, section)
				}
			}
		}
	})

	t.Run("routing_bundle", func(t *testing.T) {
		got, err := RouteRuntime(RuntimeRouteRequest{Policy: "gaps"})
		if err != nil {
			t.Fatal(err)
		}
		if got.Skill != runtimeSkillAssessReviewGaps {
			t.Fatalf("skill = %q", got.Skill)
		}
		assertRuntimeFiles(t, root, got)
	})

	t.Run("stage1_checkpoint", func(t *testing.T) {
		if testing.Short() {
			t.Skip("covered by TestT24Stage1")
		}
	})
}

func assertRuntimeFiles(t *testing.T, root string, plan RuntimeManifest) {
	t.Helper()
	for _, rel := range []string{plan.SkillFile, plan.PromptFile, plan.SchemaFile} {
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
	}
	if !plan.DenyHumanPassed {
		t.Fatal("DenyHumanPassed=false")
	}
}
