package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
)

// fileFlag is the flag every command takes for its whole request.
const fileFlag = "file"

// flagKind is how a flag reads its value: a string, a switch, or a string
// given once per value. The names are the runtime package's constants.
type flagKind string

const (
	flagString  flagKind = "FlagString"
	flagBool    flagKind = "FlagBool"
	flagStrings flagKind = "FlagStrings"
)

type cliFlag struct {
	name, path, usage string
	kind              flagKind
}

type fixedValue struct{ path, value string }

type command struct {
	method      *protogen.Method
	path        string
	use         string
	short, long string
	args        []string
	flags       []cliFlag
	fixed       []fixedValue
}

type group struct{ path, short string }

type tool struct {
	method      *protogen.Method
	name        string
	description string
	readOnly    bool
	schema      []byte
}

// conventions are what a service's surface option says every procedure
// shares.
type conventions struct {
	keyField        protoreflect.Name
	keyDescription  string
	writeNote       string
	readNote        string
	reachNotes      []reachNote
	mutationField   protoreflect.Name
	presenceMessage protoreflect.FullName
}

type reachNote struct {
	message protoreflect.FullName
	note    string
}

func generate(gen *protogen.Plugin, cfg config) error {
	opts, err := loadOptions(gen, cfg)
	if err != nil {
		return err
	}
	for _, f := range gen.Files {
		if !f.Generate || len(f.Services) == 0 {
			continue
		}
		// The output is named for the file, so one file holds one service.
		if len(f.Services) > 1 {
			return fmt.Errorf("%s declares %d services; the surface is generated for one service per file", f.Desc.Path(), len(f.Services))
		}
		// Help and descriptions are the comments, so a file without them
		// would generate a surface with no words.
		if f.Desc.SourceLocations().Len() == 0 {
			return fmt.Errorf("%s came without source information, so its comments are missing", f.Desc.Path())
		}
		for _, s := range f.Services {
			if err := generateService(gen, opts, cfg, f, s); err != nil {
				return err
			}
		}
	}
	return nil
}

func generateService(gen *protogen.Plugin, opts *options, cfg config, f *protogen.File, s *protogen.Service) error {
	ss, err := opts.message(s.Desc.Options(), opts.service)
	if err != nil {
		return fmt.Errorf("%s: %w", s.Desc.FullName(), err)
	}
	conv := conventions{
		keyField:        protoreflect.Name(str(ss, "idempotency_key_field")),
		keyDescription:  str(ss, "key_description"),
		writeNote:       str(ss, "write_note"),
		readNote:        str(ss, "read_note"),
		mutationField:   protoreflect.Name(str(ss, "mutation_field")),
		presenceMessage: protoreflect.FullName(str(ss, "presence_message")),
	}
	for _, n := range messages(ss, "reach_notes") {
		conv.reachNotes = append(conv.reachNotes, reachNote{message: protoreflect.FullName(str(n, "message")), note: str(n, "note")})
	}
	if err := checkConventions(gen, s, conv); err != nil {
		return fmt.Errorf("%s: %s: %w", s.Desc.FullName(), opts.service.TypeDescriptor().FullName(), err)
	}

	var (
		commands []command
		groups   []group
		tools    []tool
	)
	claimed := map[string]protoreflect.FullName{}
	grouped := map[string]bool{}
	for _, m := range s.Methods {
		surface, err := opts.message(m.Desc.Options(), opts.surface)
		if err != nil {
			return fmt.Errorf("%s: %w", m.Desc.FullName(), err)
		}
		for _, c := range messages(surface, "cli") {
			cmd, err := buildCommand(m, c, conv, cfg)
			if err != nil {
				return fmt.Errorf("%s: %w", m.Desc.FullName(), err)
			}
			if other, ok := claimed[cmd.path]; ok {
				return fmt.Errorf("%s: command %q is already %s's", m.Desc.FullName(), cmd.path, other)
			}
			if grouped[cmd.path] {
				return fmt.Errorf("%s: command %q is also a group of other commands", m.Desc.FullName(), cmd.path)
			}
			claimed[cmd.path] = m.Desc.FullName()
			commands = append(commands, cmd)
			words := strings.Fields(cmd.path)
			for i := 1; i < len(words); i++ {
				p := strings.Join(words[:i], " ")
				if other, ok := claimed[p]; ok {
					return fmt.Errorf("%s: command %q would sit under %q, which is %s's command", m.Desc.FullName(), cmd.path, p, other)
				}
				if !grouped[p] {
					grouped[p] = true
					groups = append(groups, group{path: p, short: "Commands for " + plural(words[i-1])})
				}
			}
		}
		if boolean(surface, "mcp_exclude") {
			continue
		}
		t, err := buildTool(opts, m, conv)
		if err != nil {
			return fmt.Errorf("%s: %w", m.Desc.FullName(), err)
		}
		tools = append(tools, t)
	}
	emit(gen, cfg, conv, f, s, groups, commands, tools)
	return nil
}

