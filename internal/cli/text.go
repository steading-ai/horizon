package cli

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/steading-ai/horizon/internal/codec"
)

// Text output is for a person, and may change between releases; -o json is
// the stable form (docs/cli.md). A resource reads as one line: what it is,
// its title, its ID, its state, its revision, and when it last changed, in
// the local time zone with the zone named. A list of resources is a table
// of those lines, and anything else is its fields, one per line, nested
// messages indented beneath their name.

// textTime is how a timestamp reads: local time, to the second, with the
// zone it is in.
const textTime = "2006-01-02 15:04:05 MST"

// writeText lays msg out for a person.
func writeText(w io.Writer, msg proto.Message) error {
	t := &textWriter{w: w}
	t.fields(msg.ProtoReflect(), "", true)
	return t.err
}

type textWriter struct {
	w   io.Writer
	err error
}

func (t *textWriter) printf(format string, args ...any) {
	if t.err == nil {
		_, t.err = fmt.Fprintf(t.w, format, args...)
	}
}

// fields writes every set field of m. At the top of a response a resource
// gets its summary line and then its own fields; deeper down it gets the
// line alone.
func (t *textWriter) fields(m protoreflect.Message, indent string, top bool) {
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		if !m.Has(f) {
			// At the top of a response an empty list says so, so none
			// reads differently from nothing printed.
			if top && f.IsList() && f.Message() != nil {
				t.printf("%s%s: none\n", indent, f.Name())
			}
			continue
		}
		v := m.Get(f)
		name := string(f.Name())
		switch {
		case f.IsMap():
			t.printf("%s%s:\n", indent, name)
			v.Map().Range(func(k protoreflect.MapKey, mv protoreflect.Value) bool {
				t.printf("%s  %s: %s\n", indent, k.String(), scalarText(f.MapValue(), mv))
				return true
			})
		case f.IsList():
			t.list(f, v.List(), name, indent)
		case f.Message() != nil:
			t.single(v.Message(), name, indent, top)
		default:
			t.scalar(name, scalarText(f, v), indent)
		}
	}
}

// details writes a resource's fields beneath its summary line, but for the
// ID and kind the line already shows.
func (t *textWriter) details(m protoreflect.Message, indent string) {
	shown := proto.Clone(m.Interface()).ProtoReflect()
	for _, name := range []protoreflect.Name{"id", "kind"} {
		if f := shown.Descriptor().Fields().ByName(name); f != nil && f.Message() == nil {
			shown.Clear(f)
		}
	}
	t.fields(shown, indent, false)
}

func (t *textWriter) scalar(name, text, indent string) {
	if strings.Contains(text, "\n") {
		t.printf("%s%s: |\n", indent, name)
		for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
			t.printf("%s  %s\n", indent, line)
		}
		return
	}
	t.printf("%s%s: %s\n", indent, name, text)
}

func (t *textWriter) single(m protoreflect.Message, name, indent string, top bool) {
	if s, ok := oneLine(m); ok {
		t.printf("%s%s: %s\n", indent, name, s)
		return
	}
	if cols, ok := summary(m); ok {
		for len(cols) > 0 && cols[len(cols)-1] == "" {
			cols = cols[:len(cols)-1]
		}
		t.printf("%s%s: %s\n", indent, name, strings.Join(cols, "  "))
		if top {
			t.details(inner(m), indent+"  ")
		}
		return
	}
	var b strings.Builder
	sub := &textWriter{w: &b}
	sub.fields(m, indent+"  ", false)
	if sub.err != nil {
		t.err = sub.err
		return
	}
	if b.Len() == 0 {
		t.printf("%s%s: none\n", indent, name)
		return
	}
	t.printf("%s%s:\n%s", indent, name, b.String())
}

