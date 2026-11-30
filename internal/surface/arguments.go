package surface

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// Arguments turns a tool call's arguments into its request's JSON. The
// arguments say the same as the request in fewer words, and this is the
// one place the two are told apart:
//
//   - The fields of the message the tool inlines sit beside the request's
//     own, and move under it.
//   - A field mask among masks that the call leaves out is derived from the
//     message its paths address, wherever the request holds one: the mask
//     names each field that message gives a value, null being none, and a
//     field of one of its oneofs is a section whose own fields are named
//     beneath it.
//
// A request that gives its mask keeps it exactly, so every request the
// procedure takes can still be said.
func (t Tool) Arguments(raw json.RawMessage, masks []Mask) (json.RawMessage, error) {
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		raw = json.RawMessage("{}")
	}
	var args map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&args); err != nil {
		return nil, fmt.Errorf("the arguments are not a JSON object: %w", err)
	}
	md := t.Method.Input()
	if t.Inline != "" {
		if err := inline(args, md, t.Inline); err != nil {
			return nil, err
		}
	}
	if err := derive(args, md, masks); err != nil {
		return nil, err
	}
	return json.Marshal(args)
}

// inline moves the arguments naming fields of the inlined message under it.
func inline(args map[string]any, md protoreflect.MessageDescriptor, name string) error {
	f := md.Fields().ByName(protoreflect.Name(name))
	if f == nil || f.Message() == nil {
		return fmt.Errorf("%s has no message field %s", md.FullName(), name)
	}
	if _, ok := args[name]; ok {
		return fmt.Errorf("give %s's fields beside the others, not under %s", name, name)
	}
	inner := map[string]any{}
	for _, key := range sortedKeys(args) {
		switch {
		case fieldOf(md, key) != nil:
		case fieldOf(f.Message(), key) != nil:
			inner[key] = args[key]
			delete(args, key)
		default:
			// Said here, the refusal names the arguments the tool takes
			// rather than the request's fields they map onto.
			return fmt.Errorf("unknown argument %q; the arguments are %s", key, strings.Join(argumentNames(md, f), ", "))
		}
	}
	args[name] = inner
	return nil
}

// argumentNames are the arguments of a tool that inlines f's message into
// md's fields, sorted.
func argumentNames(md protoreflect.MessageDescriptor, f protoreflect.FieldDescriptor) []string {
	var names []string
	for _, m := range []protoreflect.MessageDescriptor{md, f.Message()} {
		for i := range m.Fields().Len() {
			if g := m.Fields().Get(i); g != f {
				names = append(names, string(g.Name()))
			}
		}
	}
	slices.Sort(names)
	return names
}

// derive fills in each mask left out of the object obj, read as md, and of
// every message it holds.
func derive(obj map[string]any, md protoreflect.MessageDescriptor, masks []Mask) error {
	for _, m := range masks {
		if m.Message != md.FullName() {
			continue
		}
		if err := deriveOne(obj, md, m); err != nil {
			return err
		}
	}
	for key, v := range obj {
		f := fieldOf(md, key)
		if f == nil || f.Message() == nil || f.IsMap() {
			continue
		}
		var values []any
		if f.IsList() {
			values, _ = v.([]any)
		} else {
			values = []any{v}
		}
		for _, value := range values {
			if inner, ok := value.(map[string]any); ok {
				if err := derive(inner, f.Message(), masks); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func deriveOne(obj map[string]any, md protoreflect.MessageDescriptor, m Mask) error {
	if _, given := lookup(obj, md, m.Field); given {
		return nil
	}
	pf := md.Fields().ByName(protoreflect.Name(m.Of))
	value, given := lookup(obj, md, m.Of)
	if !given || pf == nil || pf.Message() == nil {
		return nil
	}
	patch, ok := value.(map[string]any)
	if !ok {
		// The codec refuses a patch that is not an object.
		return nil
	}
	var paths []any
	for _, key := range sortedKeys(patch) {
		f := fieldOf(pf.Message(), key)
		if f == nil {
			// The codec refuses an unknown field, naming it.
			continue
		}
		if patch[key] == nil {
			// A null is no value: protojson reads it as unset, and a mask
			// derived from it would erase what the call never gave.
			continue
		}
		section, isSection := patch[key].(map[string]any)
		if o := f.ContainingOneof(); o != nil && !o.IsSynthetic() && f.Message() != nil && isSection {
			for _, sub := range sortedKeys(section) {
				if sf := fieldOf(f.Message(), sub); sf != nil && section[sub] != nil {
					paths = append(paths, string(f.Name())+"."+string(sf.Name()))
				}
			}
			continue
		}
		paths = append(paths, string(f.Name()))
	}
	if len(paths) > 0 {
		obj[m.Field] = paths
	}
	return nil
}

// lookup is the value of md's field name in obj, under either spelling
// protojson reads, and whether the call gave it.
func lookup(obj map[string]any, md protoreflect.MessageDescriptor, name string) (any, bool) {
	f := md.Fields().ByName(protoreflect.Name(name))
	if f == nil {
		return nil, false
	}
	if v, ok := obj[string(f.Name())]; ok {
		return v, true
	}
	v, ok := obj[f.JSONName()]
	return v, ok
}

// fieldOf is the field of md a JSON key names, by either spelling.
func fieldOf(md protoreflect.MessageDescriptor, key string) protoreflect.FieldDescriptor {
	if f := md.Fields().ByName(protoreflect.Name(key)); f != nil {
		return f
	}
	return md.Fields().ByJSONName(key)
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