func buildCommand(m *protogen.Method, c protoreflect.Message, conv conventions, cfg config) (command, error) {
	input := m.Desc.Input()
	cmd := command{method: m, path: str(c, "path")}
	if !commandPath.MatchString(cmd.path) {
		return cmd, fmt.Errorf("command path %q is not lowercase words separated by single spaces", cmd.path)
	}
	set := map[string]string{}
	once := func(p, by string) error {
		if other, ok := set[p]; ok {
			return fmt.Errorf("command %q: %s sets %q, which %s already sets", cmd.path, by, p, other)
		}
		set[p] = by
		return nil
	}
	words := strings.Fields(cmd.path)
	cmd.use = words[len(words)-1]
	for _, arg := range strs(c, "args") {
		f := fieldAt(input, arg)
		if f == nil {
			return cmd, fmt.Errorf("command %q: argument %q is no path of %s through single fields", cmd.path, arg, input.FullName())
		}
		if !settable(f, conv) {
			return cmd, fmt.Errorf("command %q: argument %q is not a field a command line can set", cmd.path, arg)
		}
		if err := once(arg, "argument "+strconv.Quote(arg)); err != nil {
			return cmd, err
		}
		cmd.args = append(cmd.args, arg)
		cmd.use += " [" + strings.ToUpper(kebab(lastSegment(arg))) + "]"
	}
	doc := unwrap(comment(m.Desc))
	cmd.short = helpSentence(doc)
	cmd.long = doc + "\n\nThe request is the procedure's " + string(input.Name()) + " message: give all of it as JSON with --file (or --file - for stdin), and any of its plain fields as flags, which override the file. --schema prints the message's JSON Schema, every field described."

	// --file, --schema, and --help are every derived command's own.
	seen := map[string]bool{fileFlag: true, "schema": true, "help": true}
	add := func(name, path string, f protoreflect.FieldDescriptor) {
		if seen[name] || cfg.reserved[name] || !settable(f, conv) {
			return
		}
		seen[name] = true
		cmd.flags = append(cmd.flags, flagFor(name, path, f))
	}
	extra := strMap(c, "flags")
	for _, name := range slices.Sorted(maps.Keys(extra)) {
		p := extra[name]
		if !flagName.MatchString(name) {
			return cmd, fmt.Errorf("command %q: flag name %q is not lowercase words joined by hyphens", cmd.path, name)
		}
		if err := once(p, "flag --"+name); err != nil {
			return cmd, err
		}
		f := fieldAt(input, p)
		if f == nil {
			return cmd, fmt.Errorf("command %q: flag --%s names %q, which is no path of %s through single fields", cmd.path, name, p, input.FullName())
		}
		if !settable(f, conv) {
			return cmd, fmt.Errorf("command %q: flag --%s names %q, which is not a field a command line can set", cmd.path, name, p)
		}
		if seen[name] || cfg.reserved[name] {
			return cmd, fmt.Errorf("command %q: flag --%s is taken", cmd.path, name)
		}
		add(name, p, f)
	}
	fields := input.Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		add(kebab(string(f.Name())), string(f.Name()), f)
	}
	if conv.mutationField != "" {
		if mutation := fields.ByName(conv.mutationField); mutation != nil && mutation.Message() != nil {
			mf := mutation.Message().Fields()
			for i := range mf.Len() {
				f := mf.Get(i)
				add(kebab(string(f.Name())), string(conv.mutationField)+"."+string(f.Name()), f)
			}
		}
	}

	fixed := strMap(c, "fixed")
	for _, p := range slices.Sorted(maps.Keys(fixed)) {
		f := fieldAt(input, p)
		if f == nil {
			return cmd, fmt.Errorf("command %q: fixed value for %q is no path of %s through single fields", cmd.path, p, input.FullName())
		}
		if !settable(f, conv) {
			return cmd, fmt.Errorf("command %q: fixed value for %q is not a field a command line can set", cmd.path, p)
		}
		if err := once(p, "a fixed value"); err != nil {
			return cmd, err
		}
		if err := parses(f, fixed[p]); err != nil {
			return cmd, fmt.Errorf("command %q: fixed value %q for %q: %w", cmd.path, fixed[p], p, err)
		}
		cmd.fixed = append(cmd.fixed, fixedValue{path: p, value: fixed[p]})
	}
	return cmd, nil
}

