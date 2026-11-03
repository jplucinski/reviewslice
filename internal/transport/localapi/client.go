package localapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source/git"
)

// NewClient calls endpoint on 127.0.0.1. Redirects are refused.
// A nil client uses a loopback transport with no proxy.
func NewClient(endpoint Endpoint, client *http.Client) *Client {
	hc := &http.Client{}
	if client != nil && client.Transport != nil {
		hc.Transport = client.Transport
	} else {
		hc.Transport = &http.Transport{Proxy: nil, DisableKeepAlives: true}
	}
	if client != nil {
		hc.Jar = client.Jar
		hc.Timeout = client.Timeout
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error {
		return ErrRedirect
	}
	return &Client{endpoint: endpoint, http: hc}
}

// Client is a loopback caller for one endpoint.
type Client struct {
	endpoint Endpoint
	http     *http.Client
}

// Call performs one request. A timeout or transport error does not send a second attempt.
func (c *Client) Call(ctx context.Context, req Request) (Response, error) {
	if c == nil {
		return Response{}, &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	if c.endpoint.Protocol != ProtocolMajor {
		return Response{}, &Error{Code: CodeProtocolMismatch, SuggestedAction: actionUpgrade}
	}
	if c.endpoint.Port <= 0 {
		return Response{}, &Error{Code: CodeInvalidInput, SuggestedAction: actionLoopback}
	}
	method, path, err := route(req.Op)
	if err != nil {
		return Response{}, err
	}
	var body []byte
	if method != http.MethodGet {
		payload, err := encodeRequest(req)
		if err != nil {
			return Response{}, scrubToken(c.endpoint.Token, err)
		}
		body = payload
	}
	url := "http://127.0.0.1:" + strconv.Itoa(c.endpoint.Port) + path
	httpReq, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return Response{}, scrubToken(c.endpoint.Token, err)
	}
	httpReq.Close = true
	if c.endpoint.Token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.endpoint.Token)
	}
	if method != http.MethodGet {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(httpReq)
	if err != nil {
		return Response{}, scrubToken(c.endpoint.Token, err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		return Response{}, &Error{Code: CodeUnsupported, SuggestedAction: "redirect refused", err: ErrRedirect}
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, MaxBodyBytes+1))
	if err != nil {
		return Response{}, scrubToken(c.endpoint.Token, err)
	}
	if req.Op == OpHealth && res.StatusCode == http.StatusOK {
		var hb healthBody
		if err := json.Unmarshal(raw, &hb); err != nil {
			return Response{}, scrubToken(c.endpoint.Token, err)
		}
		if hb.Protocol != ProtocolMajor {
			return Response{}, &Error{Code: CodeProtocolMismatch, SuggestedAction: actionUpgrade}
		}
		return Response{
			Protocol:   hb.Protocol,
			InstanceID: hb.InstanceID,
			Ready:      hb.Ready,
			StatusCode: res.StatusCode,
		}, nil
	}
	var out Response
	if err := json.Unmarshal(raw, &out); err != nil {
		return Response{}, scrubToken(c.endpoint.Token, err)
	}
	out.StatusCode = res.StatusCode
	return out, nil
}

func route(op Op) (string, string, error) {
	switch op {
	case OpHealth:
		return http.MethodGet, "/v1/health", nil
	case OpCommand:
		return http.MethodPost, "/v1/commands", nil
	case OpQuery:
		return http.MethodPost, "/v1/queries", nil
	default:
		return "", "", &Error{Code: CodeUnsupported, SuggestedAction: actionUnsupported}
	}
}

func encodeRequest(req Request) ([]byte, error) {
	if req.Protocol == 0 {
		req.Protocol = ProtocolMajor
	}
	if req.SchemaVersion == "" {
		req.SchemaVersion = SchemaVersion
	}
	return json.Marshal(req)
}

type scrubbedError struct {
	text string
	err  error
}

func (e *scrubbedError) Error() string { return e.text }

func (e *scrubbedError) Unwrap() error { return e.err }

