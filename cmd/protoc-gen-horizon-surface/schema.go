package main

import (
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// A tool's input schema is the procedure's request message: the same
// fields, names, and enum spellings the service decodes, described by the
// contract's own comments. Fields the server owns are left out, and fields
// the contract requires are required.

// schemaBuilder builds one tool's schema, defining each message once under
// $defs and referring to it wherever it appears, so a schema stays as small
// as the contract it states and recursion needs no cut-off.
type schemaBuilder struct {
	opts *options
	defs map[string]any
	err  error
}

// inputSchema is the schema of a request message.
func (o *options) inputSchema(md protoreflect.MessageDescriptor) (map[string]any, error) {
	b := &schemaBuilder{opts: o, defs: map[string]any{}}
	schema := b.object(md)
	if len(b.defs) > 0 {
		schema["$defs"] = b.defs
	}
	return schema, b.err
}

// ref is a reference to a message's definition, made on first use.
func (b *schemaBuilder) ref(md protoreflect.MessageDescriptor) map[string]any {
	if s, ok := wellKnown(md); ok {
		return described(s, md)
	}
	name := string(md.FullName())
	if _, ok := b.defs[name]; !ok {
		b.defs[name] = map[string]any{}
		b.defs[name] = b.object(md)
	}
	return map[string]any{"$ref": "#/$defs/" + name}
}

// object is the schema of a message's own fields.
func (b *schemaBuilder) object(md protoreflect.MessageDescriptor) map[string]any {
	properties := map[string]any{}
	var required []string
	fields := md.Fields()
	for i := range fields.Len() {
		fd := fields.Get(i)
		behavior, err := b.opts.behavior(fd)
		if err != nil && b.err == nil {
			b.err = err
		}
		switch behavior {
		case "output_only":
			continue
		case "required":
			if fd.ContainingOneof() == nil || fd.ContainingOneof().IsSynthetic() {
				required = append(required, string(fd.Name()))
			}
		}
		properties[string(fd.Name())] = described(b.field(fd), fd)
	}
	schema := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	// A message says in a sentence what it is; its fields say the rest.
	if first := firstSentence(unwrapTrimmed(comment(md))); first != "" {
		schema["description"] = first
	}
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
		if d, _ := schema["description"].(string); d != "" {
			note = d + " " + note
		}
		schema["description"] = note
	}
	return schema
}

func (b *schemaBuilder) field(fd protoreflect.FieldDescriptor) map[string]any {
	switch {
	case fd.IsMap():
		return map[string]any{"type": "object", "additionalProperties": b.value(fd.MapValue())}
	case fd.IsList():
		return map[string]any{"type": "array", "items": b.value(fd)}
	}
	return b.value(fd)
}

func (b *schemaBuilder) value(fd protoreflect.FieldDescriptor) map[string]any {
	switch fd.Kind() {
	case protoreflect.EnumKind:
		return map[string]any{"type": "string", "enum": enumNames(fd.Enum())}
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

// wellKnown is the schema of a protobuf well-known type in proto JSON: a
// field mask is an array of snake_case paths.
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

// described gives a schema the comment on the declaration it was built
// from; a field's own comment wins over its message's.
func described(schema map[string]any, d protoreflect.Descriptor) map[string]any {
	if c := unwrapTrimmed(comment(d)); c != "" {
		schema["description"] = c
	}
	return schema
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
