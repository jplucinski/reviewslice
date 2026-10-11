package source_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

func TestEvidence(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "base", HeadSHA: "head"}
	manifest := &source.ExecutionManifest{Snapshot: snap, ExecutionID: "run-1"}

	t.Run("discovered_not_run", func(t *testing.T) {
		got, err := source.ImportEvidence(context.Background(), source.EvidenceInput{
			Discovered: []string{"com.Example.NotExecuted"},
			Manifest:   manifest,
		}, snap)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Outcome != review.OutcomeNotRun {
			t.Fatalf("evidence = %+v", got)
		}
	})

	t.Run("missing_manifest_blocks_passed", func(t *testing.T) {
		xml := []byte(`<testsuite><testcase name="Ok" classname="com.Example"/></testsuite>`)
		got, err := source.ImportEvidence(context.Background(), source.EvidenceInput{
			ReportXML: xml,
		}, snap)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Outcome == review.OutcomePassed {
			t.Fatalf("evidence = %+v", got)
		}
	})

	t.Run("preserve_failed_skipped_stale", func(t *testing.T) {
		xml := []byte(`<testsuite>
  <testcase name="Bad" classname="com.Example"><failure message="boom"/></testcase>
  <testcase name="Skip" classname="com.Example"><skipped/></testcase>
  <testcase name="Old" classname="com.Example" status="stale"/>
</testsuite>`)
		got, err := source.ImportEvidence(context.Background(), source.EvidenceInput{
			ReportXML: xml,
			Manifest:  manifest,
		}, snap)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]review.EvidenceOutcome{
			"com.Example.Bad":  review.OutcomeFailed,
			"com.Example.Skip": review.EvidenceOutcome("SKIPPED"),
			"com.Example.Old":  review.OutcomeStale,
		}
		if len(got) != len(want) {
			t.Fatalf("evidence = %+v", got)
		}
		for _, ev := range got {
			if want[string(ev.ID)] != ev.Outcome {
				t.Fatalf("id %s outcome %s", ev.ID, ev.Outcome)
			}
		}
	})

	t.Run("block_external_entity", func(t *testing.T) {
		xml := []byte(`<?xml version="1.0"?>
<!DOCTYPE foo [<!ENTITY xxe SYSTEM "file:///etc/passwd">]>
<testsuite><testcase name="Ok" classname="com.Example"/></testsuite>`)
		_, err := source.ImportEvidence(context.Background(), source.EvidenceInput{
			ReportXML: xml,
			Manifest:  manifest,
		}, snap)
		if !errors.Is(err, source.ErrExternalEntity) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("manifest_match_passes", func(t *testing.T) {
		xml := []byte(`<testsuite><testcase name="Ok" classname="com.Example"/></testsuite>`)
		got, err := source.ImportEvidence(context.Background(), source.EvidenceInput{
			ReportXML: xml,
			Manifest:  manifest,
		}, snap)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Outcome != review.OutcomePassed || got[0].ExecutionID != "run-1" {
			t.Fatalf("evidence = %+v", got)
		}
		if strings.Contains(string(xml), "go test") {
			t.Fatal("report must stay data")
		}
	})
}
