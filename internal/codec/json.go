package codec

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// The rewrite itself: a walk of a JSON document beside the descriptor of
// the message it encodes, changing the spelling of the strings that land
// on an enum field and copying everything else through untouched. The walk
// is driven entirely by protoreflect, so an enum added later is covered
// without anything being written for it.

// wellKnown is the package whose messages have JSON forms of their own. A
// timestamp, a duration, or a Struct is not an object of proto fields, so
// the walk stops at one rather than reading its JSON as a message.
const wellKnown = "google.protobuf."

// rewrite is how the walk changes what it finds: the spelling of an enum
// value, and the form of a field mask. Encoding emits short enum names and
// a mask as an array of proto field-name paths; decoding turns both back
// into what protojson requires.
type rewrite struct {
	enum func(protoreflect.EnumDescriptor, string) (string, error)
	mask func(json.RawMessage) (json.RawMessage, error)
	// int64, when set, rewrites the value of a 64-bit integer field.
	int64 func(json.RawMessage) (json.RawMessage, error)
}

var (
	toShort     = rewrite{enum: shortEnum, mask: maskToPaths}
	toCanonical = rewrite{enum: canonicalEnum, mask: pathsToMask}
	toNumeric   = rewrite{enum: shortEnum, mask: maskToPaths, int64: int64Number}
)

// maxExact is the largest integer a JSON number carries exactly to every
// reader, since most decode a number as a double.
const maxExact = 1<<53 - 1

