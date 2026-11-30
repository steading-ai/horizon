package mcptools

import (
	"context"
	"strings"
	"sync"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/steading-ai/horizon/gen/horizon/v1/horizonv1surface"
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
		Instructions: horizonv1surface.HorizonServiceInstructions,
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
			Name: t.Name, Title: t.Title, Description: t.Description, InputSchema: t.InputSchema,
			OutputSchema: t.OutputSchema,
			Annotations: &mcp.ToolAnnotations{
				Title:        t.Title,
				ReadOnlyHint: t.ReadOnly, IdempotentHint: t.ReadOnly,
				// horizon deletes nothing and reaches no outside system.
				DestructiveHint: &destructive, OpenWorldHint: &openWorld,
			},
		}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			c, cerr := callerFor(req)
			if cerr != nil {
				return failure(t.Name, cerr, "").callResult(), nil
			}
			return t.Invoke(ctx, c, req.Params.Arguments).callResult(), nil
		})
	}
	return s
}

// callResult is a result as MCP carries it. A success's structured content
// is what its output schema describes; an error's JSON travels as text
// alone, since it is no result of the tool's.
func (r Result) callResult() *mcp.CallToolResult {
	res := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: r.Text}}, IsError: r.IsError}
	if !r.IsError {
		res.StructuredContent = r.Structured
	}
	return res
}
