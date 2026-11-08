package qualification_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jedrz/changegraph/evals/qualification"
)

func TestT56Stage1(t *testing.T) {
	t.Run("security_report", func(t *testing.T) {
		report, err := qualification.QualifySecurity(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if report.Kind != "security" {
			t.Fatalf("kind %s", report.Kind)
		}
		if report.Provenance != "stale" || report.JobState != "INTERRUPTED" || report.BudgetStatus != "partial" {
			t.Fatalf("preserved provenance %s job %s budget %s", report.Provenance, report.JobState, report.BudgetStatus)
		}
		if report.IncludesSecrets || report.IncludesCode || report.Sent {
			t.Fatalf("report leaked code, secrets, or a sent bundle: %+v", report)
		}
		body, err := json.Marshal(report)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(body), "sk-q54doctorkanary") || strings.Contains(string(body), "\x1b") {
			t.Fatalf("security report leaked a secret or escape: %s", body)
		}
		for _, batch := range []string{"paths", "secrets", "injection", "provenance", "ansi_xml"} {
			t.Run(batch, func(t *testing.T) {
				got, ok := report.Case(batch)
				if !ok || !got.Blocked {
					t.Fatalf("batch %+v", got)
				}
			})
		}
	})

	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := qualification.QualifySecurity(ctx); err == nil {
			t.Fatal("expected context error")
		}
	})
}

func TestT56Stage2(t *testing.T) {
	report, err := qualification.QualifyPerformance(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if report.Kind != "performance" || report.Seed != "q56-perf-1" || len(report.FixtureHash) != 64 {
		t.Fatalf("report kind %s seed %s hash %s", report.Kind, report.Seed, report.FixtureHash)
	}
	if report.Provenance != "UNKNOWN" || report.Assessment != "unknown" || report.Completeness != "partial" {
		t.Fatalf("epistemics provenance %s assessment %s completeness %s", report.Provenance, report.Assessment, report.Completeness)
	}
	if report.Profile.Nodes != 10000 || report.Profile.Edges != 30000 || report.Profile.PageSize != 100 || report.Profile.Samples != 30 {
		t.Fatalf("profile %+v", report.Profile)
	}
	order := []struct{ name, phase string }{
		{"get_view", "cold"},
		{"get_view", "warm"},
		{"key_response", ""},
		{"collect", ""},
		{"memory", ""},
	}
	var prev time.Time
	for _, item := range order {
		got, ok := report.Metric(item.name, item.phase)
		if !ok || !got.Meets {
			t.Fatalf("metric %s %s %+v", item.name, item.phase, got)
		}
		if !prev.IsZero() && got.Started.Before(prev) {
			t.Fatalf("meter %s overlapped the previous one", item.name)
		}
		prev = got.Started
	}
	cold, _ := report.Metric("get_view", "cold")
	warm, _ := report.Metric("get_view", "warm")
	if cold.CacheHitRatio != 0 || warm.CacheHitRatio != 1 || cold.MaxContext != 100 || warm.Requests != 30 {
		t.Fatalf("view cold %+v warm %+v", cold, warm)
	}
	if cold.P95 > cold.Limit || cold.Limit != 200*time.Millisecond || cold.P95 < cold.P50 {
		t.Fatalf("view budget %+v", cold)
	}
	key, _ := report.Metric("key_response", "")
	if key.Provider <= key.P95 || key.Domain != key.P95 || key.Limit != 100*time.Millisecond {
		t.Fatalf("key %+v", key)
	}
	collect, _ := report.Metric("collect", "")
	if collect.NetworkFetches != 0 || collect.Provider != 0 || collect.Limit != 30*time.Second || report.Profile.CollectPaths < 1 {
		t.Fatalf("collect %+v paths %d", collect, report.Profile.CollectPaths)
	}
	mem, _ := report.Metric("memory", "")
	if mem.PeakBytes == 0 || mem.PeakBytes > mem.MemoryLimit || mem.MemoryLimit != 1<<30 {
		t.Fatalf("memory %+v", mem)
	}
	for _, name := range []string{"agent_tui", "disk_pressure"} {
		got, ok := report.Scenario(name)
		if !ok || !got.Separate || !got.OK {
			t.Fatalf("scenario %+v", got)
		}
	}
	for _, metric := range report.Metrics {
		if metric.Name == "agent_tui" || metric.Name == "disk_pressure" {
			t.Fatalf("scenario %s was recorded as a meter", metric.Name)
		}
	}
	if !report.CommitKept || !report.StorageWriteFailed {
		t.Fatalf("commit kept %v write failed %v", report.CommitKept, report.StorageWriteFailed)
	}
}

func TestPerformance(t *testing.T) {
	t.Run("security", func(t *testing.T) {
		report, err := qualification.QualifySecurity(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if report.Provenance != "stale" || report.JobState != "INTERRUPTED" || report.BudgetStatus != "partial" {
			t.Fatalf("preserved provenance %s job %s budget %s", report.Provenance, report.JobState, report.BudgetStatus)
		}
		if report.IncludesSecrets || report.IncludesCode || report.Sent {
			t.Fatalf("report leaked code, secrets, or a sent bundle: %+v", report)
		}
		for _, batch := range []string{"paths", "secrets", "injection", "provenance", "ansi_xml"} {
			t.Run(batch, func(t *testing.T) {
				got, ok := report.Case(batch)
				if !ok || !got.Blocked {
					t.Fatalf("batch %+v", got)
				}
			})
		}
	})

	t.Run("cancelled", func(t *testing.T) {
		if _, err := qualification.QualifyPerformance(nil); err == nil {
			t.Fatal("expected context error")
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := qualification.QualifyPerformance(ctx); err == nil {
			t.Fatal("expected context error")
		}
	})

	report, err := qualification.QualifyPerformance(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	t.Run("profile", func(t *testing.T) {
		for _, item := range []struct{ name, phase string }{
			{"get_view", "cold"},
			{"get_view", "warm"},
			{"key_response", ""},
			{"collect", ""},
			{"memory", ""},
		} {
			got, ok := report.Metric(item.name, item.phase)
			if !ok || !got.Meets {
				t.Fatalf("metric %s %s %+v", item.name, item.phase, got)
			}
		}
		view, _ := report.Metric("get_view", "cold")
		key, _ := report.Metric("key_response", "")
		collect, _ := report.Metric("collect", "")
		mem, _ := report.Metric("memory", "")
		if view.P95 > 200*time.Millisecond || key.P95 > 100*time.Millisecond || collect.P95 > 30*time.Second || collect.NetworkFetches != 0 {
			t.Fatalf("budget view %s key %s collect %s", view.P95, key.P95, collect.P95)
		}
		if mem.PeakBytes > 1<<30 || report.Provenance != "UNKNOWN" || report.Completeness != "partial" {
			t.Fatalf("memory %d epistemics %s %s", mem.PeakBytes, report.Provenance, report.Completeness)
		}
	})

	t.Run("storage_full", func(t *testing.T) {
		got, ok := report.Scenario("disk_pressure")
		if !ok || !got.Separate || !got.OK || !report.CommitKept || !report.StorageWriteFailed {
			t.Fatalf("disk %+v kept %v failed %v", got, report.CommitKept, report.StorageWriteFailed)
		}
	})
}
