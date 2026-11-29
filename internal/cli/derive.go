package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/protodoc"
	"github.com/steading-ai/horizon/internal/ulid"
)

// The CLI's client commands are derived from the contract
// (docs/adrs/010-clients-derived-from-the-contract.md): each procedure's
// horizon.v1.surface option names the commands that call it, and the
// request's descriptor gives their flags. A command written by hand at the
// same path wins, so a procedure that needs more than field mapping, such as
// the streaming export, keeps one place for it.

// service is the contract every derived command calls into.
var service = horizonv1.File_horizon_v1_service_proto.Services().ByName("HorizonService")

// fileFlag is the flag every derived command takes for its whole request.
const fileFlag = "file"

// addDerived adds every procedure's commands under root.
func addDerived(root *cobra.Command, app *app) {
	for i := range service.Methods().Len() {
		method := service.Methods().Get(i)
		surface, _ := proto.GetExtension(method.Options(), horizonv1.E_Surface).(*horizonv1.MethodSurface)
		for _, c := range surface.GetCli() {
			words := strings.Fields(c.GetPath())
			parent := groupAt(root, words[:len(words)-1])
			if hasChild(parent, words[len(words)-1]) {
				continue
			}
			parent.AddCommand(derivedCommand(app, method, c, words[len(words)-1]))
		}
	}
}

// groupAt is the command at path under root, creating a group command for
// each word that does not exist yet.
func groupAt(root *cobra.Command, path []string) *cobra.Command {
	cmd := root
	for _, word := range path {
		next := child(cmd, word)
		if next == nil {
			next = &cobra.Command{
				Use:   word,
				Short: "Commands for " + plural(word),
				Args:  noArgs,
				RunE:  func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
			}
			cmd.AddCommand(next)
		}
		cmd = next
	}
	return cmd
}

func child(cmd *cobra.Command, name string) *cobra.Command {
	for _, c := range cmd.Commands() {
		if c.Name() == name {
			return c
		}
	}
	return nil
}

func hasChild(cmd *cobra.Command, name string) bool { return child(cmd, name) != nil }

// reservedFlags are the root's own flags, which a request field never
// shadows: a field of that name is reached through --file.
var reservedFlags = map[string]bool{"config": true, "address": true, "socket": true, "output": true, "help": true}

// setter is one flag and the request field path it fills.
type setter struct {
	flag string
	path string
}

// derivation is how a derived command builds its request.
type derivation struct {
	method  protoreflect.MethodDescriptor
	command *horizonv1.CliCommand
	flags   []setter
}

// derivations are the derived commands' recipes, by command.
var derivations = map[*cobra.Command]*derivation{}

func derivedCommand(app *app, method protoreflect.MethodDescriptor, c *horizonv1.CliCommand, name string) *cobra.Command {
	input := method.Input()
	doc := unwrap(protodoc.Comment(method.FullName()))
	use := name
	for _, arg := range c.GetArgs() {
		use += " [" + strings.ToUpper(strings.ReplaceAll(lastSegment(arg), "_", "-")) + "]"
	}
	cmd := &cobra.Command{
		Use:   use,
		Short: firstSentence(doc),
		Long:  doc + "\n\nThe request is the procedure's " + string(input.Name()) + " message: give all of it as JSON with --file (or --file - for stdin), and any of its plain fields as flags, which override the file.",
		Args:  cobra.MaximumNArgs(len(c.GetArgs())),
	}
	cmd.Flags().StringP(fileFlag, "f", "", "the whole request as JSON, or - to read it from stdin")

	var flags []setter
	add := func(flag, path string, f protoreflect.FieldDescriptor) {
		if cmd.Flags().Lookup(flag) != nil || reservedFlags[flag] || !settable(f) {
			return
		}
		addFlag(cmd.Flags(), flag, f)
		flags = append(flags, setter{flag: flag, path: path})
	}
	for flag, path := range c.GetFlags() {
		add(flag, path, fieldAt(input, path))
	}
	fields := input.Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		add(kebab(string(f.Name())), string(f.Name()), f)
	}
	if mutation := fields.ByName("mutation"); mutation != nil && mutation.Message() != nil {
		mf := mutation.Message().Fields()
		for i := range mf.Len() {
			f := mf.Get(i)
			add(kebab(string(f.Name())), "mutation."+string(f.Name()), f)
		}
	}

	derivations[cmd] = &derivation{method: method, command: c, flags: flags}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		req, minted, err := buildRequest(cmd, input, c, args, flags)
		if err != nil {
			return usageError{err}
		}
		cl, err := app.client(cmd)
		if err != nil {
			return err
		}
		resType, err := protoregistry.GlobalTypes.FindMessageByName(method.Output().FullName())
		if err != nil {
			return err
		}
		res := resType.New().Interface()
		if err := cl.Call(cmd.Context(), method, req, res); err != nil {
			return withKey(err, minted)
		}
		return app.print(cmd, res)
	}
	return cmd
}

