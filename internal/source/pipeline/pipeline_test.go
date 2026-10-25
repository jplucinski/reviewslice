//go:build cgo

package pipeline_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
	"github.com/jedrz/changegraph/internal/source/git"
	"github.com/jedrz/changegraph/internal/source/java"
	"github.com/jedrz/changegraph/internal/source/pipeline"
)

func TestT63Stage1(t *testing.T) {
	t.Run("catalog_and_dependencies", func(t *testing.T) {
		_, req := q14PipelineRequest(t)
		res, err := pipeline.CollectFacts(context.Background(), req)
		if err != nil {
			t.Fatalf("CollectFacts: %v", err)
		}
		jc, ok := res.Catalog.(*java.Catalog)
		if !ok {
			t.Fatalf("catalog type = %T", res.Catalog)
		}
		if _, err := jc.Lookup(review.SourceRef{Side: review.SideHead, Path: "src/Service.java"}); err != nil {
			t.Fatalf("lookup Service: %v", err)
		}
		if len(res.Dependencies.Edges) == 0 {
			t.Fatalf("expected resolved edges, got %#v", res.Dependencies)
		}
	})

	t.Run("source_boundary_java_catalog", func(t *testing.T) {
		_, req := q14PipelineRequest(t)
		res, err := pipeline.CollectFacts(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if res.Catalog == nil {
			t.Fatal("nil catalog")
		}
		if len(res.Facts.Facts) > 0 && res.Facts.Snapshot.RepoID == "" {
			t.Fatalf("facts missing snapshot: %#v", res.Facts)
		}
	})
}

func TestT63Stage2(t *testing.T) {
	t.Run("detector_families_reach_result", func(t *testing.T) {
		req := q63PipelineRequest(t)
		res, err := pipeline.CollectFacts(context.Background(), req)
		if err != nil {
			t.Fatalf("CollectFacts: %v", err)
		}
		if !hasFact(res.Facts, "transaction", "annotation") {
			t.Fatalf("missing spring transaction facts: %#v", res.Facts.Facts)
		}
		if !hasFact(res.Facts, "route", "http") {
			t.Fatalf("missing contract route facts: %#v", res.Facts.Facts)
		}
		if !hasFact(res.Facts, "constraint", "unique") {
			t.Fatalf("missing data constraint facts: %#v", res.Facts.Facts)
		}
		if len(res.Evidence) == 0 {
			t.Fatal("expected evidence import")
		}
	})
}

func TestCollectFacts(t *testing.T) {
	t.Run("integration_fixture_transaction_route_constraint_not_run", func(t *testing.T) {
		req := q63PipelineRequest(t)
		res, err := pipeline.CollectFacts(context.Background(), req)
		if err != nil {
			t.Fatalf("CollectFacts: %v", err)
		}
		if !hasFactSubject(res.Facts, "transaction", "com.example.Service.capture()") {
			t.Fatalf("transaction facts: %#v", res.Facts.Facts)
		}
		if !hasFact(res.Facts, "route", "http") {
			t.Fatalf("route facts: %#v", res.Facts.Facts)
		}
		if !hasFact(res.Facts, "constraint", "unique") {
			t.Fatalf("constraint facts: %#v", res.Facts.Facts)
		}
		var notRun bool
		for _, ev := range res.Evidence {
			if ev.ID == review.EvidenceID("com.example.ServiceTest.unexecuted") && ev.Outcome == review.OutcomeNotRun {
				notRun = true
			}
		}
		if !notRun {
			t.Fatalf("evidence = %#v", res.Evidence)
		}
	})

	t.Run("invalid_migration_path_skipped", func(t *testing.T) {
		req := q63PipelineRequest(t)
		req.Options.MigrationPaths = append(req.Options.MigrationPaths, "../outside.sql")
		if _, err := pipeline.CollectFacts(context.Background(), req); err != nil {
			t.Fatalf("CollectFacts: %v", err)
		}
	})

	t.Run("cancelled_context", func(t *testing.T) {
		req := q63PipelineRequest(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := pipeline.CollectFacts(ctx, req)
		if err == nil {
			t.Fatal("expected error")
		}
	})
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

func readFixture(name string) string {
	path := filepath.Join("..", "java", "testdata", "q14", name)
	b, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func hasFact(batch source.FactBatch, kind, valueType string) bool {
	for _, f := range batch.Facts {
		if f.Kind == kind && f.Value.Type == valueType {
			return true
		}
	}
	return false
}

func hasFactSubject(batch source.FactBatch, kind, subject string) bool {
	for _, f := range batch.Facts {
		if f.Kind == kind && f.Subject == subject {
			return true
		}
	}
	return false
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