func (t *textWriter) list(f protoreflect.FieldDescriptor, l protoreflect.List, name, indent string) {
	if l.Len() == 0 {
		return
	}
	var items []string
	if f.Message() == nil {
		for i := range l.Len() {
			items = append(items, scalarText(f, l.Get(i)))
		}
	} else if _, ok := oneLine(l.Get(0).Message()); ok {
		for i := range l.Len() {
			s, _ := oneLine(l.Get(i).Message())
			items = append(items, s)
		}
	}
	if items != nil {
		// Short values share a line; longer ones get a line each.
		if joined := strings.Join(items, ", "); len(indent)+len(name)+len(joined) <= 80 {
			t.printf("%s%s: %s\n", indent, name, joined)
			return
		}
		t.printf("%s%s:\n", indent, name)
		for _, item := range items {
			t.printf("%s  - %s\n", indent, item)
		}
		return
	}
	if _, ok := summary(l.Get(0).Message()); ok {
		t.printf("%s%s:\n", indent, name)
		tw := tabwriter.NewWriter(t.w, 0, 0, 2, ' ', 0)
		for i := range l.Len() {
			m := l.Get(i).Message()
			cols, _ := summary(m)
			for len(cols) > 0 && cols[len(cols)-1] == "" {
				cols = cols[:len(cols)-1]
			}
			if t.err == nil {
				_, t.err = fmt.Fprintf(tw, "%s  %s\n", indent, strings.Join(cols, "\t"))
			}
			// A search hit is worth its excerpts, beneath it. A line
			// without a tab ends a column block, so flush first.
			if matches := excerpts(m); len(matches) > 0 && t.err == nil {
				t.err = tw.Flush()
				for _, e := range matches {
					t.printf("%s      %s\n", indent, e)
				}
			}
		}
		if t.err == nil {
			t.err = tw.Flush()
		}
		return
	}
	// Anything else is a list of blocks, each beginning on its bullet's
	// line, as YAML writes them.
	t.printf("%s%s:\n", indent, name)
	for i := range l.Len() {
		var b strings.Builder
		sub := &textWriter{w: &b}
		sub.fields(l.Get(i).Message(), indent+"    ", false)
		if sub.err != nil {
			t.err = sub.err
			return
		}
		block := b.String()
		if block == "" {
			t.printf("%s  - none\n", indent)
			continue
		}
		t.printf("%s  - %s", indent, strings.TrimPrefix(block, indent+"    "))
	}
}

// excerpts are a search hit's matched excerpts, each with its field.
func excerpts(m protoreflect.Message) []string {
	if m.Descriptor().FullName() != "horizon.v1.SearchHit" {
		return nil
	}
	f := m.Descriptor().Fields().ByName("matches")
	l := m.Get(f).List()
	var out []string
	for i := range l.Len() {
		match := l.Get(i).Message()
		out = append(out, text(match, "field")+": "+strings.Join(strings.Fields(text(match, "excerpt")), " "))
	}
	return out
}

// oneLine is a message whose whole content reads as one value: a
// timestamp, a field mask, a reference to a resource, a link between two,
// a choice that carries nothing, or a state.
func oneLine(m protoreflect.Message) (string, bool) {
	if m == nil {
		return "", false
	}
	switch m.Descriptor().FullName() {
	case "google.protobuf.Timestamp":
		ts, ok := m.Interface().(*timestamppb.Timestamp)
		if !ok {
			return "", false
		}
		return ts.AsTime().In(time.Local).Format(textTime), true
	case "google.protobuf.FieldMask":
		return strings.Join(listOf(m, "paths"), ", "), true
	case "horizon.v1.ResourceRef":
		return text(m, "type") + "/" + text(m, "id"), true
	case "horizon.v1.Unit":
		return "yes", true
	case "horizon.v1.RecordState":
		return payloadState(m), true
	case "horizon.v1.Link":
		kind := text(m, "relation")
		if kind == "" {
			kind = text(m, "structural")
		}
		line, _ := oneLine(field(m, "from"))
		to, _ := oneLine(field(m, "to"))
		return line + " " + kind + " " + to, true
	case "horizon.v1.ExternalKey":
		return text(m, "namespace") + ":" + text(m, "key"), true
	case "horizon.v1.Actor", "horizon.v1.Principal":
		name := text(m, "display_name")
		if name == "" {
			name = text(m, "name")
		}
		if kind := text(m, "kind"); kind != "" {
			name += " (" + kind + ")"
		}
		return name, true
	}
	return "", false
}

