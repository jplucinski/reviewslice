package localapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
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