func flagFor(name, path string, f protoreflect.FieldDescriptor) cliFlag {
	usage := helpSentence(unwrap(comment(f)))
	if f.Kind() == protoreflect.EnumKind {
		usage += " (" + strings.Join(enumNames(f.Enum()), ", ") + ")"
	}
	kind := flagString
	switch {
	case f.IsList():
		// One value per flag, repeated, so a value may hold a comma.
		kind = flagStrings
	case f.Kind() == protoreflect.BoolKind, f.Kind() == protoreflect.MessageKind:
		kind = flagBool
	}
	return cliFlag{name: name, path: path, usage: usage, kind: kind}
}

// settable reports whether a command line can fill f: a scalar, an enum, a
// list of either, or the presence message, which a flag sets by being
// given.
func settable(f protoreflect.FieldDescriptor, conv conventions) bool {
	if f == nil || f.IsMap() {
		return false
	}
	switch f.Kind() {
	case protoreflect.MessageKind, protoreflect.GroupKind:
		return !f.IsList() && conv.presenceMessage != "" && f.Message().FullName() == conv.presenceMessage
	case protoreflect.StringKind, protoreflect.BoolKind, protoreflect.EnumKind, protoreflect.DoubleKind,
		protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		// The kinds the runtime parses from a command line.
		return true
	}
	return false
}

// parses reports why the runtime could not set f from value, as a fixed
// value it sets on every call.
func parses(f protoreflect.FieldDescriptor, value string) error {
	var err error
	switch f.Kind() {
	case protoreflect.EnumKind:
		if enumValue(f.Enum(), value) == nil {
			return fmt.Errorf("not one of %s", strings.Join(enumNames(f.Enum()), ", "))
		}
	case protoreflect.MessageKind, protoreflect.GroupKind:
		if value != "true" {
			return errors.New(`a presence field is set only by "true"`)
		}
	case protoreflect.BoolKind:
		_, err = strconv.ParseBool(value)
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
		_, err = strconv.ParseInt(value, 10, 32)
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		_, err = strconv.ParseInt(value, 10, 64)
	case protoreflect.DoubleKind:
		_, err = strconv.ParseFloat(value, 64)
	}
	return err
}

var (
	commandPath = regexp.MustCompile(`^[a-z][a-z0-9-]*( [a-z][a-z0-9-]*)*$`)
	flagName    = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
)

// checkConventions refuses a service surface option naming a field or a
// message that does not exist, which would otherwise quietly drop the
// flags, keys, or notes it names.
func checkConventions(gen *protogen.Plugin, s *protogen.Service, conv conventions) error {
	onSomeRequest := func(name protoreflect.Name) bool {
		for _, m := range s.Methods {
			if m.Desc.Input().Fields().ByName(name) != nil {
				return true
			}
		}
		return false
	}
	if conv.keyField != "" && !onSomeRequest(conv.keyField) {
		return fmt.Errorf("idempotency_key_field %q is a field of no request", conv.keyField)
	}
	if conv.mutationField != "" && !onSomeRequest(conv.mutationField) {
		return fmt.Errorf("mutation_field %q is a field of no request", conv.mutationField)
	}
	if conv.presenceMessage != "" && findMessage(gen, conv.presenceMessage) == nil {
		return fmt.Errorf("presence_message %q is no message among the files given", conv.presenceMessage)
	}
	for _, n := range conv.reachNotes {
		if findMessage(gen, n.message) == nil {
			return fmt.Errorf("reach_notes message %q is no message among the files given", n.message)
		}
	}
	return nil
}