// summary is the columns a resource reads as on one line, and whether m is
// one: a resource with an ID and metadata, a Resource holding one, a
// ChangeSet, or a search hit, roadmap entry, area entry, or mutated
// resource that carries one.
func summary(m protoreflect.Message) ([]string, bool) {
	if m == nil {
		return nil, false
	}
	md := m.Descriptor()
	switch md.FullName() {
	case "horizon.v1.Resource":
		if in := inner(m); in != m {
			return summary(in)
		}
		return nil, false
	case "horizon.v1.ChangeSet":
		writer := ""
		if w := field(m, "writer"); w != nil {
			writer, _ = oneLine(w)
		}
		return []string{"changeset", "#" + text(m, "sequence"), text(m, "procedure"), writer, text(m, "id"), timeText(field(m, "committed_at"))}, true
	case "horizon.v1.SearchHit":
		kind := text(m, "kind")
		if kind == "" {
			kind = text(field(m, "resource"), "type")
		}
		return []string{kind, firstLine(text(m, "title")), text(field(m, "resource"), "id"), payloadState(field(m, "state"))}, true
	case "horizon.v1.AreaEntry":
		// The tree reads by indentation: each area beneath its parent.
		cols, ok := summary(field(m, "area"))
		if ok {
			depth, _ := strconv.Atoi(text(m, "depth"))
			cols[1] = strings.Repeat("  ", depth) + cols[1]
		}
		return cols, ok
	case "horizon.v1.RoadmapEntry":
		cols, ok := summary(field(m, "subject"))
		if !ok {
			return nil, false
		}
		horizon := text(field(m, "placement"), "horizon")
		if horizon == "" {
			horizon = "unscheduled"
		}
		return append(cols, horizon, text(m, "source")), true
	case "horizon.v1.MutatedResource":
		return summary(field(m, "resource"))
	case "horizon.v1.Allocation":
		// An allocation is part of its commitment's revision, so it has an
		// ID but no metadata of its own.
		return []string{"allocation", title(m), text(m, "id"), text(m, "intent"), "", ""}, true
	}
	if md.Fields().ByName("id") == nil || md.Fields().ByName("meta") == nil {
		return nil, false
	}
	meta := field(m, "meta")
	return []string{label(m), title(m), text(m, "id"), stateOf(m), "rev " + text(meta, "revision"), timeText(field(meta, "updated_at"))}, true
}

// inner is the resource a Resource holds, or m itself.
func inner(m protoreflect.Message) protoreflect.Message {
	if m.Descriptor().FullName() != "horizon.v1.Resource" {
		return m
	}
	f := m.WhichOneof(m.Descriptor().Oneofs().ByName("resource"))
	if f == nil {
		return m
	}
	return m.Get(f).Message()
}

// label is what kind of resource m is: a record's kind, or the type.
func label(m protoreflect.Message) string {
	if k := text(m, "kind"); k != "" && m.Descriptor().FullName() == "horizon.v1.Record" {
		return k
	}
	name := strings.TrimPrefix(string(m.Descriptor().Name()), "Planning")
	return strings.ToLower(name)
}

// title is the words a person knows the resource by.
func title(m protoreflect.Message) string {
	switch m.Descriptor().FullName() {
	case "horizon.v1.Relation":
		return endpoint(field(m, "source")) + " " + text(m, "kind") + " " + endpoint(field(m, "target"))
	case "horizon.v1.PlanningPlacement":
		return text(m, "subject_id")
	case "horizon.v1.Assessment":
		return "of " + text(m, "outcome_id") + " as of " + timeText(field(m, "as_of"))
	case "horizon.v1.Allocation":
		return strings.TrimSpace(text(m, "amount") + " " + text(m, "unit") + " of " + text(m, "resource"))
	}
	for _, name := range []string{"title", "name", "label", "choice", "uri", "body"} {
		if s := firstLine(text(m, name)); s != "" {
			return s
		}
	}
	return ""
}

