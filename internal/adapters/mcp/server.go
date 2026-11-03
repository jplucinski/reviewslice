// Package mcp exposes the agent semantic API through the official Go MCP SDK.
// Protocol bytes go to the session transport. Logs go to the writer passed to NewServer.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/jedrz/changegraph/internal/agent"
	"github.com/jedrz/changegraph/internal/analysis"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Caller is the semantic API this adapter calls.
// The production caller is *agent.Service.
type Caller interface {
	CallTool(ctx context.Context, call agent.ToolCall, principal agent.AgentPrincipal) (agent.ToolResult, error)
}

var _ Caller = (*agent.Service)(nil)

type adapter struct {
	caller    Caller
	principal agent.AgentPrincipal
	log       *slog.Logger
}

type queryArgs struct {
	SessionID     string `json:"sessionId" jsonschema:"review session id"`
	SchemaVersion string `json:"schemaVersion,omitempty" jsonschema:"worker schema version"`
	CorrelationID string `json:"correlationId,omitempty" jsonschema:"caller correlation id"`
	Lens          string `json:"lens,omitempty" jsonschema:"view lens"`
	FocusID       string `json:"focusId,omitempty" jsonschema:"focused node id"`
	NodeID        string `json:"nodeId,omitempty" jsonschema:"node id"`
	EvidenceID    string `json:"evidenceId,omitempty" jsonschema:"evidence id"`
	Cursor        string `json:"cursor,omitempty" jsonschema:"page cursor"`
	Limit         int    `json:"limit,omitempty" jsonschema:"page size at most 100"`
	Deadline      string `json:"deadline,omitempty" jsonschema:"RFC3339Nano time when this call must end"`
}

type decisionArgs struct {
	SessionID     string `json:"sessionId" jsonschema:"review session id"`
	SchemaVersion string `json:"schemaVersion,omitempty" jsonschema:"worker schema version"`
	CorrelationID string `json:"correlationId,omitempty" jsonschema:"caller correlation id"`
	NodeID        string `json:"nodeId,omitempty" jsonschema:"node id"`
	AuthorKind    string `json:"authorKind,omitempty" jsonschema:"ignored; the agent credential selects the actor"`
	Status        string `json:"status,omitempty" jsonschema:"decision status; PASSED is refused"`
	Outcome       string `json:"outcome,omitempty" jsonschema:"evidence outcome; PASSED is refused"`
	Deadline      string `json:"deadline,omitempty" jsonschema:"RFC3339Nano time when this call must end"`
}

// NewServer returns an MCP server for one agent principal.
// logs receives server logs and is not the protocol stream.
func NewServer(caller Caller, principal agent.AgentPrincipal, logs io.Writer) *sdkmcp.Server {
	if logs == nil {
		logs = io.Discard
	}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelInfo}))
	logger.Info("mcp-stderr")
	server := sdkmcp.NewServer(&sdkmcp.Implementation{
		Name:    "changegraph",
		Version: "0.0.0-dev",
	}, &sdkmcp.ServerOptions{
		Instructions: "Paged semantic review API. This agent cannot record a human decision or a PASSED outcome.",
		Logger:       logger,
	})
	bind(&adapter{caller: caller, principal: principal, log: logger}, server)
	return server
}

// RunStdio serves one session on stdin and stdout.
func RunStdio(ctx context.Context, server *sdkmcp.Server) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if server == nil {
		return errors.New("mcp server is required")
	}
	return server.Run(ctx, &sdkmcp.StdioTransport{})
}

func bind(s *adapter, server *sdkmcp.Server) {
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        "get_overview",
		Description: "Return one page of a review lens, including provenance, actions, and the next cursor.",
	}, s.query("get_overview"))
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        "get_node",
		Description: "Return one review node and its provenance.",
	}, s.query("get_node"))
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        "get_evidence",
		Description: "Return one evidence record. Stored NOT_RUN, UNKNOWN, and STALE outcomes stay as stored.",
	}, s.query("get_evidence"))
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        "get_coverage",
		Description: "Return the stored coverage counts for the session.",
	}, s.query("get_coverage"))
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        "record_decision",
		Description: "Refuse a human decision. An agent cannot record HUMAN or PASSED.",
	}, s.record("record_decision"))
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        "record_human_review",
		Description: "Refuse a human review. The agent credential cannot record it.",
	}, s.record("record_human_review"))
}

func (s *adapter) query(name string) sdkmcp.ToolHandlerFor[queryArgs, any] {
	return func(ctx context.Context, _ *sdkmcp.CallToolRequest, in queryArgs) (*sdkmcp.CallToolResult, any, error) {
		ctx, cancel, err := withDeadline(ctx, in.Deadline)
		if err != nil {
			return nil, nil, err
		}
		defer cancel()
		if s == nil || s.caller == nil {
			return nil, nil, errors.New("semantic API is not configured")
		}
		s.log.Info("mcp tool", "name", name)
		result, err := s.caller.CallTool(ctx, agent.ToolCall{
			Name:          name,
			SessionID:     in.SessionID,
			CorrelationID: in.CorrelationID,
			SchemaVersion: in.SchemaVersion,
			Lens:          in.Lens,
			FocusID:       in.FocusID,
			NodeID:        in.NodeID,
			EvidenceID:    in.EvidenceID,
			Cursor:        in.Cursor,
			Limit:         in.Limit,
		}, s.principal)
		if err != nil {
			return nil, nil, err
		}
		text, err := redactText(ctx, result.Text)
		if err != nil {
			return nil, nil, err
		}
		return &sdkmcp.CallToolResult{
			Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: text}},
		}, nil, nil
	}
}

func (s *adapter) record(name string) sdkmcp.ToolHandlerFor[decisionArgs, any] {
	return func(ctx context.Context, _ *sdkmcp.CallToolRequest, in decisionArgs) (*sdkmcp.CallToolResult, any, error) {
		ctx, cancel, err := withDeadline(ctx, in.Deadline)
		if err != nil {
			return nil, nil, err
		}
		defer cancel()
		if s == nil || s.caller == nil {
			return nil, nil, errors.New("semantic API is not configured")
		}
		// AuthorKind, status, and outcome do not grant a write.
		s.log.Info("mcp tool", "name", name)
		_, err = s.caller.CallTool(ctx, agent.ToolCall{
			Name:          name,
			SessionID:     in.SessionID,
			CorrelationID: in.CorrelationID,
			SchemaVersion: in.SchemaVersion,
			NodeID:        in.NodeID,
		}, s.principal)
		if err != nil {
			return nil, nil, err
		}
		return nil, nil, errors.New("HUMAN_ACTOR_REQUIRED: use the human credential to record this decision")
	}
}

func withDeadline(ctx context.Context, raw string) (context.Context, context.CancelFunc, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ctx, func() {}, nil
	}
	at, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return nil, nil, fmt.Errorf("deadline: %w", err)
	}
	next, cancel := context.WithDeadline(ctx, at)
	return next, cancel, nil
}

func redactText(ctx context.Context, text string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	out, err := analysis.PrepareOutgoingRequest(ctx, analysis.Request{
		Messages: []analysis.Message{{Role: "user", Content: text}},
	}, analysis.DefaultOutgoingPolicy())
	if err != nil {
		return "", err
	}
	if len(out.Messages) != 1 {
		return "", errors.New("tool text was dropped")
	}
	return out.Messages[0].Content, nil
}