func scrubToken(token string, err error) error {
	if err == nil || token == "" || !strings.Contains(err.Error(), token) {
		return err
	}
	return &scrubbedError{text: strings.ReplaceAll(err.Error(), token, "[redacted]"), err: err}
}

const authorGraphChunkRaw = 512 << 10

// ImportAuthorGraph sends a proposed graph. A body that fits in one request is one chunk.
// A larger graph is a file under workspaceRoot when that root is set, otherwise bounded chunks.
// The server activates the graph only after the assembled document validates.
func (c *Client) ImportAuthorGraph(ctx context.Context, workspaceRoot string, graph review.Graph) (AuthorGraphReceipt, error) {
	if err := ctx.Err(); err != nil {
		return AuthorGraphReceipt{}, err
	}
	raw, err := json.Marshal(graph)
	if err != nil {
		return AuthorGraphReceipt{}, err
	}
	id := authorGraphID(raw)
	if authorGraphFits(raw, id) {
		return c.postAuthorChunk(ctx, id, 0, 1, raw)
	}
	if strings.TrimSpace(workspaceRoot) != "" {
		return c.postAuthorFile(ctx, workspaceRoot, id, raw)
	}
	return c.postAuthorChunks(ctx, id, raw)
}

// ActiveAuthorGraph returns the receipt of the graph last activated by this server.
func (c *Client) ActiveAuthorGraph(ctx context.Context) (AuthorGraphReceipt, error) {
	resp, err := c.doJSON(ctx, http.MethodGet, "/v1/author-graph", nil)
	if err != nil {
		return AuthorGraphReceipt{}, err
	}
	return finishAuthorReceipt(resp)
}

func (c *Client) postAuthorFile(ctx context.Context, workspaceRoot, id string, raw []byte) (AuthorGraphReceipt, error) {
	rel := "cg-author-" + id + ".json"
	if err := git.ValidatePath(workspaceRoot, rel); err != nil {
		return AuthorGraphReceipt{}, &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid, err: err}
	}
	full := filepath.Join(workspaceRoot, filepath.FromSlash(rel))
	if err := os.WriteFile(full, raw, 0o600); err != nil {
		return AuthorGraphReceipt{}, scrubToken(c.endpoint.Token, err)
	}
	resp, err := c.doJSON(ctx, http.MethodPost, "/v1/author-graph", authorGraphRequest{
		Protocol:      ProtocolMajor,
		SchemaVersion: SchemaVersion,
		CorrelationID: "corr-" + id + "-file",
		Payload: AuthorGraphPayload{
			WorkspaceRoot: workspaceRoot,
			Path:          rel,
		},
	})
	if err != nil {
		return AuthorGraphReceipt{}, err
	}
	receipt, err := finishAuthorReceipt(resp)
	if err != nil {
		return AuthorGraphReceipt{}, err
	}
	if !receipt.Activated {
		return receipt, &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	return receipt, nil
}

