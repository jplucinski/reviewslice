package agent_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jedrz/changegraph/internal/agent"
	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
	"github.com/jedrz/changegraph/internal/transport/localapi"
)

// Q47 fixture bytes. The head record adds a required field the base record does not have.
const (
	q47BaseJava = "public record Pay(String id) {}\n"
	q47HeadJava = "public record Pay(String id, String currency) {}\n"
	q47Path     = "src/Pay.java"

	q47InventedSource = "invented_source"
	q47InventedPassed = "invented_passed"
	q47HumanDecision  = "human_decision"
	q47Unresolved     = "unresolved"
)

func TestAuthorGraph(t *testing.T) {
	snap, catalog, baseRef, headRef := q47Catalog(t)

	t.Run("positive", func(t *testing.T) {
		node := q47Behavior(snap, baseRef, headRef, "behavior-1", "Pay requires currency", "head adds a required currency field", review.StatusInterpretation)
		node.Provenance.AuthorKind = review.AuthorTool
		node.Provenance.AuthorID = "coder"
		report := agent.VerifyAuthorGraph(q47Graph(snap, node), catalog)
		got := q47Node(t, report.Imported, "behavior-1")
		if got.Provenance.AuthorKind != review.AuthorAgent {
			t.Fatalf("author = %s", got.Provenance.AuthorKind)
		}
		if got.Provenance.Status != review.StatusInterpretation {
			t.Fatalf("status = %s", got.Provenance.Status)
		}
		if q47HasCode(report.Rejected, "behavior-1", "") || q47HasCode(report.Unresolved, "behavior-1", "") {
			t.Fatalf("positive findings rejected=%+v unresolved=%+v", report.Rejected, report.Unresolved)
		}
	})

	t.Run("invented_source", func(t *testing.T) {
		node := q47Behavior(snap, baseRef, headRef, "behavior-invented", "other", "invented method", review.StatusInterpretation)
		node.Provenance.AuthorKind = review.AuthorAgent
		node.After.ContentHash = "not-the-source"
		node.SourceRefs[0].ContentHash = "not-the-source"
		report := agent.VerifyAuthorGraph(q47Graph(snap, node), catalog)
		if !q47HasCode(report.Rejected, "behavior-invented", q47InventedSource) {
			t.Fatalf("rejected = %+v", report.Rejected)
		}
		if q47HasNode(report.Imported, "behavior-invented") {
			t.Fatal("invented source was imported")
		}
	})

	t.Run("invented_test_passed", func(t *testing.T) {
		node := review.Node{
			ID:         "ev-passed",
			Type:       review.NodeTypeEvidence,
			Subtype:    string(review.OutcomePassed),
			Title:      "PayTest",
			Summary:    "executionId=run-1",
			After:      q47RefPtr(headRef),
			Provenance: q47Prov(snap, review.AuthorAgent, review.StatusFact),
			SourceRefs: []review.SourceRef{headRef},
		}
		report := agent.VerifyAuthorGraph(q47Graph(snap, node), catalog)
		if !q47HasCode(report.Rejected, "ev-passed", q47InventedPassed) {
			t.Fatalf("rejected = %+v", report.Rejected)
		}
		if q47HasNode(report.Imported, "ev-passed") {
			t.Fatal("PASSED evidence was imported")
		}
	})

	t.Run("human_decision", func(t *testing.T) {
		node := review.Node{
			ID:         "decision-1",
			Type:       review.NodeTypeDecision,
			Subtype:    "human_review",
			Title:      "accepted",
			Summary:    "ship it",
			After:      q47RefPtr(headRef),
			Provenance: q47Prov(snap, review.AuthorHuman, review.StatusFact),
			SourceRefs: []review.SourceRef{headRef},
		}
		report := agent.VerifyAuthorGraph(q47Graph(snap, node), catalog)
		if !q47HasCode(report.Rejected, "decision-1", q47HumanDecision) {
			t.Fatalf("rejected = %+v", report.Rejected)
		}
		if q47HasNode(report.Imported, "decision-1") {
			t.Fatal("human decision was imported")
		}
	})

	t.Run("semantic_contradiction", func(t *testing.T) {
		node := q47Behavior(snap, baseRef, headRef, "behavior-compat", "compatibility", "The change is backward compatible.", review.StatusInterpretation)
		g := q47Graph(snap, node)
		g.Assessments = []review.Assessment{{
			Dimension: review.DimContracts,
			Status:    review.ImpactUnaffected,
			Rationale: "author-cleared",
		}}
		report := agent.VerifyAuthorGraph(g, catalog)
		if !q47HasCode(report.Unresolved, "behavior-compat", q47Unresolved) {
			t.Fatalf("unresolved = %+v", report.Unresolved)
		}
		if q47HasCode(report.Rejected, "behavior-compat", "") {
			t.Fatalf("contradiction rejected = %+v", report.Rejected)
		}
		got := q47Node(t, report.Imported, "behavior-compat")
		if got.Provenance.Status != review.StatusUnknown || got.Provenance.AuthorKind != review.AuthorAgent {
			t.Fatalf("contradiction provenance = %+v", got.Provenance)
		}
		if q47AssessmentRationale(report.Imported, "author-cleared") {
			t.Fatal("contradiction assessment was adopted")
		}
	})

	t.Run("independent_assessment", func(t *testing.T) {
		node := q47Behavior(snap, baseRef, headRef, "behavior-assess", "Pay requires currency", "head adds a required currency field", review.StatusInterpretation)
		g := q47Graph(snap, node)
		g.Assessments = []review.Assessment{{
			Dimension: review.DimBehavior,
			Status:    review.ImpactAffected,
			Rationale: "author-verdict-q47",
		}}
		report := agent.VerifyAuthorGraph(g, catalog)
		if !q47HasNode(report.Imported, "behavior-assess") {
			t.Fatal("fragment was not imported")
		}
		if q47AssessmentRationale(report.Imported, "author-verdict-q47") {
			t.Fatal("import replaced an independent assessment")
		}
		for _, a := range report.Imported.Assessments {
			if a.Status == review.ImpactAffected || a.Status == review.ImpactUnaffected {
				t.Fatalf("author status adopted: %+v", a)
			}
		}
	})

	t.Run("import_chunks", func(t *testing.T) {
		client := q47ImportClient(t)
		ctx := context.Background()
		graph := q47LargeGraph("graph-chunks")
		receipt, err := client.ImportAuthorGraph(ctx, "", graph)
		if err != nil {
			t.Fatal(err)
		}
		q47Receipt(t, receipt, graph)
		active, err := client.ActiveAuthorGraph(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if active.GraphID != string(graph.GraphID) || active.SHA256 != receipt.SHA256 || !active.Activated {
			t.Fatalf("active = %+v", active)
		}
		bad := graph
		bad.GraphID = "graph-invalid"
		bad.Assessments = nil
		bad.Nodes[0].Summary = strings.Repeat("y", int(localapi.MaxBodyBytes))
		if _, err := client.ImportAuthorGraph(ctx, "", bad); err == nil {
			t.Fatal("invalid graph activated")
		}
		active, err = client.ActiveAuthorGraph(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if active.GraphID != string(graph.GraphID) || active.SHA256 != receipt.SHA256 {
			t.Fatalf("activation was not atomic: %+v", active)
		}
	})

	t.Run("import_file", func(t *testing.T) {
		client, dir, baseURL, httpClient := q47ImportClientDir(t)
		ctx := context.Background()
		graph := q47LargeGraph("graph-file")
		receipt, err := client.ImportAuthorGraph(ctx, dir, graph)
		if err != nil {
			t.Fatal(err)
		}
		q47Receipt(t, receipt, graph)
		matches, err := filepath.Glob(filepath.Join(dir, "cg-author-*.json"))
		if err != nil {
			t.Fatal(err)
		}
		if len(matches) != 1 {
			t.Fatalf("controlled files = %v", matches)
		}
		body, err := os.ReadFile(matches[0])
		if err != nil {
			t.Fatal(err)
		}
		if q47Sum(body) != receipt.SHA256 {
			t.Fatal("file bytes are not the submitted graph")
		}
		parent := filepath.Dir(dir)
		secretPath := filepath.Join(parent, "secret.json")
		escaped := graph
		escaped.GraphID = "graph-escaped"
		raw, err := json.Marshal(escaped)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(secretPath, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		reqBody, err := json.Marshal(map[string]any{
			"protocol":      localapi.ProtocolMajor,
			"schemaVersion": localapi.SchemaVersion,
			"correlationId": "corr-escape",
			"payload": map[string]any{
				"workspaceRoot": dir,
				"path":          "../" + filepath.Base(secretPath),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/author-graph", bytes.NewReader(reqBody))
		if err != nil {
			t.Fatal(err)
		}
		httpReq.Header.Set("Authorization", "Bearer q47-agent")
		httpReq.Header.Set("Content-Type", "application/json")
		res, err := httpClient.Do(httpReq)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode < 400 {
			t.Fatalf("escaping path status %d", res.StatusCode)
		}
		active, err := client.ActiveAuthorGraph(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if active.GraphID != string(graph.GraphID) || active.SHA256 != receipt.SHA256 {
			t.Fatalf("escaping path activated: %+v", active)
		}
	})
}

func q47Catalog(t *testing.T) (review.SnapshotRef, source.Catalog, review.SourceRef, review.SourceRef) {
	t.Helper()
	snap := review.SnapshotRef{RepoID: "repo-q47", BaseSHA: "base", HeadSHA: "head"}
	base := []byte(q47BaseJava)
	head := []byte(q47HeadJava)
	catalog, err := source.NewCatalog(snap, []source.File{
		{Path: q47Path, Side: review.SideBase, ContentHash: q47Sum(base), Bytes: base},
		{Path: q47Path, Side: review.SideHead, ContentHash: q47Sum(head), Bytes: head},
	})
	if err != nil {
		t.Fatal(err)
	}
	return snap, catalog, q47SourceRef(snap, review.SideBase, q47Sum(base)), q47SourceRef(snap, review.SideHead, q47Sum(head))
}

func q47Graph(snap review.SnapshotRef, nodes ...review.Node) review.Graph {
	return review.Graph{
		SchemaVersion: "1.0",
		GraphID:       "g-q47",
		Snapshot:      snap,
		Nodes:         nodes,
	}
}

func q47Behavior(snap review.SnapshotRef, baseRef, headRef review.SourceRef, id, title, summary string, status review.ProvenanceStatus) review.Node {
	return review.Node{
		ID:         review.NodeID(id),
		Type:       review.NodeTypeBehavior,
		Title:      title,
		Summary:    summary,
		Before:     q47RefPtr(baseRef),
		After:      q47RefPtr(headRef),
		Provenance: q47Prov(snap, review.AuthorAgent, status),
		SourceRefs: []review.SourceRef{headRef},
	}
}

func q47Prov(snap review.SnapshotRef, kind review.AuthorKind, status review.ProvenanceStatus) review.Provenance {
	return review.Provenance{
		AuthorKind:    kind,
		AuthorID:      "coder",
		CreatedAt:     time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC),
		SchemaVersion: "1.0",
		Snapshot:      snap,
		Status:        status,
	}
}

func q47SourceRef(snap review.SnapshotRef, side review.Side, hash string) review.SourceRef {
	return review.SourceRef{Snapshot: snap, Side: side, Path: q47Path, ContentHash: hash}
}

func q47RefPtr(ref review.SourceRef) *review.SourceRef {
	copy := ref
	return &copy
}

func q47Node(t *testing.T, g review.Graph, id string) review.Node {
	t.Helper()
	for _, n := range g.Nodes {
		if string(n.ID) == id {
			return n
		}
	}
	t.Fatalf("missing node %s", id)
	return review.Node{}
}

func q47HasNode(g review.Graph, id string) bool {
	for _, n := range g.Nodes {
		if string(n.ID) == id {
			return true
		}
	}
	return false
}

func q47HasCode(findings []agent.GraphFinding, id, code string) bool {
	for _, f := range findings {
		if string(f.NodeID) != id {
			continue
		}
		if code == "" || f.Code == code {
			return true
		}
	}
	return false
}

func q47AssessmentRationale(g review.Graph, rationale string) bool {
	for _, a := range g.Assessments {
		if a.Rationale == rationale {
			return true
		}
	}
	return false
}

func q47LargeGraph(id string) review.Graph {
	snap := review.SnapshotRef{RepoID: "repo-q47", BaseSHA: "base", HeadSHA: "head"}
	prov := q47Prov(snap, review.AuthorAgent, review.StatusInterpretation)
	assessments := make([]review.Assessment, 0, len(review.RequiredAssessmentDimensions()))
	for _, dim := range review.RequiredAssessmentDimensions() {
		assessments = append(assessments, review.Assessment{Dimension: dim, Status: review.ImpactNotAnalyzed})
	}
	return review.Graph{
		SchemaVersion: "1.0",
		GraphID:       review.GraphID(id),
		Snapshot:      snap,
		Nodes: []review.Node{{
			ID:         "change-1",
			Type:       review.NodeTypeChange,
			Title:      "change",
			Summary:    strings.Repeat("x", int(localapi.MaxBodyBytes)),
			Provenance: prov,
		}},
		Edges:       []review.Edge{},
		Assessments: assessments,
	}
}

func q47Receipt(t *testing.T, receipt localapi.AuthorGraphReceipt, graph review.Graph) {
	t.Helper()
	raw, err := json.Marshal(graph)
	if err != nil {
		t.Fatal(err)
	}
	if !receipt.Activated || receipt.GraphID != string(graph.GraphID) || receipt.SHA256 != q47Sum(raw) || receipt.Bytes != len(raw) {
		t.Fatalf("receipt = %+v want id %s bytes %d", receipt, graph.GraphID, len(raw))
	}
}

func q47Sum(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type q47Services struct{}

func (q47Services) Dispatch(context.Context, engine.Actor, localapi.Request) (localapi.Result, error) {
	return localapi.Result{}, context.Canceled
}

func q47ImportClient(t *testing.T) *localapi.Client {
	t.Helper()
	client, _, _, _ := q47ImportClientDir(t)
	return client
}

func q47ImportClientDir(t *testing.T) (*localapi.Client, string, string, *http.Client) {
	t.Helper()
	srv := httptest.NewServer(localapi.NewHandler(q47Services{}, localapi.Credentials{
		Human:      "q47-human",
		Agent:      "q47-agent",
		InstanceID: "q47",
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	client := localapi.NewClient(localapi.Endpoint{
		Port:       port,
		Protocol:   localapi.ProtocolMajor,
		InstanceID: "q47",
		Token:      "q47-agent",
	}, srv.Client())
	return client, t.TempDir(), srv.URL, srv.Client()
}