// int64Number turns protojson's "42" into 42, leaving a value beyond what a
// double holds exactly as the string it was.
func int64Number(raw json.RawMessage) (json.RawMessage, error) {
	if opening(raw) != '"' {
		return raw, nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return nil, err
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil || n > maxExact || n < -maxExact {
		return raw, nil
	}
	return json.RawMessage(strconv.FormatInt(n, 10)), nil
}

// shortEnum spells a value the way horizon emits it.
func shortEnum(ed protoreflect.EnumDescriptor, name string) (string, error) {
	return Short(ed, name), nil
}

// canonicalEnum spells a value the way protojson requires. A spelling that
// names no value is refused here rather than left to protojson, which
// treats an unknown enum name as an absent field when it is discarding
// unknown fields: a misspelt state would silently become the default.
func canonicalEnum(ed protoreflect.EnumDescriptor, spelling string) (string, error) {
	v, ok := Value(ed, spelling)
	if !ok {
		return "", fmt.Errorf("%q is not one of %s", spelling, strings.Join(EnumNames(ed), ", "))
	}
	return string(v.Name()), nil
}

// fieldMask is the well-known type whose JSON form the codec replaces.
// protojson writes a mask as one comma-joined string of lowerCamel paths;
// horizon writes it as an array of paths in proto field names, as every
// other name on its JSON wire is (docs/adrs/004-wire-formats-and-error-details.md).
const fieldMask = "google.protobuf.FieldMask"

// maskToPaths turns protojson's "title,outcome.targetDate" into
// ["title","outcome.target_date"].
func maskToPaths(raw json.RawMessage) (json.RawMessage, error) {
	var joined string
	if err := json.Unmarshal(raw, &joined); err != nil {
		return raw, nil //nolint:nilerr // not protojson's form; leave it to the decoder
	}
	paths := []string{}
	if joined != "" {
		for path := range strings.SplitSeq(joined, ",") {
			paths = append(paths, snakePath(path))
		}
	}
	return json.Marshal(paths)
}

// pathsToMask turns an array of paths, or protojson's comma-joined string,
// in proto field names or lowerCamel, into the string protojson requires.
func pathsToMask(raw json.RawMessage) (json.RawMessage, error) {
	var paths []string
	switch opening(raw) {
	case '[':
		if err := json.Unmarshal(raw, &paths); err != nil {
			return nil, errors.New("expected an array of field paths")
		}
	case '"':
		var joined string
		if err := json.Unmarshal(raw, &joined); err != nil {
			return nil, err
		}
		if joined != "" {
			paths = strings.Split(joined, ",")
		}
	default:
		return raw, nil
	}
	camel := make([]string, len(paths))
	for i, path := range paths {
		if strings.ContainsAny(path, ", ") || path == "" {
			return nil, fmt.Errorf("%q is not a field path", path)
		}
		camel[i] = camelPath(path)
	}
	return json.Marshal(strings.Join(camel, ","))
}

// snakePath writes each segment of a lowerCamel path in proto field-name
// form: outcome.targetDate becomes outcome.target_date. Proto field names
// in horizon are lower snake case, so the mapping is exact.
func snakePath(path string) string {
	var b strings.Builder
	for _, r := range path {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte('_')
			b.WriteRune(r + ('a' - 'A'))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// camelPath writes each segment of a proto field-name path in lowerCamel,
// which is what protojson parses: outcome.target_date becomes
// outcome.targetDate. A path already in lowerCamel is unchanged.
func camelPath(path string) string {
	var b strings.Builder
	upper := false
	for _, r := range path {
		switch {
		case r == '_':
			upper = true
		case upper && r >= 'a' && r <= 'z':
			b.WriteRune(r - ('a' - 'A'))
			upper = false
		default:
			b.WriteRune(r)
			upper = false
		}
	}
	return b.String()
}

// rewriteMessage rewrites raw, a JSON value read as md. Anything that is
// not an object, and every well-known type, is returned as it came.
func rewriteMessage(raw json.RawMessage, md protoreflect.MessageDescriptor, rw rewrite) (json.RawMessage, error) {
	if md != nil && md.FullName() == fieldMask {
		return rw.mask(raw)
	}
	if md == nil || strings.HasPrefix(string(md.FullName()), wellKnown) || opening(raw) != '{' {
		return raw, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	out.WriteByte('{')
	for i := 0; dec.More(); i++ {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := tok.(string)
		if !ok {
			return nil, fmt.Errorf("codec: %s: object key is not a string", md.FullName())
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, err
		}
		if value, err = rewriteField(value, field(md, key), rw); err != nil {
			return nil, err
		}
		if i > 0 {
			out.WriteByte(',')
		}
		name, err := json.Marshal(key)
		if err != nil {
			return nil, err
		}
		out.Write(name)
		out.WriteByte(':')
		out.Write(value)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

// field is the field of md a JSON key names, by either spelling protojson
// accepts. An unknown key has no field and is copied through.
func field(md protoreflect.MessageDescriptor, key string) protoreflect.FieldDescriptor {
	if fd := md.Fields().ByJSONName(key); fd != nil {
		return fd
	}
	return md.Fields().ByName(protoreflect.Name(key))
}

// rewriteField rewrites the JSON value of one field, unwrapping the list
// or the map a repeated field carries.
func rewriteField(raw json.RawMessage, fd protoreflect.FieldDescriptor, rw rewrite) (json.RawMessage, error) {
	switch {
	case fd == nil:
		return raw, nil
	case fd.IsList():
		return rewriteList(raw, fd, rw)
	case fd.IsMap():
		return rewriteMap(raw, fd.MapValue(), rw)
	default:
		return rewriteSingular(raw, fd, rw)
	}
}

// rewriteSingular rewrites one value of fd's type: an enum's spelling, a
// message's fields, or nothing at all.
func rewriteSingular(raw json.RawMessage, fd protoreflect.FieldDescriptor, rw rewrite) (json.RawMessage, error) {
	switch fd.Kind() {
	case protoreflect.EnumKind:
		value, err := rewriteEnum(raw, fd.Enum(), rw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", fd.Name(), err)
		}
		return value, nil
	case protoreflect.MessageKind, protoreflect.GroupKind:
		return rewriteMessage(raw, fd.Message(), rw)
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		if rw.int64 != nil {
			return rw.int64(raw)
		}
		return raw, nil
	default:
		return raw, nil
	}
}

// rewriteEnum respells a JSON string naming a value of ed. An enum given
// as a number, or as null, is left alone.
func rewriteEnum(raw json.RawMessage, ed protoreflect.EnumDescriptor, rw rewrite) (json.RawMessage, error) {
	if opening(raw) != '"' {
		return raw, nil
	}
	var spelling string
	if err := json.Unmarshal(raw, &spelling); err != nil {
		return nil, err
	}
	respelt, err := rw.enum(ed, spelling)
	if err != nil {
		return nil, err
	}
	if respelt == spelling {
		return raw, nil
	}
	return json.Marshal(respelt)
}

// rewriteList rewrites every element of a repeated field's array.
func rewriteList(raw json.RawMessage, fd protoreflect.FieldDescriptor, rw rewrite) (json.RawMessage, error) {
	if opening(raw) != '[' {
		return raw, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	out.WriteByte('[')
	for i := 0; dec.More(); i++ {
		var element json.RawMessage
		if err := dec.Decode(&element); err != nil {
			return nil, err
		}
		element, err := rewriteSingular(element, fd, rw)
		if err != nil {
			return nil, err
		}
		if i > 0 {
			out.WriteByte(',')
		}
		out.Write(element)
	}
	out.WriteByte(']')
	return out.Bytes(), nil
}

// rewriteMap rewrites the values of a map field. Proto map keys are never
// enums, so only the values are walked.
func rewriteMap(raw json.RawMessage, value protoreflect.FieldDescriptor, rw rewrite) (json.RawMessage, error) {
	if opening(raw) != '{' {
		return raw, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	out.WriteByte('{')
	for i := 0; dec.More(); i++ {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := tok.(string)
		if !ok {
			return nil, fmt.Errorf("codec: map key is not a string")
		}
		var element json.RawMessage
		if err := dec.Decode(&element); err != nil {
			return nil, err
		}
		if element, err = rewriteSingular(element, value, rw); err != nil {
			return nil, err
		}
		if i > 0 {
			out.WriteByte(',')
		}
		name, err := json.Marshal(key)
		if err != nil {
			return nil, err
		}
		out.Write(name)
		out.WriteByte(':')
		out.Write(element)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

// opening is the first byte of a JSON value that says what it is, or zero
// when there is nothing but whitespace.
func opening(raw json.RawMessage) byte {
	for _, b := range raw {
		switch b {
		case ' ', '\t', '\r', '\n':
			continue
		default:
			return b
		}
	}
	return 0
}