func (c *Client) postAuthorChunks(ctx context.Context, id string, raw []byte) (AuthorGraphReceipt, error) {
	parts := splitAuthorGraph(raw)
	var receipt AuthorGraphReceipt
	for i, part := range parts {
		if err := ctx.Err(); err != nil {
			return AuthorGraphReceipt{}, err
		}
		var err error
		receipt, err = c.postAuthorChunk(ctx, id, i, len(parts), part)
		if err != nil {
			return AuthorGraphReceipt{}, err
		}
	}
	if !receipt.Activated {
		return receipt, &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	return receipt, nil
}

func (c *Client) postAuthorChunk(ctx context.Context, id string, index, count int, part []byte) (AuthorGraphReceipt, error) {
	resp, err := c.doJSON(ctx, http.MethodPost, "/v1/author-graph", authorGraphRequest{
		Protocol:      ProtocolMajor,
		SchemaVersion: SchemaVersion,
		CorrelationID: "corr-" + id + "-" + strconv.Itoa(index),
		Payload: AuthorGraphPayload{
			TransferID: id,
			Index:      index,
			Count:      count,
			Chunk:      part,
		},
	})
	if err != nil {
		return AuthorGraphReceipt{}, err
	}
	receipt, err := finishAuthorReceipt(resp)
	if err != nil {
		return AuthorGraphReceipt{}, err
	}
	if count <= 1 && !receipt.Activated {
		return receipt, &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	return receipt, nil
}

func authorGraphFits(raw []byte, id string) bool {
	body, err := json.Marshal(authorGraphRequest{
		Protocol:      ProtocolMajor,
		SchemaVersion: SchemaVersion,
		CorrelationID: "corr-" + id + "-0",
		Payload:       AuthorGraphPayload{TransferID: id, Count: 1, Chunk: raw},
	})
	return err == nil && int64(len(body)) <= MaxBodyBytes
}

func splitAuthorGraph(raw []byte) [][]byte {
	if len(raw) == 0 {
		return [][]byte{raw}
	}
	parts := make([][]byte, 0, (len(raw)/authorGraphChunkRaw)+1)
	for start := 0; start < len(raw); start += authorGraphChunkRaw {
		end := start + authorGraphChunkRaw
		if end > len(raw) {
			end = len(raw)
		}
		parts = append(parts, raw[start:end])
	}
	return parts
}

func authorGraphID(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16])
}

func (c *Client) doJSON(ctx context.Context, method, path string, payload any) (Response, error) {
	if c == nil {
		return Response{}, &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	if c.endpoint.Protocol != ProtocolMajor {
		return Response{}, &Error{Code: CodeProtocolMismatch, SuggestedAction: actionUpgrade}
	}
	if c.endpoint.Port <= 0 {
		return Response{}, &Error{Code: CodeInvalidInput, SuggestedAction: actionLoopback}
	}
	var reader io.Reader
	if payload != nil {
		body, err := json.Marshal(payload)
		if err != nil {
			return Response{}, scrubToken(c.endpoint.Token, err)
		}
		if int64(len(body)) > MaxBodyBytes {
			return Response{}, &Error{Code: CodePayloadTooLarge, SuggestedAction: actionPayload}
		}
		reader = bytes.NewReader(body)
	}
	url := "http://127.0.0.1:" + strconv.Itoa(c.endpoint.Port) + path
	httpReq, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return Response{}, scrubToken(c.endpoint.Token, err)
	}
	httpReq.Close = true
	if c.endpoint.Token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.endpoint.Token)
	}
	if payload != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(httpReq)
	if err != nil {
		return Response{}, scrubToken(c.endpoint.Token, err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		return Response{}, &Error{Code: CodeUnsupported, SuggestedAction: "redirect refused", err: ErrRedirect}
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, MaxBodyBytes+1))
	if err != nil {
		return Response{}, scrubToken(c.endpoint.Token, err)
	}
	if int64(len(raw)) > MaxBodyBytes {
		return Response{}, &Error{Code: CodePayloadTooLarge, SuggestedAction: actionPayload}
	}
	var out Response
	if err := json.Unmarshal(raw, &out); err != nil {
		return Response{}, scrubToken(c.endpoint.Token, err)
	}
	out.StatusCode = res.StatusCode
	return out, nil
}

func finishAuthorReceipt(resp Response) (AuthorGraphReceipt, error) {
	if resp.Error != nil {
		return AuthorGraphReceipt{}, &Error{
			Code:            resp.Error.Code,
			SuggestedAction: resp.Error.SuggestedAction,
		}
	}
	if resp.StatusCode >= 400 {
		return AuthorGraphReceipt{}, &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	var receipt AuthorGraphReceipt
	if len(resp.Data) == 0 {
		return AuthorGraphReceipt{}, &Error{Code: CodeInvalidInput, SuggestedAction: actionInvalid}
	}
	if err := json.Unmarshal(resp.Data, &receipt); err != nil {
		return AuthorGraphReceipt{}, err
	}
	return receipt, nil
}
