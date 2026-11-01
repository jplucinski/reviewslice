package tui

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jedrz/changegraph/internal/engine"
	"github.com/jedrz/changegraph/internal/presentation"
	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/transport/localapi"
)

// NewViewClient adapts a loopback local API client to ViewClient.
func NewViewClient(c *localapi.Client) ViewClient {
	return apiClient{raw: c}
}

type apiClient struct {
	raw *localapi.Client
}

func (c apiClient) GetView(ctx context.Context, query presentation.ViewQuery) (presentation.ReviewView, error) {
	if err := ctx.Err(); err != nil {
		return presentation.ReviewView{}, err
	}
	if c.raw == nil {
		return presentation.ReviewView{}, fmt.Errorf("view client is required")
	}
	resp, err := c.raw.Call(ctx, localapi.Request{
		Op:            localapi.OpQuery,
		CorrelationID: "tui-view",
		SessionID:     string(query.SessionID),
		Kind:          string(localapi.QueryGetView),
		Payload:       localapi.GetViewPayload{Lens: query.Lens, FocusID: query.FocusID},
		Cursor:        query.Cursor,
		Limit:         query.Limit,
	})
	if err != nil {
		return presentation.ReviewView{}, err
	}
	if resp.Protocol != 0 && resp.Protocol != localapi.ProtocolMajor {
		return presentation.ReviewView{}, fmt.Errorf("protocol mismatch: %d", resp.Protocol)
	}
	if resp.Error != nil {
		return presentation.ReviewView{}, fmt.Errorf("%s: %s", resp.Error.Code, resp.Error.SuggestedAction)
	}
	if resp.StatusCode >= 400 {
		return presentation.ReviewView{}, fmt.Errorf("view status %d", resp.StatusCode)
	}
	view := presentation.ReviewView{
		SessionID: query.SessionID,
		Lens:      query.Lens,
	}
	if resp.GraphVersion != nil {
		view.GraphVersion = engine.Version(*resp.GraphVersion)
	}
	if resp.Snapshot != nil {
		view.Snapshot = *resp.Snapshot
	}
	if len(resp.Data) == 0 {
		return view, nil
	}
	var wire viewWire
	if err := json.Unmarshal(resp.Data, &wire); err != nil {
		return presentation.ReviewView{}, fmt.Errorf("view: %w", err)
	}
	return mapWire(view, wire), nil
}

type viewWire struct {
	SessionID      string       `json:"sessionId"`
	GraphVersion   int64        `json:"graphVersion"`
	Lens           string       `json:"lens"`
	Snapshot       snapshotWire `json:"snapshot"`
	AllowedActions []string     `json:"allowedActions"`
	Entries        []entryWire  `json:"entries"`
	Roots          []refWire    `json:"roots"`
	Parent         *refWire     `json:"parent"`
	Current        *refWire     `json:"current"`
	Next           []refWire    `json:"next"`
	NextCursor     string       `json:"nextCursor"`
	HasMore        bool         `json:"hasMore"`
}

type snapshotWire struct {
	RepoID           string `json:"repoId"`
	BaseSHA          string `json:"baseSha"`
	HeadSHA          string `json:"headSha"`
	DirtyContentHash string `json:"dirtyContentHash,omitempty"`
}

type entryWire struct {
	ID         string   `json:"id"`
	Type       string   `json:"type"`
	Title      string   `json:"title"`
	Provenance string   `json:"provenance"`
	Assessment string   `json:"assessment"`
	Node       *refWire `json:"node"`
}

type refWire struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Title string `json:"title"`
}

func mapWire(base presentation.ReviewView, wire viewWire) presentation.ReviewView {
	if wire.SessionID != "" {
		base.SessionID = engine.SessionID(wire.SessionID)
	}
	if wire.Lens != "" {
		base.Lens = wire.Lens
	}
	if wire.GraphVersion != 0 {
		base.GraphVersion = engine.Version(wire.GraphVersion)
	}
	if wire.Snapshot.RepoID != "" {
		base.Snapshot = review.SnapshotRef{
			RepoID:           review.RepoID(wire.Snapshot.RepoID),
			BaseSHA:          wire.Snapshot.BaseSHA,
			HeadSHA:          wire.Snapshot.HeadSHA,
			DirtyContentHash: wire.Snapshot.DirtyContentHash,
		}
	}
	if wire.AllowedActions != nil {
		base.AllowedActions = append([]string(nil), wire.AllowedActions...)
	}
	base.NextCursor = wire.NextCursor
	base.HasMore = wire.HasMore
	for _, entry := range wire.Entries {
		base.Entries = append(base.Entries, entryFromWire(entry))
	}
	for _, ref := range wire.Roots {
		base.Roots = append(base.Roots, refFromWire(ref))
	}
	if len(base.Roots) == 0 {
		for _, entry := range base.Entries {
			base.Roots = append(base.Roots, entry.Node)
		}
	}
	if wire.Parent != nil {
		parent := refFromWire(*wire.Parent)
		base.Parent = &parent
	}
	if wire.Current != nil {
		current := refFromWire(*wire.Current)
		base.Current = &current
	}
	for _, ref := range wire.Next {
		base.Next = append(base.Next, refFromWire(ref))
	}
	return base
}

func entryFromWire(entry entryWire) presentation.ViewEntry {
	id := entry.ID
	typ := entry.Type
	title := entry.Title
	if entry.Node != nil {
		if entry.Node.ID != "" {
			id = entry.Node.ID
		}
		if entry.Node.Type != "" {
			typ = entry.Node.Type
		}
		if entry.Node.Title != "" {
			title = entry.Node.Title
		}
	}
	return presentation.ViewEntry{
		Node: presentation.ViewNodeRef{
			ID:    review.NodeID(id),
			Type:  review.NodeType(typ),
			Title: title,
		},
		Provenance: review.ProvenanceStatus(entry.Provenance),
		Assessment: review.ImpactStatus(entry.Assessment),
	}
}

func refFromWire(ref refWire) presentation.ViewNodeRef {
	return presentation.ViewNodeRef{
		ID:    review.NodeID(ref.ID),
		Type:  review.NodeType(ref.Type),
		Title: ref.Title,
	}
}
