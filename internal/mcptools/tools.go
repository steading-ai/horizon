// Package mcptools serves horizon's procedures as MCP tools. The tools are
// generated from the contract at build time, one per procedure, so the MCP
// surface cannot drift from the API (docs/adrs/010).
package mcptools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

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
	Title       string
	Description string
	InputSchema map[string]any
	// OutputSchema is the schema of what a successful call returns.
	OutputSchema map[string]any
	// ReadOnly is true exactly when the procedure has no side effects.
	ReadOnly bool
	spec     *surface.Tool
}

// Tools are the MCP tools: one per procedure of HorizonService, in the
// contract's order, but for those whose surface excludes MCP. Their names,
// titles, descriptions, annotations, and schemas are generated from the
// contract into horizonv1surface.
func Tools() []*Tool {
	out := make([]*Tool, 0, len(horizonv1surface.HorizonServiceTools))
	for i := range horizonv1surface.HorizonServiceTools {
		spec := &horizonv1surface.HorizonServiceTools[i]
		out = append(out, &Tool{Name: spec.Name, Title: spec.Title, Description: spec.Description,
			InputSchema: object(spec.Name, spec.Schema), OutputSchema: object(spec.Name, spec.ResultSchema), ReadOnly: spec.ReadOnly, spec: spec})
	}
	return out
}

// object is a generated schema as the map the MCP server sends.
func object(tool string, raw []byte) map[string]any {
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		// The schema is generated JSON embedded in the binary, so a
		// failure here is a broken build, not a runtime condition.
		panic(fmt.Sprintf("mcptools: a generated schema of %s is unreadable: %v", tool, err))
	}
	return schema
}

// Result is a tool's answer: the response as horizon's JSON, or an error.
type Result struct {
	// Text is the JSON the content carries.
	Text string
	// Structured is the same JSON as an object.
	Structured map[string]any
	IsError    bool
}

// Invoke turns args into the procedure's request, minting an idempotency
// key the caller left out, calls the service, and renders the response.
func (t *Tool) Invoke(ctx context.Context, c Caller, args json.RawMessage) Result {
	raw, err := t.spec.Arguments(args, horizonv1surface.HorizonServiceMasks)
	if err != nil {
		return failure(t.Name, argumentError{err}, "")
	}
	req := t.spec.NewRequest()
	if err := codec.Unmarshal(raw, req); err != nil {
		return failure(t.Name, argumentError{t.relative(err)}, "")
	}
	// A mutation's key is minted when left out, and every mutation's
	// result names its key, so a retry under it returns the same content.
	keyed, _ := t.spec.Key(req)
	res := t.spec.NewResponse()
	if err := c.Call(ctx, t.spec.Method, req, res); err != nil {
		return failure(t.Name, err, keyed)
	}
	out, err := codec.MarshalNumeric(res)
	if err != nil {
		return failure(t.Name, fmt.Errorf("encode response: %w", err), keyed)
	}
	var structured map[string]any
	dec := json.NewDecoder(bytes.NewReader(out))
	dec.UseNumber()
	if err := dec.Decode(&structured); err != nil {
		return failure(t.Name, fmt.Errorf("encode response: %w", err), keyed)
	}
	if keyed != "" {
		structured["idempotency_key"] = keyed
	}
	// One line: a reader is a model, for whom indentation is only tokens.
	text, _ := json.Marshal(structured)
	return Result{Text: string(text), Structured: structured}
}

// relative is a decoding error with its paths relative to the tool's
// arguments rather than the request: the inlined mutation's fields are the
// arguments' own, so "mutation.patch" is "patch".
func (t *Tool) relative(err error) error {
	if t.spec.Inline == "" {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), t.spec.Inline+".", ""))
}
