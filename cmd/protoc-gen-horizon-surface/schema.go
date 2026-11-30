package main

import (
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// A schema is built from the contract in one of three modes, each a JSON
// Schema of what one consumer sends or receives. The request mode is the
// procedure's request message exactly, as Connect and the CLI's --file
// take it. The tool mode is an MCP tool's arguments: the same request,
// with the service's mutation field's members beside the request's own
// rather than nested under it, 64-bit integers as numbers, and an update
// mask the tool can derive left to it. The result mode is what an MCP tool
// returns: every field, output-only ones included, typed but not
// described, since the input schema and --schema describe each field.
//
// Each describes the same message, so a value one mode admits maps onto
// exactly one request, and a schema stays as small as the contract it
// states: a message used once is written where it is used, and one used
// more than once, or by itself, is defined once under $defs by its name
// within the service's package.
type mode int

const (
	requestMode mode = iota
	toolMode
	resultMode
)

// schemaBuilder builds one schema.
type schemaBuilder struct {
	opts *options
	mode mode
	// pkg is the service's package, which definition names leave out.
	pkg protoreflect.FullName
	// uses counts the fields that hold each message, and recursive marks
	// a message that holds itself at some depth: either needs a definition.
	uses      map[protoreflect.FullName]int
	recursive map[protoreflect.FullName]bool
	defs      map[string]any
	// shared maps the message each tool takes beside its request's own
	// fields to that tool, whose schema states it.
	shared map[protoreflect.FullName]sharing
	// inlined is the root's inlined field, whose message's oneofs the root
	// object states beside the request's own.
	inlined protoreflect.FieldDescriptor
	err     error
}

// takeSharing removes the sharing a field's schema carries, on the value
// itself or on a list's or map's values, and returns it.
func takeSharing(schema map[string]any) (sharing, bool) {
	for _, s := range []any{schema, schema["items"], schema["additionalProperties"]} {
		if m, ok := s.(map[string]any); ok {
			if sh, ok := m[seeTool].(sharing); ok {
				delete(m, seeTool)
				return sh, true
			}
		}
	}
	return sharing{}, false
}

// sharing is the tool whose arguments state a message, and the request
// fields of its own, besides that message's, those arguments add.
type sharing struct {
	tool, less string
}

func (s sharing) note() string {
	return "Its fields are the " + s.tool + " tool's arguments, less " + s.less + "."
}

// seeTool is where a shared message's schema carries its sharing until the
// field holding it says so, after its own description.
const seeTool = "\x00see"

// root is the schema of a message whose own fields are fields, plus the
// fields of the message an inlined field holds, which sit beside them.
type root struct {
	md      protoreflect.MessageDescriptor
	inlined protoreflect.FieldDescriptor
}

// schema is the schema of r in mode m. In the tool mode, a message another
// tool takes beside its own request's fields, such as a mutation inside a
// ChangeSet, is named rather than restated: that tool's schema states it,
// and shared says what to call it.
func (o *options) schema(r root, m mode, shared map[protoreflect.FullName]sharing) (map[string]any, error) {
	b := &schemaBuilder{opts: o, mode: m, pkg: r.md.ParentFile().Package(),
		uses: map[protoreflect.FullName]int{}, recursive: map[protoreflect.FullName]bool{}, defs: map[string]any{}}
	if m == toolMode {
		b.shared = map[protoreflect.FullName]sharing{}
		for name, sh := range shared {
			if r.inlined == nil || r.inlined.Message().FullName() != name {
				b.shared[name] = sh
			}
		}
	}
	b.count(b.rootFields(r))
	b.inlined = r.inlined
	schema := b.object(r.md, b.rootFields(r))
	if len(b.defs) > 0 {
		schema["$defs"] = b.defs
	}
	return schema, b.err
}

// rootFields are the fields the root object carries.
func (b *schemaBuilder) rootFields(r root) []protoreflect.FieldDescriptor {
	fields := b.fields(r.md)
	if r.inlined == nil {
		return fields
	}
	fields = slices.DeleteFunc(fields, func(f protoreflect.FieldDescriptor) bool { return f == r.inlined })
	return append(fields, b.fields(r.inlined.Message())...)
}

// fields are the fields of md the mode carries: a request never sets an
// output-only one.
func (b *schemaBuilder) fields(md protoreflect.MessageDescriptor) []protoreflect.FieldDescriptor {
	var out []protoreflect.FieldDescriptor
	for i := range md.Fields().Len() {
		f := md.Fields().Get(i)
		if b.mode != resultMode && b.behavior(f) == "output_only" {
			continue
		}
		out = append(out, f)
	}
	return out
}

func (b *schemaBuilder) behavior(f protoreflect.FieldDescriptor) string {
	behavior, err := b.opts.behavior(f)
	b.fail(err)
	return behavior
}

func (b *schemaBuilder) fail(err error) {
	if err != nil && b.err == nil {
		b.err = err
	}
}

// held is the message a field's values are, when they are messages with
// fields of their own rather than a well-known type with a JSON form.
func held(f protoreflect.FieldDescriptor) protoreflect.MessageDescriptor {
	if f.IsMap() {
		f = f.MapValue()
	}
	md := f.Message()
	if md == nil {
		return nil
	}
	if _, ok := wellKnown(md); ok {
		return nil
	}
	return md
}

// count walks every message the root reaches, once each, counting the
// fields that hold it and finding the ones that hold themselves.
func (b *schemaBuilder) count(fields []protoreflect.FieldDescriptor) {
	var walk func(fields []protoreflect.FieldDescriptor, path []protoreflect.FullName)
	walk = func(fields []protoreflect.FieldDescriptor, path []protoreflect.FullName) {
		for _, f := range fields {
			md := held(f)
			if md == nil {
				continue
			}
			if _, ok := b.shared[md.FullName()]; ok {
				continue
			}
			name := md.FullName()
			if slices.Contains(path, name) {
				b.recursive[name] = true
				continue
			}
			b.uses[name]++
			if b.uses[name] == 1 {
				walk(b.fields(md), append(path, name))
			}
		}
	}
	walk(fields, nil)
}

// ref is a message's schema where a field holds it: written in place when
// it is held once, and otherwise a reference to its one definition.
func (b *schemaBuilder) ref(md protoreflect.MessageDescriptor) map[string]any {
	if s, ok := wellKnown(md); ok {
		return s
	}
	if sh, ok := b.shared[md.FullName()]; ok {
		return map[string]any{"type": "object", seeTool: sh}
	}
	if b.uses[md.FullName()] <= 1 && !b.recursive[md.FullName()] {
		return b.object(md, b.fields(md))
	}
	name := strings.TrimPrefix(string(md.FullName()), string(b.pkg)+".")
	if _, ok := b.defs[name]; !ok {
		b.defs[name] = map[string]any{}
		b.defs[name] = b.object(md, b.fields(md))
	}
	return map[string]any{"$ref": "#/$defs/" + name}
}

// object is the schema of a message's fields.
func (b *schemaBuilder) object(md protoreflect.MessageDescriptor, fields []protoreflect.FieldDescriptor) map[string]any {
	properties := map[string]any{}
	var required []string
	// A message whose every field holds the arguments of the tool of the
	// field's name, such as a ChangeSet's operation, says so once.
	var common *sharing
	notes := map[string]string{}
	for _, f := range fields {
		if b.mode != resultMode && b.behavior(f) == "required" && (f.ContainingOneof() == nil || f.ContainingOneof().IsSynthetic()) {
			required = append(required, string(f.Name()))
		}
		schema := b.field(f)
		if sh, ok := takeSharing(schema); ok {
			notes[string(f.Name())] = sh.note()
			if common == nil || (common.less == sh.less && sh.tool == string(f.Name())) {
				if sh.tool == string(f.Name()) {
					common = &sh
				}
			} else {
				common = &sharing{}
			}
		}
		properties[string(f.Name())] = schema
	}
	allShared := common != nil && common.tool != "" && len(notes) == len(fields)
	for _, f := range fields {
		note := notes[string(f.Name())]
		if allShared {
			note = ""
		}
		properties[string(f.Name())] = b.described(properties[string(f.Name())].(map[string]any), f, note)
	}
	schema := map[string]any{"type": "object", "properties": properties}
	if b.mode == resultMode {
		// A result may gain fields; a client reading it should not refuse
		// one it does not know.
		return schema
	}
	schema["additionalProperties"] = false
	if len(required) > 0 {
		schema["required"] = required
	}
	// A message says in a sentence what it is; its fields say the rest.
	if first := firstSentence(unprefixed(unwrapTrimmed(comment(md)), string(md.Name()))); first != "" {
		schema["description"] = first
	}
	b.oneofs(schema, md, fields)
	if allShared {
		schema["description"] = strings.TrimSpace(fmt.Sprint(schema["description"], " Each field's own fields are the arguments of the tool of its name, less ", common.less, "."))
	}
	return schema
}

// oneofs states each oneof's rule in a sentence a reader takes in, and a
// rule a validator can check as a constraint: a message that is nothing but
// its oneof is one choice among its fields, said without listing them, and
// a required choice among some of a message's fields is one of them. That
// a request sets at most one member is the decoder's own rule, which it
// states when a request breaks it.
func (b *schemaBuilder) oneofs(schema map[string]any, md protoreflect.MessageDescriptor, fields []protoreflect.FieldDescriptor) {
	var constraints []any
	var notes []string
	var all []protoreflect.OneofDescriptor
	for i := range md.Oneofs().Len() {
		all = append(all, md.Oneofs().Get(i))
	}
	if b.inlined != nil && md == b.inlined.ContainingMessage() {
		inner := b.inlined.Message().Oneofs()
		for i := range inner.Len() {
			all = append(all, inner.Get(i))
		}
	}
	for _, o := range all {
		if o.IsSynthetic() {
			continue
		}
		var names []string
		for j := range o.Fields().Len() {
			if f := o.Fields().Get(j); slices.Contains(fields, f) {
				names = append(names, string(f.Name()))
			}
		}
		required, err := b.opts.oneofRequired(o)
		b.fail(err)
		switch {
		case len(names) == len(fields):
			schema["maxProperties"] = 1
			if required {
				schema["minProperties"] = 1
				notes = append(notes, "Give exactly one of its fields.")
			} else {
				notes = append(notes, "Give at most one of its fields.")
			}
		case required:
			var alternatives []any
			for _, n := range names {
				alternatives = append(alternatives, map[string]any{"required": []string{n}})
			}
			constraints = append(constraints, map[string]any{"oneOf": alternatives})
			notes = append(notes, "Give exactly one of "+strings.Join(names, ", ")+".")
		default:
			notes = append(notes, "Give at most one of "+strings.Join(names, ", ")+".")
		}
	}
	switch len(constraints) {
	case 0:
	case 1:
		for k, v := range constraints[0].(map[string]any) {
			schema[k] = v
		}
	default:
		schema["allOf"] = constraints
	}
	if len(notes) > 0 {
		note := strings.Join(notes, " ")
		if d, _ := schema["description"].(string); d != "" {
			note = d + " " + note
		}
		schema["description"] = note
	}
}

func (b *schemaBuilder) field(f protoreflect.FieldDescriptor) map[string]any {
	switch {
	case f.IsMap():
		return map[string]any{"type": "object", "additionalProperties": b.value(f.MapValue())}
	case f.IsList():
		return map[string]any{"type": "array", "items": b.value(f)}
	}
	return b.value(f)
}

func (b *schemaBuilder) value(f protoreflect.FieldDescriptor) map[string]any {
	switch f.Kind() {
	case protoreflect.EnumKind:
		return map[string]any{"type": "string", "enum": enumNames(f.Enum())}
	case protoreflect.MessageKind, protoreflect.GroupKind:
		return b.ref(f.Message())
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
		switch b.mode {
		case requestMode:
			// Proto JSON writes a 64-bit integer as a string and reads
			// either; an MCP tool reads a number.
			return map[string]any{"type": []string{"integer", "string"}}
		case resultMode:
			// A result writes a number, but for one beyond what a double
			// holds exactly, which stays a string.
			return map[string]any{"type": []string{"integer", "string"}}
		}
	}
	return map[string]any{"type": "integer"}
}

// described gives a schema the comment on the field it was built for,
// which wins over its message's, then note, and in the tool mode says what
// the tool derives when the field is left out. A result is not described.
func (b *schemaBuilder) described(schema map[string]any, f protoreflect.FieldDescriptor, note string) map[string]any {
	if b.mode == resultMode {
		return schema
	}
	c := strings.TrimSpace(unprefixed(unwrapTrimmed(comment(f)), string(f.Name())) + " " + note)
	if b.mode == toolMode {
		of, err := b.opts.maskOf(f)
		b.fail(err)
		if of != "" {
			c += " Omit it, and every field " + of + " gives is assigned: each of its fields, and each field of a section it gives, such as outcome.criteria."
		}
	}
	if c != "" {
		schema["description"] = c
	}
	return schema
}

// unprefixed is a comment without the name it opens with, which the
// property or definition it describes already carries: "locator identifies
// the part" is "Identifies the part", and "revision is the revision" is "The
// revision".
func unprefixed(text, name string) string {
	rest, ok := strings.CutPrefix(text, name+" ")
	if !ok || rest == "" {
		return text
	}
	for _, verb := range []string{"is ", "are "} {
		if r, ok := strings.CutPrefix(rest, verb); ok && r != "" {
			rest = r
			break
		}
	}
	return strings.ToUpper(rest[:1]) + rest[1:]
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

// inlinable reports why a request's field cannot have its message's
// fields beside the request's own: a name the two share would be
// ambiguous.
func inlinable(md protoreflect.MessageDescriptor, f protoreflect.FieldDescriptor) error {
	if f.Message() == nil || f.IsList() || f.IsMap() {
		return fmt.Errorf("%s is not a single message field, so its fields cannot sit beside the request's", f.Name())
	}
	inner := f.Message().Fields()
	for i := range inner.Len() {
		if other := md.Fields().ByName(inner.Get(i).Name()); other != nil && other != f {
			return fmt.Errorf("%s.%s and the request's own %s would share one argument name", f.Name(), inner.Get(i).Name(), other.Name())
		}
	}
	return nil
}
