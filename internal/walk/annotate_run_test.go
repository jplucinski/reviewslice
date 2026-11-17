package walk

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jedrz/changegraph/internal/analysis"
	"github.com/jedrz/changegraph/internal/review"
)

type scriptClient struct {
	bodies []string
	err    error
}

func (s *scriptClient) Analyze(ctx context.Context, req analysis.Request) (analysis.Response, error) {
	if s.err != nil {
		return analysis.Response{}, s.err
	}
	body := s.bodies[0]
	s.bodies = s.bodies[1:]
	return analysis.Response{FinishReason: "stop", Content: body}, nil
}

type cancelOnAnalyzeClient struct {
	cancel context.CancelFunc
}

func (c *cancelOnAnalyzeClient) Analyze(ctx context.Context, req analysis.Request) (analysis.Response, error) {
	c.cancel()
	return analysis.Response{}, context.Canceled
}

func TestAnnotate(t *testing.T) {
	snap := review.SnapshotRef{RepoID: "repo", BaseSHA: "aaa", HeadSHA: "bbb"}
	files := []Indexed{{Path: "A.java", After: &SideText{Hash: "h", Text: "class A {}"}}}
	g := BaseGraph(snap, files)
	ids := map[string]string{"A.java": "f1"}
	okClient := &scriptClient{bodies: []string{`{"schemaVersion":"1.0","change":{"id":"ch","summary":"adds A"},"files":[{"id":"f1","summary":"new type","status":"interpretation"}]}`}}
	got, status, err := Annotate(context.Background(), okClient, "model-a", g, files, ids, 200)
	if err != nil || status != "ok" || nodeSummary(got, "ch") != "adds A" {
		t.Fatalf("status %s err %v summary %q", status, err, nodeSummary(got, "ch"))
	}
	if nodeSummary(got, "q-annotation") != "" {
		t.Fatal("failure node on success")
	}
	bad := &scriptClient{err: errors.New("openrouter api key and model are not configured")}
	failed, status, err := Annotate(context.Background(), bad, "model-a", g, files, ids, 200)
	if err != nil || !strings.HasPrefix(status, "unconfigured") || nodeSummary(failed, "q-annotation") == "" {
		t.Fatalf("unconfigured status %s err %v", status, err)
	}
	priced := &scriptClient{err: analysis.ErrPricingUnavailable}
	failed, status, err = Annotate(context.Background(), priced, "model-a", g, files, ids, 200)
	if err != nil || !strings.HasPrefix(status, "pricing_unavailable") {
		t.Fatalf("pricing %s", status)
	}
	badBatch := `{"schemaVersion":"1.0","files":[{"id":"nope","summary":"x","status":"interpretation"}]}`
	rejected := &scriptClient{bodies: []string{badBatch, badBatch}}
	failed, status, err = Annotate(context.Background(), rejected, "model-a", g, files, ids, 200)
	if err != nil || !strings.HasPrefix(status, "batch_rejected") || !strings.Contains(status, "f1") {
		t.Fatalf("batch %s", status)
	}
	if nodeSummary(failed, "f1") != "" {
		t.Fatal("rejected batch wrote a summary")
	}
	budget := &scriptClient{err: analysis.ErrBudgetExceeded}
	_, status, err = Annotate(context.Background(), budget, "model-a", g, files, ids, 200)
	if err != nil || !strings.HasPrefix(status, "pricing_unavailable") {
		t.Fatalf("budget %s err %v", status, err)
	}
	down := &scriptClient{err: errors.New("timeout")}
	_, status, err = Annotate(context.Background(), down, "model-a", g, files, ids, 200)
	if err != nil || !strings.HasPrefix(status, "provider_error") {
		t.Fatalf("provider %s", status)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cancelClient := &cancelOnAnalyzeClient{cancel: cancel}
	got, status, err = Annotate(ctx, cancelClient, "model-a", g, files, ids, 200)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled err %v", err)
	}
	if status != "" {
		t.Fatalf("cancelled status %q", status)
	}
	if nodeSummary(got, "f1") != "" {
		t.Fatalf("cancelled merged packet into f1: %q", nodeSummary(got, "f1"))
	}
}

func nodeSummary(g review.Graph, id string) string {
	for _, n := range g.Nodes {
		if string(n.ID) == id {
			return n.Summary
		}
	}
	return ""
}
