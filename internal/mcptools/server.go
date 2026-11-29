package mcptools

import (
	"context"
	"strings"
	"sync"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/steading-ai/horizon/internal/version"
)

// Connect makes the Caller a session calls the service through, given the
// MCP client's name, which the service records as the client label.
type Connect func(label string) (Caller, error)

// printable is a client's name without the control characters a header
// cannot carry.
func printable(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
}

// NewServer is an MCP server with every tool, calling the service through
// the Caller connect makes for the session's client.
func NewServer(connect Connect) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "horizon", Version: version.String()}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
		Instructions: "horizon holds what a person is exploring, what they want to achieve or maintain, and where they have chosen to invest. " +
			"Read with get_context, search, traverse, and the list and get tools; write with the mutation tools or apply_change_set for several changes at once. " +
			"Every write is revision-checked and idempotent under its key: reread on a conflict, and retry with the key a call returned.",
	})
	var (
		mu     sync.Mutex
		caller Caller
		err    error
	)
	callerFor := func(req *mcp.CallToolRequest) (Caller, error) {
		mu.Lock()
		defer mu.Unlock()
		if caller == nil && err == nil {
			label := ""
			if p := req.Session.InitializeParams(); p != nil && p.ClientInfo != nil {
				label = printable(p.ClientInfo.Name)
			}
			caller, err = connect(label)
		}
		return caller, err
	}
	for _, t := range Tools() {
		destructive, openWorld := false, false
		s.AddTool(&mcp.Tool{
			Name: t.Name, Description: t.Description, InputSchema: t.InputSchema,
			OutputSchema: map[string]any{"type": "object"},
			Annotations: &mcp.ToolAnnotations{
				ReadOnlyHint: t.ReadOnly, IdempotentHint: t.ReadOnly,
				// horizon deletes nothing and reaches no outside system.
				DestructiveHint: &destructive, OpenWorldHint: &openWorld,
			},
		}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			c, cerr := callerFor(req)
			if cerr != nil {
				r := failure(t.Name, cerr, "")
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: r.Text}}, StructuredContent: r.Structured, IsError: true}, nil
			}
			r := t.Invoke(ctx, c, req.Params.Arguments)
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: r.Text}}, StructuredContent: r.Structured, IsError: r.IsError}, nil
		})
	}
	return s
}