func findMessage(gen *protogen.Plugin, name protoreflect.FullName) protoreflect.MessageDescriptor {
	for _, f := range gen.Files {
		if d := f.Desc.Messages().ByName(name.Name()); d != nil && d.FullName() == name {
			return d
		}
		var walk func(protoreflect.MessageDescriptors) protoreflect.MessageDescriptor
		walk = func(ms protoreflect.MessageDescriptors) protoreflect.MessageDescriptor {
			for i := range ms.Len() {
				if ms.Get(i).FullName() == name {
					return ms.Get(i)
				}
				if d := walk(ms.Get(i).Messages()); d != nil {
					return d
				}
			}
			return nil
		}
		if d := walk(f.Desc.Messages()); d != nil {
			return d
		}
	}
	return nil
}

// fieldAt resolves a dotted path against a message descriptor, through
// singular message fields only, since a command line sets one value.
func fieldAt(m protoreflect.MessageDescriptor, p string) protoreflect.FieldDescriptor {
	var f protoreflect.FieldDescriptor
	for _, name := range strings.Split(p, ".") {
		if m == nil || (f != nil && (f.IsList() || f.IsMap())) {
			return nil
		}
		if f = m.Fields().ByName(protoreflect.Name(name)); f == nil {
			return nil
		}
		m = f.Message()
	}
	return f
}

func buildTool(opts *options, m *protogen.Method, conv conventions) (tool, error) {
	mo, _ := m.Desc.Options().(*descriptorpb.MethodOptions)
	t := tool{method: m, name: snake(string(m.Desc.Name())), readOnly: mo.GetIdempotencyLevel() == descriptorpb.MethodOptions_NO_SIDE_EFFECTS}
	schema, err := opts.inputSchema(m.Desc.Input())
	if err != nil {
		return t, err
	}
	desc := unwrapTrimmed(comment(m.Desc))
	if conv.keyField != "" && m.Desc.Input().Fields().ByName(conv.keyField) != nil {
		// The tool mints a key the caller leaves out, so it is not required,
		// and the schema says what to do with the one it returns.
		if req, ok := schema["required"].([]string); ok {
			kept := slices.DeleteFunc(slices.Clone(req), func(r string) bool { return r == string(conv.keyField) })
			if len(kept) == 0 {
				delete(schema, "required")
			} else {
				schema["required"] = kept
			}
		}
		if props, ok := schema["properties"].(map[string]any); ok {
			props[string(conv.keyField)] = map[string]any{"type": "string", "description": conv.keyDescription}
		}
		if conv.writeNote != "" {
			desc += "\n\n" + conv.writeNote
		}
		for _, n := range conv.reachNotes {
			if reaches(m.Desc.Input(), n.message, map[protoreflect.FullName]bool{}) {
				desc += " " + n.note
			}
		}
	} else if t.readOnly && conv.readNote != "" {
		desc += "\n\n" + conv.readNote
	}
	t.description = desc
	raw, err := json.MarshalIndent(schema, "", "  ")
	if err != nil {
		return t, err
	}
	raw = append(raw, '\n')
	t.schema = raw
	return t, nil
}

