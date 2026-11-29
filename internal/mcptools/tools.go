// Package mcptools serves horizon's procedures as MCP tools. The tools are
// derived from the contract at startup, one per procedure, so the MCP
// surface cannot drift from the API (docs/adrs/010).
package mcptools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/protodoc"
	"github.com/steading-ai/horizon/internal/ulid"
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
	method   protoreflect.MethodDescriptor
}

// Tools are the MCP tools: one per procedure of HorizonService, in the
// contract's order, but for those whose surface excludes MCP.
func Tools() []*Tool {
	service := horizonv1.File_horizon_v1_service_proto.Services().ByName("HorizonService")
	var out []*Tool
	for i := range service.Methods().Len() {
		m := service.Methods().Get(i)
		surface, _ := proto.GetExtension(m.Options(), horizonv1.E_Surface).(*horizonv1.MethodSurface)
		if surface.GetMcpExclude() {
			continue
		}
		out = append(out, toolFor(m))
	}
	return out
}

func toolFor(m protoreflect.MethodDescriptor) *Tool {
	opts, _ := m.Options().(*descriptorpb.MethodOptions)
	readOnly := opts.GetIdempotencyLevel() == descriptorpb.MethodOptions_NO_SIDE_EFFECTS
	schema := inputSchema(m.Input())
	t := &Tool{Name: snake(string(m.Name())), ReadOnly: readOnly, method: m, InputSchema: schema}
	desc := unwrap(protodoc.Comment(m.FullName()))
	if key := m.Input().Fields().ByName("idempotency_key"); key != nil {
		// The tool mints a key the caller leaves out, so it is not required
		// here, and the schema says what to do with the one it returns.
		if req, ok := schema["required"].([]string); ok {
			kept := req[:0]
			for _, r := range req {
				if r != "idempotency_key" {
					kept = append(kept, r)
				}
			}
			if len(kept) == 0 {
				delete(schema, "required")
			} else {
				schema["required"] = kept
			}
		}
		if props, ok := schema["properties"].(map[string]any); ok {
			props["idempotency_key"] = map[string]any{"type": "string", "description": "Identifies this intended action. Omit it and the tool mints one, returned as idempotency_key; retry an unanswered or failed call with that same key, never a new one."}
		}
		desc += "\n\nThis writes one atomic ChangeSet: every resource it names changes, or none does, and nothing it does not name changes. A mutation of an existing resource gives expected_revision as last read; a stale one fails with the current revision, so reread before retrying. The result names its idempotency_key, minted when the call gives none; retrying with that key returns the original result without writing again, so give a key of your own when a lost response must be retried."
		if reaches(m.Input(), "horizon.v1.AuthorityBasis", map[protoreflect.FullName]bool{}) {
			desc += " It never activates a commitment unless the request names the active state, and activating or resuming one needs an authority basis citing a decision or reference."
		}
	} else if readOnly {
		desc += "\n\nThis reads; it changes nothing."
	}
	t.Description = desc
	return t
}

// reaches reports whether a message holds, at any depth, a field of the
// named message type.
func reaches(md protoreflect.MessageDescriptor, target protoreflect.FullName, seen map[protoreflect.FullName]bool) bool {
	if md.FullName() == target {
		return true
	}
	if seen[md.FullName()] {
		return false
	}
	seen[md.FullName()] = true
	fields := md.Fields()
	for i := range fields.Len() {
		if f := fields.Get(i); f.Message() != nil && reaches(f.Message(), target, seen) {
			return true
		}
	}
	return false
}

// snake is a procedure's name as a tool name: CreateRecord is create_record.
func snake(name string) string {
	var b strings.Builder
	for i, r := range name {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('_')
			}
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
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
	reqType, err := protoregistry.GlobalTypes.FindMessageByName(t.method.Input().FullName())
	if err != nil {
		return failure(t.Name, err, "")
	}
	req := reqType.New().Interface()
	if err := codec.Unmarshal(args, req); err != nil {
		return failure(t.Name, argumentError{err}, "")
	}
	// A mutation's key is minted when left out, and every mutation's
	// result names its key, so a retry under it returns the same content.
	minted, keyed := "", ""
	if key := req.ProtoReflect().Descriptor().Fields().ByName("idempotency_key"); key != nil {
		keyed = req.ProtoReflect().Get(key).String()
		if keyed == "" {
			minted = ulid.New()
			keyed = minted
			req.ProtoReflect().Set(key, protoreflect.ValueOfString(minted))
		}
	}
	resType, err := protoregistry.GlobalTypes.FindMessageByName(t.method.Output().FullName())
	if err != nil {
		return failure(t.Name, err, keyed)
	}
	res := resType.New().Interface()
	if err := c.Call(ctx, t.method, req, res); err != nil {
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