func endpoint(m protoreflect.Message) string {
	if m == nil {
		return ""
	}
	return text(m, "type") + "/" + text(m, "id")
}

// stateOf is a resource's state: a record's payload state, an assessment's
// judgment, a contribution's or relation's kind, a placement's horizon,
// with archived, retracted, or removed beside it.
func stateOf(m protoreflect.Message) string {
	var parts []string
	if m.Descriptor().FullName() == "horizon.v1.Record" {
		if f := m.WhichOneof(m.Descriptor().Oneofs().ByName("payload")); f != nil {
			parts = append(parts, text(m.Get(f).Message(), "state"))
		}
	}
	for _, name := range []string{"state", "judgment", "horizon"} {
		if s := text(m, name); s != "" {
			parts = append(parts, s)
		}
	}
	if m.Descriptor().FullName() == "horizon.v1.Contribution" {
		parts = append(parts, text(m, "kind"))
	}
	for _, name := range []string{"archived", "retracted", "removed"} {
		if f := m.Descriptor().Fields().ByName(protoreflect.Name(name)); f != nil && f.Kind() == protoreflect.BoolKind && m.Get(f).Bool() {
			parts = append(parts, name)
		}
	}
	return strings.Join(parts, " ")
}

// payloadState is a RecordState's one state, by its short name.
func payloadState(m protoreflect.Message) string {
	if m == nil {
		return ""
	}
	o := m.Descriptor().Oneofs().ByName("state")
	if o == nil {
		return ""
	}
	f := m.WhichOneof(o)
	if f == nil {
		return ""
	}
	return scalarText(f, m.Get(f))
}

// field is the set message field of m named name, or nil.
func field(m protoreflect.Message, name string) protoreflect.Message {
	if m == nil {
		return nil
	}
	f := m.Descriptor().Fields().ByName(protoreflect.Name(name))
	if f == nil || f.Message() == nil || f.IsList() || f.IsMap() || !m.Has(f) {
		return nil
	}
	return m.Get(f).Message()
}

// text is the scalar field of m named name as text, empty when it is unset
// or not a scalar.
func text(m protoreflect.Message, name string) string {
	if m == nil {
		return ""
	}
	f := m.Descriptor().Fields().ByName(protoreflect.Name(name))
	if f == nil || f.IsList() || f.IsMap() || f.Message() != nil || !m.Has(f) {
		return ""
	}
	return scalarText(f, m.Get(f))
}

func listOf(m protoreflect.Message, name string) []string {
	f := m.Descriptor().Fields().ByName(protoreflect.Name(name))
	if f == nil || !f.IsList() {
		return nil
	}
	l := m.Get(f).List()
	out := make([]string, 0, l.Len())
	for i := range l.Len() {
		out = append(out, l.Get(i).String())
	}
	return out
}

func timeText(m protoreflect.Message) string {
	if m == nil {
		return ""
	}
	s, _ := oneLine(m)
	return s
}

// scalarText is a scalar value as a person reads it: an enum by its short
// name, a boolean as yes or no.
func scalarText(f protoreflect.FieldDescriptor, v protoreflect.Value) string {
	switch f.Kind() {
	case protoreflect.EnumKind:
		if ev := f.Enum().Values().ByNumber(v.Enum()); ev != nil {
			return codec.Short(f.Enum(), string(ev.Name()))
		}
		return strconv.Itoa(int(v.Enum()))
	case protoreflect.BoolKind:
		if v.Bool() {
			return "yes"
		}
		return "no"
	case protoreflect.MessageKind, protoreflect.GroupKind:
		s, _ := oneLine(v.Message())
		return s
	case protoreflect.BytesKind:
		return fmt.Sprintf("%d bytes", len(v.Bytes()))
	}
	return v.String()
}

// firstLine is a string's first line, cut to a width that fits a table.
func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	const width = 60
	if r := []rune(s); len(r) > width {
		return string(r[:width-1]) + "…"
	}
	return s
}
