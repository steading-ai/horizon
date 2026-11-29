package mcptools

import (
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/protodoc"
)

// A tool's input schema is the procedure's request message, derived from
// its descriptor: the same fields, names, and enum spellings the service
// decodes, described by the contract's own comments (docs/adrs/010). Fields
// the server owns are left out, and fields the contract requires are
// required.

// builder builds one tool's schema, defining each message once under
// $defs and referring to it wherever it appears, so a schema stays as small
// as the contract it states and recursion needs no cut-off.
type builder struct {
	defs map[string]any
}

// inputSchema is the schema of a request message.
func inputSchema(md protoreflect.MessageDescriptor) map[string]any {
	b := &builder{defs: map[string]any{}}
	schema := b.object(md)
	if len(b.defs) > 0 {
		schema["$defs"] = b.defs
	}
	return schema
}

// ref is a reference to a message's definition, made on first use.
func (b *builder) ref(md protoreflect.MessageDescriptor) map[string]any {
	if s, ok := wellKnown(md); ok {
		return described(s, md.FullName())
	}
	name := string(md.FullName())
	if _, ok := b.defs[name]; !ok {
		b.defs[name] = map[string]any{}
		b.defs[name] = b.object(md)
	}
	return map[string]any{"$ref": "#/$defs/" + name}
}

// object is the schema of a message's own fields.
func (b *builder) object(md protoreflect.MessageDescriptor) map[string]any {
	properties := map[string]any{}
	var required []string
	fields := md.Fields()
	for i := range fields.Len() {
		fd := fields.Get(i)
		switch behavior(fd) {
		case horizonv1.FieldBehavior_FIELD_BEHAVIOR_OUTPUT_ONLY:
			continue
		case horizonv1.FieldBehavior_FIELD_BEHAVIOR_REQUIRED:
			if fd.ContainingOneof() == nil || fd.ContainingOneof().IsSynthetic() {
				required = append(required, string(fd.Name()))
			}
		}
		properties[string(fd.Name())] = described(b.field(fd), fd.FullName())
	}
	schema := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	// A message says in a sentence what it is; its fields say the rest.
	if first := firstSentence(unwrap(protodoc.Comment(md.FullName()))); first != "" {
		schema["description"] = first
	}
	s := schema
	for i := range md.Oneofs().Len() {
		o := md.Oneofs().Get(i)
		if o.IsSynthetic() {
			continue
		}
		var names []string
		for j := range o.Fields().Len() {
			names = append(names, string(o.Fields().Get(j).Name()))
		}
		note := "Give at most one of " + strings.Join(names, ", ") + "."
		if d, _ := s["description"].(string); d != "" {
			note = d + " " + note
		}
		s["description"] = note
	}
	return s
}

func (b *builder) field(fd protoreflect.FieldDescriptor) map[string]any {
	switch {
	case fd.IsMap():
		return map[string]any{"type": "object", "additionalProperties": b.value(fd.MapValue())}
	case fd.IsList():
		return map[string]any{"type": "array", "items": b.value(fd)}
	}
	return b.value(fd)
}

func (b *builder) value(fd protoreflect.FieldDescriptor) map[string]any {
	switch fd.Kind() {
	case protoreflect.EnumKind:
		return map[string]any{"type": "string", "enum": codec.EnumNames(fd.Enum())}
	case protoreflect.MessageKind, protoreflect.GroupKind:
		return b.ref(fd.Message())
	case protoreflect.BoolKind:
		return map[string]any{"type": "boolean"}
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return map[string]any{"type": "number"}
	case protoreflect.StringKind:
		return map[string]any{"type": "string"}
	case protoreflect.BytesKind:
		return map[string]any{"type": "string", "contentEncoding": "base64"}
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		// Proto JSON writes a 64-bit integer as a string and reads either.
		return map[string]any{"type": []string{"integer", "string"}}
	}
	return map[string]any{"type": "integer"}
}

// wellKnown is the schema of a protobuf well-known type in proto JSON, as
// the codec writes it: a field mask is an array of snake_case paths.
func wellKnown(md protoreflect.MessageDescriptor) (map[string]any, bool) {
	switch md.FullName() {
	case "google.protobuf.Timestamp":
		return map[string]any{"type": "string", "format": "date-time"}, true
	case "google.protobuf.Duration":
		return map[string]any{"type": "string"}, true
	case "google.protobuf.FieldMask":
		return map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, true
	case "google.protobuf.Struct":
		return map[string]any{"type": "object"}, true
	case "google.protobuf.Value":
		return map[string]any{}, true
	}
	return nil, false
}

// behavior is a field's horizon.v1.field_behavior.
func behavior(fd protoreflect.FieldDescriptor) horizonv1.FieldBehavior {
	b, _ := proto.GetExtension(fd.Options(), horizonv1.E_FieldBehavior).(horizonv1.FieldBehavior)
	return b
}

// described gives a schema the contract's comment on what it was derived
// from; a field's own comment wins over its message's.
func described(schema map[string]any, name protoreflect.FullName) map[string]any {
	if c := unwrap(protodoc.Comment(name)); c != "" {
		schema["description"] = c
	}
	return schema
}

// unwrap joins a comment's wrapped lines into paragraphs.
func unwrap(comment string) string {
	paragraphs := strings.Split(comment, "\n\n")
	for i, p := range paragraphs {
		paragraphs[i] = strings.Join(strings.Fields(p), " ")
	}
	return strings.TrimSpace(strings.Join(paragraphs, "\n\n"))
}

// firstSentence is the text up to and including the first full stop that
// ends a sentence.
func firstSentence(text string) string {
	for i := 0; i+1 < len(text); i++ {
		if text[i] == '.' && (text[i+1] == ' ' || text[i+1] == '\n') {
			return text[:i+1]
		}
	}
	return text
}