// emit writes the service's tables as Go beside the file's own package, in
// a package named for it as connect-go names its own, and each tool's
// schema as a JSON file the Go embeds.
func emit(gen *protogen.Plugin, cfg config, conv conventions, f *protogen.File, s *protogen.Service, groups []group, commands []command, tools []tool) {
	pkg := string(f.GoPackageName) + "surface"
	dir := path.Join(path.Dir(f.GeneratedFilenamePrefix), pkg)
	importPath := protogen.GoImportPath(path.Join(string(f.GoImportPath), pkg))
	g := gen.NewGeneratedFile(path.Join(dir, path.Base(f.GeneratedFilenamePrefix)+".surface.go"), importPath)
	rt := protogen.GoImportPath(cfg.runtime)
	message := protogen.GoImportPath("google.golang.org/protobuf/proto").Ident("Message")
	svc := s.GoName
	methods := lowerFirst(svc) + "Methods"

	g.P("// Code generated by protoc-gen-horizon-surface. DO NOT EDIT.")
	g.P("// source: ", f.Desc.Path())
	g.P()
	g.P("// Package ", pkg, " is the CLI and MCP surface of the services in")
	g.P("// ", f.Desc.Path(), ", generated from their contract.")
	g.P("package ", pkg)
	g.P()
	if len(tools) > 0 {
		g.Import("embed")
	}
	g.P("// ", methods, " are ", svc, "'s procedures, which its commands and tools call.")
	g.P("var ", methods, " = ", f.GoDescriptorIdent, ".Services().ByName(", strconv.Quote(string(s.Desc.Name())), ").Methods()")
	g.P()

	g.P("// ", svc, "Groups are the command groups ", svc, "'s commands sit under,")
	g.P("// in the order they first appear.")
	g.P("var ", svc, "Groups = []", rt.Ident("Group"), "{")
	for _, gr := range groups {
		g.P("{Path: ", strconv.Quote(gr.path), ", Short: ", strconv.Quote(gr.short), "},")
	}
	g.P("}")
	g.P()

	procedure := func(m *protogen.Method) {
		if conv.keyField != "" && m.Desc.Input().Fields().ByName(conv.keyField) != nil {
			g.P("KeyField: ", strconv.Quote(string(conv.keyField)), ",")
		}
		g.P("Method: ", methods, ".ByName(", strconv.Quote(string(m.Desc.Name())), "),")
		g.P("NewRequest: func() ", message, " { return new(", m.Input.GoIdent, ") },")
		g.P("NewResponse: func() ", message, " { return new(", m.Output.GoIdent, ") },")
	}

	g.P("// ", svc, "Commands are ", svc, "'s CLI commands: each procedure's")
	g.P("// canonical command, then its conveniences, in the contract's order.")
	g.P("var ", svc, "Commands = []", rt.Ident("Command"), "{")
	for _, c := range commands {
		g.P("{")
		g.P("Path: ", strconv.Quote(c.path), ",")
		g.P("Use: ", strconv.Quote(c.use), ",")
		g.P("Short: ", strconv.Quote(c.short), ",")
		g.P("Long: ", strconv.Quote(c.long), ",")
		if len(c.args) > 0 {
			g.P("Args: []string{", quoted(c.args), "},")
		}
		if len(c.flags) > 0 {
			g.P("Flags: []", rt.Ident("Flag"), "{")
			for _, fl := range c.flags {
				g.P("{Name: ", strconv.Quote(fl.name), ", Path: ", strconv.Quote(fl.path), ", Kind: ", rt.Ident(string(fl.kind)), ", Usage: ", strconv.Quote(fl.usage), "},")
			}
			g.P("},")
		}
		if len(c.fixed) > 0 {
			g.P("Fixed: []", rt.Ident("Fixed"), "{")
			for _, fx := range c.fixed {
				g.P("{Path: ", strconv.Quote(fx.path), ", Value: ", strconv.Quote(fx.value), "},")
			}
			g.P("},")
		}
		procedure(c.method)
		g.P("},")
	}
	g.P("}")
	g.P()

	for _, t := range tools {
		g.P("//go:embed schemas/", t.name, ".json")
		g.P("var ", schemaVar(t), " []byte")
		g.P()
		sf := gen.NewGeneratedFile(path.Join(dir, "schemas", t.name+".json"), "")
		_, _ = sf.Write(t.schema)
	}

	g.P("// ", svc, "Tools are ", svc, "'s MCP tools, one per procedure the")
	g.P("// contract does not keep out of MCP, in the contract's order.")
	g.P("var ", svc, "Tools = []", rt.Ident("Tool"), "{")
	for _, t := range tools {
		g.P("{")
		g.P("Name: ", strconv.Quote(t.name), ",")
		g.P("Description: ", strconv.Quote(t.description), ",")
		if t.readOnly {
			g.P("ReadOnly: true,")
		}
		g.P("Schema: ", schemaVar(t), ",")
		procedure(t.method)
		g.P("},")
	}
	g.P("}")
}

func schemaVar(t tool) string { return lowerFirst(t.method.GoName) + "Schema" }

func quoted(ss []string) string {
	q := make([]string, len(ss))
	for i, s := range ss {
		q[i] = strconv.Quote(s)
	}
	return strings.Join(q, ", ")
}
