// Package surface is the runtime the generated CLI and MCP surface calls
// (docs/adrs/010-clients-derived-from-the-contract.md). protoc-gen-horizon-surface
// writes the surface itself, in gen/horizon/v1/horizonv1surface: every
// command's path, flags, positional arguments, and fixed values, every
// tool's name, description, annotations, and argument and result schemas,
// and the procedure each calls. This package holds what the generated
// tables need at run time: setting a request field from a flag's text,
// turning a tool's arguments into its request, and minting an idempotency
// key the caller left out.
package surface

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/pflag"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/ulid"
)

// Group is a command that only holds others, such as "record".
type Group struct {
	// Path is the group's words after the binary's name.
	Path  string
	Short string
}

// FlagKind is how a flag reads its value.
type FlagKind int

const (
	// FlagString takes one value.
	FlagString FlagKind = iota
	// FlagBool is a switch, which a presence field also is.
	FlagBool
	// FlagStrings takes one value each time it is given, so a value may
	// hold a comma.
	FlagStrings
)

// Flag is one flag of a command and the request field path it sets.
type Flag struct {
	Name  string
	Path  string
	Kind  FlagKind
	Usage string
}

// Fixed is a value a command always sets at a request field path.
type Fixed struct {
	Path  string
	Value string
}

// Procedure is what a command or tool calls.
type Procedure struct {
	// KeyField names the request's idempotency key field, for a mutation.
	KeyField string
	Method   protoreflect.MethodDescriptor
	// RequestSchema is the JSON Schema of the request message as Connect
	// and --file take it.
	RequestSchema []byte
	NewRequest    func() proto.Message
	NewResponse   func() proto.Message
}

// Command is one CLI command line calling a procedure.
type Command struct {
	// Path is the command's words after the binary's name.
	Path  string
	Use   string
	Short string
	Long  string
	// Args are the request field paths positional arguments fill, in
	// order.
	Args  []string
	Flags []Flag
	Fixed []Fixed
	Procedure
}

// Tool is one procedure as an MCP tool.
type Tool struct {
	Name string
	// Title is the name as words, for a client to show.
	Title       string
	Description string
	// ReadOnly is true exactly when the procedure has no side effects.
	ReadOnly bool
	// Inline names the request field whose message's fields the tool's
	// arguments carry beside the request's own, when it has one.
	Inline string
	// Schema is the JSON Schema of the tool's arguments, and ResultSchema
	// that of what it returns.
	Schema, ResultSchema []byte
	Procedure
}

// Mask is a field mask a tool derives when a call leaves it out: the
// field Field of message Message, whose paths address its field Of.
type Mask struct {
	Message protoreflect.FullName
	Field   string
	Of      string
}

// Define adds the flag to a flag set.
func (f Flag) Define(fs *pflag.FlagSet) {
	switch f.Kind {
	case FlagStrings:
		fs.StringArray(f.Name, nil, f.Usage)
	case FlagBool:
		fs.Bool(f.Name, false, f.Usage)
	default:
		fs.String(f.Name, "", f.Usage)
	}
}

// Values are what a defined flag was given, as text.
func Values(flag *pflag.Flag) []string {
	if s, ok := flag.Value.(pflag.SliceValue); ok {
		return s.GetSlice()
	}
	return []string{flag.Value.String()}
}

// Key gives a mutation's request its idempotency key: the one it carries,
// or a fresh one minted into it. minted is true when the key is new, so a
// failure can report it for a retry. A request without a key field has
// none.
func (p Procedure) Key(req proto.Message) (key string, minted bool) {
	if p.KeyField == "" {
		return "", false
	}
	m := req.ProtoReflect()
	f := m.Descriptor().Fields().ByName(protoreflect.Name(p.KeyField))
	if f == nil {
		return "", false
	}
	if key = m.Get(f).String(); key != "" {
		return key, false
	}
	key = ulid.New()
	m.Set(f, protoreflect.ValueOfString(key))
	return key, true
}

// Set sets the field at a dotted path in msg from its text, creating the
// messages along the way. A list takes every value; a presence message is
// set by "true".
func Set(msg protoreflect.Message, path string, values []string) error {
	msg, f, err := walk(msg, path)
	if err != nil {
		return err
	}
	if len(values) == 0 && !f.IsList() {
		return fmt.Errorf("%s needs a value", path)
	}
	if f.IsList() {
		list := msg.Mutable(f).List()
		list.Truncate(0)
		for _, v := range values {
			value, err := scalar(f, v)
			if err != nil {
				return err
			}
			list.Append(value)
		}
		return nil
	}
	if f.Kind() == protoreflect.MessageKind {
		if values[0] != "true" {
			return nil
		}
		msg.Set(f, protoreflect.ValueOfMessage(msg.NewField(f).Message()))
		return nil
	}
	value, err := scalar(f, values[0])
	if err != nil {
		return err
	}
	msg.Set(f, value)
	return nil
}

// SetFixed sets a command's fixed value at path. On a repeated field it
// adds the value unless the request already holds it, so a convenience
// fixing one mask path keeps the paths --file gives.
func SetFixed(msg protoreflect.Message, path, value string) error {
	inner, f, err := walk(msg, path)
	if err != nil {
		return err
	}
	if !f.IsList() {
		return Set(msg, path, []string{value})
	}
	v, err := scalar(f, value)
	if err != nil {
		return err
	}
	list := inner.Mutable(f).List()
	for i := range list.Len() {
		if list.Get(i).Equal(v) {
			return nil
		}
	}
	list.Append(v)
	return nil
}

// walk is the message holding the last field of path, and that field.
func walk(msg protoreflect.Message, path string) (protoreflect.Message, protoreflect.FieldDescriptor, error) {
	names := strings.Split(path, ".")
	for _, name := range names[:len(names)-1] {
		f := msg.Descriptor().Fields().ByName(protoreflect.Name(name))
		if f == nil || f.Message() == nil || f.IsList() || f.IsMap() {
			return nil, nil, fmt.Errorf("%s is not a path through single fields", path)
		}
		msg = msg.Mutable(f).Message()
	}
	f := msg.Descriptor().Fields().ByName(protoreflect.Name(names[len(names)-1]))
	if f == nil {
		return nil, nil, fmt.Errorf("%s is not a field path", path)
	}
	return msg, f, nil
}

func scalar(f protoreflect.FieldDescriptor, s string) (protoreflect.Value, error) {
	switch f.Kind() {
	case protoreflect.StringKind:
		return protoreflect.ValueOfString(s), nil
	case protoreflect.BoolKind:
		b, err := strconv.ParseBool(s)
		return protoreflect.ValueOfBool(b), err
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
		n, err := strconv.ParseInt(s, 10, 32)
		return protoreflect.ValueOfInt32(int32(n)), err
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		n, err := strconv.ParseInt(s, 10, 64)
		return protoreflect.ValueOfInt64(n), err
	case protoreflect.EnumKind:
		v, ok := codec.Value(f.Enum(), s)
		if !ok {
			return protoreflect.Value{}, fmt.Errorf("%q is not one of %s", s, strings.Join(codec.EnumNames(f.Enum()), ", "))
		}
		return protoreflect.ValueOfEnum(v.Number()), nil
	case protoreflect.DoubleKind:
		n, err := strconv.ParseFloat(s, 64)
		return protoreflect.ValueOfFloat64(n), err
	}
	return protoreflect.Value{}, errors.New("not a field a flag can set")
}
