//go:build cgo

package analysis

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
	"github.com/jedrz/changegraph/internal/source/git"
	"github.com/jedrz/changegraph/internal/source/pipeline"
)

func TestContextBudget(t *testing.T) {
	t.Run("t63_spring_api_data_facts_and_refs", func(t *testing.T) {
		res := collectQ63(t)
		pkg, err := BuildContext(context.Background(), Task{
			AnalysisID: "q19-integration",
		}, res.Catalog, res.Facts, ProfileDev16K())
		if err != nil {
			t.Fatalf("BuildContext: %v", err)
		}
		if !sameFactBatch(res.Facts, pkg.Facts) {
			t.Fatalf("facts changed: %#v vs %#v", res.Facts.Facts, pkg.Facts.Facts)
		}
		if !hasFact(pkg.Facts, "transaction", "annotation") {
			t.Fatalf("missing spring fact: %#v", pkg.Facts.Facts)
		}
		if !hasFact(pkg.Facts, "route", "http") {
			t.Fatalf("missing api fact: %#v", pkg.Facts.Facts)
		}
		if !hasFact(pkg.Facts, "constraint", "unique") {
			t.Fatalf("missing data fact: %#v", pkg.Facts.Facts)
		}
		if len(pkg.Sources) == 0 {
			t.Fatal("expected source slices from fact refs")
		}
		if !refsPresent(pkg.Sources) {
			t.Fatalf("source refs missing: %#v", pkg.Sources)
		}
	})

	t.Run("sixteen_k_profile_fits", func(t *testing.T) {
		res := collectQ63(t)
		budget := ProfileDev16K()
		pkg, err := BuildContext(context.Background(), Task{AnalysisID: "q19-fit"}, res.Catalog, res.Facts, budget)
		if err != nil {
			t.Fatalf("BuildContext: %v", err)
		}
		tok := pkg.Manifest.Tokens
		if tok.Window != 16000 || tok.OutputReserve != 3000 {
			t.Fatalf("profile tokens: %#v", tok)
		}
		if tok.CountedWithTools > budget.Window {
			t.Fatalf("window exceeded: %d > %d", tok.CountedWithTools, budget.Window)
		}
		if tok.Method != EstimateMethod || !tok.IsEstimate {
			t.Fatalf("estimate metadata: %#v", tok)
		}
		if pkg.Manifest.Plan == PlanSplit && len(pkg.Manifest.Omissions) == 0 {
			t.Fatal("split plan requires explicit omissions")
		}
	})

	t.Run("lens_split_records_omissions", func(t *testing.T) {
		res := collectQ63(t)
		pkg, err := BuildContext(context.Background(), Task{
			AnalysisID: "q19-lens",
			Lens:       LensBehavior,
		}, res.Catalog, res.Facts, ProfileDev16K())
		if err != nil {
			t.Fatalf("BuildContext: %v", err)
		}
		if !hasFact(pkg.Facts, "transaction", "annotation") || !hasFact(pkg.Facts, "route", "http") || !hasFact(pkg.Facts, "constraint", "unique") {
			t.Fatal("deterministic facts must remain in the package")
		}
		if !hasOmissionReason(pkg.Manifest.Omissions, "split:symbol/lens:"+LensBehavior) {
			t.Fatalf("expected lens omissions: %#v", pkg.Manifest.Omissions)
		}
	})

	t.Run("two_hundred_file_diff_split", func(t *testing.T) {
		files := make([]source.File, 0, 200)
		paths := make([]string, 0, 200)
		for i := 0; i < 200; i++ {
			path := fmt.Sprintf("src/Gen%d.java", i)
			paths = append(paths, path)
			files = append(files, source.File{
				Path:        path,
				Side:        review.SideHead,
				ContentHash: fmt.Sprintf("hash-%d", i),
				Bytes:       []byte(fmt.Sprintf("class Gen%d {}", i)),
			})
		}
		catalog := source.NewMapCatalog(files...)
		facts := source.FactBatch{Snapshot: review.SnapshotRef{RepoID: review.RepoID("fixture")}}
		paths = append(paths, "src/extra.java")
		pkg, err := BuildContext(context.Background(), Task{
			AnalysisID:   "q19-200",
			ChangedPaths: paths,
		}, catalog, facts, ProfileDev16K())
		if err != nil {
			t.Fatalf("BuildContext: %v", err)
		}
		if pkg.Manifest.Plan != PlanSplit {
			t.Fatalf("plan = %q", pkg.Manifest.Plan)
		}
		if !hasOmissionReason(pkg.Manifest.Omissions, "split:symbol/lens") {
			t.Fatalf("missing split omissions: %#v", pkg.Manifest.Omissions)
		}
	})

	t.Run("tight_code_budget_omits_without_truncating_method", func(t *testing.T) {
		res := collectQ63(t)
		budget := ProfileDev16K()
		budget.CodeCap = 10
		pkg, err := BuildContext(context.Background(), Task{AnalysisID: "q19-tight"}, res.Catalog, res.Facts, budget)
		if err != nil {
			t.Fatalf("BuildContext: %v", err)
		}
		if !hasOmissionReason(pkg.Manifest.Omissions, "budget:code") {
			t.Fatalf("expected budget omissions: %#v", pkg.Manifest.Omissions)
		}
		for _, s := range pkg.Sources {
			if strings.Contains(s.Text, "\n") && len(s.Text) > 40 && s.Coverage == CoverageFragment {
				t.Fatalf("unexpected truncated fragment: %#v", s)
			}
		}
	})

	t.Run("missing_output_reserve_rejected", func(t *testing.T) {
		res := collectQ63(t)
		budget := ProfileDev16K()
		budget.OutputReserve = 0
		_, err := BuildContext(context.Background(), Task{AnalysisID: "q19-bad-budget"}, res.Catalog, res.Facts, budget)
		if err != ErrInvalidBudget {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("cancelled_context", func(t *testing.T) {
		res := collectQ63(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := BuildContext(ctx, Task{AnalysisID: "q19-cancel"}, res.Catalog, res.Facts, ProfileDev16K())
		if err == nil {
			t.Fatal("expected cancel error")
		}
	})
}

func collectQ63(t *testing.T) pipeline.Result {
	req := q63PipelineRequest(t)
	res, err := pipeline.CollectFacts(context.Background(), req)
	if err != nil {
		t.Fatalf("CollectFacts: %v", err)
	}
	return res
}

func sameFactBatch(a, b source.FactBatch) bool {
	if len(a.Facts) != len(b.Facts) {
		return false
	}
	for i := range a.Facts {
		if a.Facts[i].Kind != b.Facts[i].Kind ||
			a.Facts[i].Subject != b.Facts[i].Subject ||
			a.Facts[i].Value.Type != b.Facts[i].Value.Type {
			return false
		}
	}
	return true
}

func hasFact(batch source.FactBatch, kind, valueType string) bool {
	for _, f := range batch.Facts {
		if f.Kind == kind && f.Value.Type == valueType {
			return true
		}
	}
	return false
}

func refsPresent(slices []SourceSlice) bool {
	for _, s := range slices {
		if s.Ref.Path == "" || s.Ref.ContentHash == "" || s.Text == "" {
			return false
		}
	}
	return true
}

func hasOmissionReason(omissions []source.Omission, reason string) bool {
	for _, o := range omissions {
		if o.Reason == reason || strings.HasPrefix(o.Reason, reason) {
			return true
		}
	}
	return false
}

func q63PipelineRequest(t *testing.T) pipeline.Request {
	repo, base := q14PipelineRequest(t)
	commitFile(t, repo, "src/Api.java", `package com.example;

import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
public class Api {
    @GetMapping("/orders/{id}")
    public Order get() { return null; }
}
`, "api")
	commitFile(t, repo, "src/Order.java", `package com.example;

import jakarta.persistence.Entity;
import jakarta.persistence.Table;
import jakarta.persistence.UniqueConstraint;

@Entity
@Table(name = "orders", uniqueConstraints = @UniqueConstraint(columnNames = {"tenant_id"}))
public class Order {
    private Long id;
}
`, "order")
	commitFile(t, repo, "db/V1__orders.sql", "ALTER TABLE orders ADD COLUMN tenant_id BIGINT NOT NULL;", "migration")
	writeFile(t, repo, "src/Service.java", `package com.example;

import org.springframework.transaction.annotation.Transactional;
import com.example.Dep;

public class Service {
    @Transactional
    public void capture() { Dep.label(); }
}
`)
	gitCmd(t, repo, "add", "--", "src/Service.java")
	gitCmd(t, repo, "commit", "-m", "transactional capture")

	base.Repo = repo
	base.Revisions = git.RevisionRange{Base: "main", Head: "feature"}
	base.Options.MigrationPaths = []string{"db/V1__orders.sql"}
	base.EvidenceInputs = []source.EvidenceInput{{
		Discovered: []string{"com.example.ServiceTest.unexecuted"},
	}}
	return base
}

func q14PipelineRequest(t *testing.T) (string, pipeline.Request) {
	repo := newRepo(t)
	commitFile(t, repo, "src/Service.java", readFixture("Service.java"), "base service")
	commitFile(t, repo, "src/Dep.java", readFixture("Dep.java"), "dep")
	commitFile(t, repo, "src/ServiceTest.java", readFixture("ServiceTest.java"), "test")
	gitCmd(t, repo, "checkout", "-b", "feature")
	writeFile(t, repo, "src/Service.java", strings.Replace(readFixture("Service.java"), "void run()", "void run() { Dep.label(); }", 1))
	gitCmd(t, repo, "add", "--", "src/Service.java")
	gitCmd(t, repo, "commit", "-m", "call dep")

	return repo, pipeline.Request{
		Repo:      repo,
		Revisions: git.RevisionRange{Base: "main", Head: "feature"},
		Options: pipeline.Options{
			Profile: source.LanguageProfile{
				DependencyPaths: []string{"src/Dep.java", "src/ServiceTest.java"},
			},
		},
	}
}

func readFixture(name string) string {
	path := filepath.Join("..", "source", "java", "testdata", "q14", name)
	b, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func newRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	gitCmd(t, repo, "init", "-b", "main")
	gitCmd(t, repo, "config", "core.autocrlf", "false")
	gitCmd(t, repo, "config", "commit.gpgsign", "false")
	return repo
}

func commitFile(t *testing.T, repo, path, body, message string) {
	t.Helper()
	writeFile(t, repo, path, body)
	gitCmd(t, repo, "add", "--", path)
	gitCmd(t, repo, "commit", "-m", message)
}

func writeFile(t *testing.T, repo, path, body string) {
	t.Helper()
	full := filepath.Join(repo, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func gitCmd(t *testing.T, repo string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	cmd.Env = gitTestEnv(t)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func gitTestEnv(t *testing.T) []string {
	t.Helper()
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(cfg, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return append(os.Environ(),
		"GIT_CONFIG_GLOBAL="+cfg,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
}