// buildRequest assembles the request from --file, the positional
// arguments, the flags given, and the command's fixed values, in that order
// of increasing precedence. It mints an idempotency key for a mutation that
// carries none, and returns it so a failure can report it for a retry.
func buildRequest(cmd *cobra.Command, input protoreflect.MessageDescriptor, c *horizonv1.CliCommand, args []string, flags []setter) (proto.Message, string, error) {
	typ, err := protoregistry.GlobalTypes.FindMessageByName(input.FullName())
	if err != nil {
		return nil, "", err
	}
	req := typ.New().Interface()
	if file, _ := cmd.Flags().GetString(fileFlag); file != "" {
		raw, err := readFile(cmd.InOrStdin(), file)
		if err != nil {
			return nil, "", err
		}
		if err := codec.Unmarshal(raw, req); err != nil {
			return nil, "", fmt.Errorf("--file: %w", err)
		}
	}
	for i, arg := range args {
		if err := setPath(req.ProtoReflect(), c.GetArgs()[i], []string{arg}); err != nil {
			return nil, "", err
		}
	}
	for _, s := range flags {
		flag := cmd.Flags().Lookup(s.flag)
		if !flag.Changed {
			continue
		}
		if err := setPath(req.ProtoReflect(), s.path, flagValues(flag)); err != nil {
			return nil, "", fmt.Errorf("--%s: %w", s.flag, err)
		}
	}
	for path, value := range c.GetFixed() {
		if err := setFixed(req.ProtoReflect(), path, value); err != nil {
			return nil, "", err
		}
	}
	minted := ""
	if key := input.Fields().ByName("idempotency_key"); key != nil && req.ProtoReflect().Get(key).String() == "" {
		minted = ulid.New()
		req.ProtoReflect().Set(key, protoreflect.ValueOfString(minted))
	}
	return req, minted, nil
}

func readFile(stdin io.Reader, name string) ([]byte, error) {
	if name == "-" {
		return io.ReadAll(stdin)
	}
	return os.ReadFile(name)
}

// settable reports whether a command line can fill f: a scalar, an enum, a
// list of either, or a Unit, which a flag sets by being given.
func settable(f protoreflect.FieldDescriptor) bool {
	if f == nil || f.IsMap() {
		return false
	}
	if f.Kind() == protoreflect.MessageKind || f.Kind() == protoreflect.GroupKind {
		return !f.IsList() && f.Message().FullName() == "horizon.v1.Unit"
	}
	return true
}

func addFlag(fs *pflag.FlagSet, name string, f protoreflect.FieldDescriptor) {
	usage := firstSentence(unwrap(protodoc.Comment(f.FullName())))
	if f.Kind() == protoreflect.EnumKind {
		usage += " (" + strings.Join(codec.EnumNames(f.Enum()), ", ") + ")"
	}
	switch {
	case f.IsList():
		// One value per flag, repeated, so a value may hold a comma.
		fs.StringArray(name, nil, usage)
	case f.Kind() == protoreflect.BoolKind, f.Kind() == protoreflect.MessageKind:
		fs.Bool(name, false, usage)
	default:
		fs.String(name, "", usage)
	}
}

func flagValues(flag *pflag.Flag) []string {
	if s, ok := flag.Value.(pflag.SliceValue); ok {
		return s.GetSlice()
	}
	return []string{flag.Value.String()}
}

// fieldAt resolves a dotted path against a message descriptor.
func fieldAt(m protoreflect.MessageDescriptor, path string) protoreflect.FieldDescriptor {
	var f protoreflect.FieldDescriptor
	for _, name := range strings.Split(path, ".") {
		if m == nil {
			return nil
		}
		if f = m.Fields().ByName(protoreflect.Name(name)); f == nil {
			return nil
		}
		m = f.Message()
	}
	return f
}

// setPath sets the field at a dotted path in msg from its string form,
// creating the messages along the way.
func setPath(msg protoreflect.Message, path string, values []string) error {
	names := strings.Split(path, ".")
	for _, name := range names[:len(names)-1] {
		f := msg.Descriptor().Fields().ByName(protoreflect.Name(name))
		if f == nil || f.Message() == nil {
			return fmt.Errorf("%s is not a field path", path)
		}
		msg = msg.Mutable(f).Message()
	}
	f := msg.Descriptor().Fields().ByName(protoreflect.Name(names[len(names)-1]))
	if f == nil {
		return fmt.Errorf("%s is not a field path", path)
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

// setFixed sets a command's fixed value at path. On a repeated field it
// adds the value unless the request already holds it, so a convenience
// fixing one mask path keeps the paths --file gives.
func setFixed(msg protoreflect.Message, path, value string) error {
	names := strings.Split(path, ".")
	inner := msg
	for _, name := range names[:len(names)-1] {
		f := inner.Descriptor().Fields().ByName(protoreflect.Name(name))
		if f == nil || f.Message() == nil {
			return fmt.Errorf("%s is not a field path", path)
		}
		inner = inner.Mutable(f).Message()
	}
	f := inner.Descriptor().Fields().ByName(protoreflect.Name(names[len(names)-1]))
	if f == nil || !f.IsList() {
		return setPath(msg, path, []string{value})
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

func kebab(name string) string { return strings.ReplaceAll(name, "_", "-") }

func lastSegment(path string) string { return path[strings.LastIndex(path, ".")+1:] }

// unwrap joins a comment's lines into paragraphs, which is how help reads
// best at any width.
func unwrap(comment string) string {
	paragraphs := strings.Split(comment, "\n\n")
	for i, p := range paragraphs {
		paragraphs[i] = strings.Join(strings.Fields(p), " ")
	}
	return strings.Join(paragraphs, "\n\n")
}

func firstSentence(s string) string {
	if i := strings.Index(s, ". "); i >= 0 {
		return s[:i+1]
	}
	return s
}

// plural is a command group's noun in the plural.
func plural(word string) string {
	if strings.HasSuffix(word, "s") {
		return word
	}
	return word + "s"
}
