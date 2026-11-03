package agent

import (
	"context"
	"errors"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/transport/localapi"
)

// Client is the consumer port to the loopback local API.
// It never opens the database and it does not send authorKind.
type Client struct {
	raw *localapi.Client
}

// NewClient adapts a loopback client. The token stays on that client.
func NewClient(raw *localapi.Client) *Client {
	return &Client{raw: raw}
}

func (c *Client) do(ctx context.Context, q query) (queryResult, error) {
	if err := ctx.Err(); err != nil {
		return queryResult{}, err
	}
	if c == nil || c.raw == nil {
		return queryResult{}, &Error{Code: codeUnsupported, SuggestedAction: actionUnsupported}
	}
	req := localapi.Request{
		Op:            localapi.OpQuery,
		SchemaVersion: q.SchemaVersion,
		CorrelationID: q.CorrelationID,
		SessionID:     q.SessionID,
		Cursor:        q.Cursor,
		Limit:         q.Limit,
	}
	switch q.Kind {
	case kindView:
		req.Kind = string(localapi.QueryGetView)
		req.Payload = localapi.GetViewPayload{Lens: q.Lens, FocusID: review.NodeID(q.FocusID)}
	case kindNode:
		req.Kind = string(localapi.QueryGetNode)
		req.Payload = localapi.GetNodePayload{NodeID: review.NodeID(q.NodeID)}
	case kindEvidence:
		req.Kind = string(localapi.QueryGetEvidence)
		req.Payload = localapi.GetEvidencePayload{EvidenceID: review.EvidenceID(q.EvidenceID)}
	case kindCoverage:
		req.Kind = string(localapi.QueryGetCoverage)
	default:
		return queryResult{}, &Error{Code: codeUnsupported, SuggestedAction: actionUnsupported}
	}
	resp, err := c.raw.Call(ctx, req)
	if err != nil {
		return queryResult{}, transportError(err)
	}
	if resp.Protocol != 0 && resp.Protocol != localapi.ProtocolMajor {
		return queryResult{}, &Error{
			Code:            localapi.CodeProtocolMismatch,
			SuggestedAction: actionUpgrade,
			CorrelationID:   resp.CorrelationID,
		}
	}
	if resp.Error != nil {
		return queryResult{}, &Error{
			Code:            resp.Error.Code,
			Retryable:       resp.Error.Retryable,
			SuggestedAction: resp.Error.SuggestedAction,
			CorrelationID:   resp.CorrelationID,
		}
	}
	if resp.StatusCode >= 400 {
		return queryResult{}, &Error{
			Code:            codeUnsupported,
			SuggestedAction: actionUnsupported,
			CorrelationID:   resp.CorrelationID,
		}
	}
	out := queryResult{
		SchemaVersion: resp.SchemaVersion,
		Data:          resp.Data,
	}
	if resp.GraphVersion != nil {
		out.GraphVersion = *resp.GraphVersion
	}
	if resp.Snapshot != nil {
		out.Snapshot = Snapshot{
			RepoID:           string(resp.Snapshot.RepoID),
			BaseSHA:          resp.Snapshot.BaseSHA,
			HeadSHA:          resp.Snapshot.HeadSHA,
			DirtyContentHash: resp.Snapshot.DirtyContentHash,
		}
	}
	return out, nil
}

func transportError(err error) error {
	var api *localapi.Error
	if errors.As(err, &api) {
		return &Error{Code: api.Code, SuggestedAction: api.SuggestedAction}
	}
	return err
}
