// Package mcptools serves horizon's procedures as MCP tools. The tools are
// generated from the contract at build time, one per procedure, so the MCP
// surface cannot drift from the API (docs/adrs/010).
package mcptools

import (
	"context"
	"encoding/json"
	"fmt"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/steading-ai/horizon/gen/horizon/v1/horizonv1surface"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/surface"
)

// Caller calls one procedure of the service.
type Caller interface {
	Call(ctx context.Context, method protoreflect.MethodDescriptor, req, res proto.Message) error
}

// Tool is one procedure as an MCP tool.
type Tool struct {
	Name        string
	Description string
	InputSchema map[string]any
	// ReadOnly is true exactly when the procedure has no side effects.
	ReadOnly bool
	spec     *surface.Tool
}

// Tools are the MCP tools: one per procedure of HorizonService, in the
// contract's order, but for those whose surface excludes MCP. Their names,
// descriptions, annotations, and schemas are generated from the contract
// into horizonv1surface.
func Tools() []*Tool {
	out := make([]*Tool, 0, len(horizonv1surface.HorizonServiceTools))
	for i := range horizonv1surface.HorizonServiceTools {
		spec := &horizonv1surface.HorizonServiceTools[i]
		var schema map[string]any
		if err := json.Unmarshal(spec.Schema, &schema); err != nil {
			// The schema is generated JSON embedded in the binary, so a
			// failure here is a broken build, not a runtime condition.
			panic(fmt.Sprintf("mcptools: the generated schema of %s is unreadable: %v", spec.Name, err))
		}
		out = append(out, &Tool{Name: spec.Name, Description: spec.Description, InputSchema: schema, ReadOnly: spec.ReadOnly, spec: spec})
	}
	return out
}

// Result is a tool's answer: the response as horizon's JSON, or an error.
type Result struct {
	// Text is the JSON the content carries.
	Text string
	// Structured is the same JSON as an object.
	Structured map[string]any
	IsError    bool
}

// Invoke decodes args as the procedure's request, minting an idempotency
// key the caller left out, calls the service, and renders the response.
func (t *Tool) Invoke(ctx context.Context, c Caller, args json.RawMessage) Result {
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	req := t.spec.NewRequest()
	if err := codec.Unmarshal(args, req); err != nil {
		return failure(t.Name, argumentError{err}, "")
	}
	// A mutation's key is minted when left out, and every mutation's
	// result names its key, so a retry under it returns the same content.
	keyed, _ := t.spec.Key(req)
	res := t.spec.NewResponse()
	if err := c.Call(ctx, t.spec.Method, req, res); err != nil {
		return failure(t.Name, err, keyed)
	}
	raw, err := codec.Marshal(res)
	if err != nil {
		return failure(t.Name, fmt.Errorf("encode response: %w", err), keyed)
	}
	var structured map[string]any
	if err := json.Unmarshal(raw, &structured); err != nil {
		return failure(t.Name, fmt.Errorf("encode response: %w", err), keyed)
	}
	if keyed != "" {
		structured["idempotency_key"] = keyed
	}
	text, _ := json.MarshalIndent(structured, "", "  ")
	return Result{Text: string(text), Structured: structured}
}
