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
	title       string
	description string
	readOnly    bool
	// inline names the request field whose message's fields the tool takes
	// beside the request's own, when it has one.
	inline         string
	schema, result []byte
}

// maskRule is a field mask a tool derives when a call leaves it out.
type maskRule struct {
	message      protoreflect.FullName
	field, patch string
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
	instructions    string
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
		instructions:    str(ss, "instructions"),
	}
	for _, n := range messages(ss, "reach_notes") {
		conv.reachNotes = append(conv.reachNotes, reachNote{message: protoreflect.FullName(str(n, "message")), note: str(n, "note")})
	}
	if err := checkConventions(gen, s, conv); err != nil {
		return fmt.Errorf("%s: %s: %w", s.Desc.FullName(), opts.service.TypeDescriptor().FullName(), err)
	}

	var (
		commands    []command
		groups      []group
		tools       []tool
		requests    = map[string][]byte{}
		masks       []maskRule
		toolMethods []*protogen.Method
	)
	claimed := map[string]protoreflect.FullName{}
	grouped := map[string]bool{}
	for _, m := range s.Methods {
		surface, err := opts.message(m.Desc.Options(), opts.surface)
		if err != nil {
			return fmt.Errorf("%s: %w", m.Desc.FullName(), err)
		}
		if requests[schemaName(m)], err = encodeSchema(opts.schema(root{md: m.Desc.Input()}, requestMode, nil)); err != nil {
			return fmt.Errorf("%s: %w", m.Desc.FullName(), err)
		}
		if masks, err = maskRules(opts, m.Desc.Input(), masks); err != nil {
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
		if !boolean(surface, "mcp_exclude") {
			toolMethods = append(toolMethods, m)
		}
	}
	shared, err := sharedMessages(toolMethods, conv)
	if err != nil {
		return fmt.Errorf("%s: %w", s.Desc.FullName(), err)
	}
	for _, m := range toolMethods {
		t, err := buildTool(opts, m, conv, shared)
		if err != nil {
			return fmt.Errorf("%s: %w", m.Desc.FullName(), err)
		}
		tools = append(tools, t)
	}
	emit(gen, cfg, conv, f, s, groups, commands, tools, requests, masks)
	return nil
}

// maskRules adds the masks md reaches, at any depth, that a tool derives
// when a call leaves them out, each once.
func maskRules(opts *options, md protoreflect.MessageDescriptor, rules []maskRule) ([]maskRule, error) {
	seen := map[protoreflect.FullName]bool{}
	for _, r := range rules {
		seen[r.message] = true
	}
	var walk func(md protoreflect.MessageDescriptor) error
	walk = func(md protoreflect.MessageDescriptor) error {
		if seen[md.FullName()] {
			return nil
		}
		seen[md.FullName()] = true
		fields := md.Fields()
		for i := range fields.Len() {
			f := fields.Get(i)
			of, err := opts.maskOf(f)
			if err != nil {
				return err
			}
			if of != "" {
				patch := fields.ByName(protoreflect.Name(of))
				switch {
				case f.Message() == nil || f.Message().FullName() != "google.protobuf.FieldMask" || f.IsList():
					return fmt.Errorf("%s.%s names the field its paths address, but is no field mask", md.FullName(), f.Name())
				case patch == nil || patch.Message() == nil || patch.IsList() || patch.IsMap():
					return fmt.Errorf("%s.%s addresses %q, which is no single message field of %s", md.FullName(), f.Name(), of, md.FullName())
				}
				rules = append(rules, maskRule{message: md.FullName(), field: string(f.Name()), patch: of})
			}
			if f.Message() != nil {
				if err := walk(f.Message()); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return rules, walk(md)
}

// encodeSchema is a schema as the indented JSON file it is committed as.
func encodeSchema(schema map[string]any, err error) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	raw, err := json.MarshalIndent(schema, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

// schemaName is the file name a procedure's schemas share.
func schemaName(m *protogen.Method) string { return snake(string(m.Desc.Name())) }

// title is a tool's name as words, as a client shows it: UpdateRecord is
// "Update record".
func title(m *protogen.Method) string {
	words := strings.ReplaceAll(snake(string(m.Desc.Name())), "_", " ")
	return strings.ToUpper(words[:1]) + words[1:]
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

// sharedMessages maps the message each tool takes beside its request's own
// fields to that tool, so a schema holding the message elsewhere names the
// tool rather than restating it. One message taken so by two tools names
// neither.
func sharedMessages(methods []*protogen.Method, conv conventions) (map[protoreflect.FullName]sharing, error) {
	shared := map[protoreflect.FullName]sharing{}
	if conv.mutationField == "" {
		return shared, nil
	}
	taken := map[protoreflect.FullName]bool{}
	for _, m := range methods {
		input := m.Desc.Input()
		f := input.Fields().ByName(conv.mutationField)
		if f == nil || f.Message() == nil {
			continue
		}
		name := f.Message().FullName()
		if taken[name] {
			delete(shared, name)
			continue
		}
		taken[name] = true
		var own []string
		for i := range input.Fields().Len() {
			if g := input.Fields().Get(i); g != f {
				own = append(own, string(g.Name()))
			}
		}
		if len(own) == 0 {
			return nil, fmt.Errorf("%s: a request whose only field is %s should be the mutation itself", m.Desc.FullName(), f.Name())
		}
		shared[name] = sharing{tool: schemaName(m), less: list(own)}
	}
	return shared, nil
}

// list joins words as a sentence does: "a, b, and c".
func list(words []string) string {
	switch len(words) {
	case 1:
		return words[0]
	case 2:
		return words[0] + " and " + words[1]
	}
	return strings.Join(words[:len(words)-1], ", ") + ", and " + words[len(words)-1]
}

func buildTool(opts *options, m *protogen.Method, conv conventions, shared map[protoreflect.FullName]sharing) (tool, error) {
	mo, _ := m.Desc.Options().(*descriptorpb.MethodOptions)
	t := tool{method: m, name: schemaName(m), title: title(m), readOnly: mo.GetIdempotencyLevel() == descriptorpb.MethodOptions_NO_SIDE_EFFECTS}
	input := m.Desc.Input()
	r := root{md: input}
	if conv.mutationField != "" {
		if f := input.Fields().ByName(conv.mutationField); f != nil {
			if err := inlinable(input, f); err != nil {
				return t, err
			}
			r.inlined, t.inline = f, string(f.Name())
		}
	}
	schema, err := opts.schema(r, toolMode, shared)
	if err != nil {
		return t, err
	}
	result, err := opts.schema(root{md: m.Desc.Output()}, resultMode, nil)
	if err != nil {
		return t, err
	}
	desc := unwrapTrimmed(comment(m.Desc))
	if conv.keyField != "" && input.Fields().ByName(conv.keyField) != nil {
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
		if props, ok := result["properties"].(map[string]any); ok {
			props[string(conv.keyField)] = map[string]any{"type": "string"}
		}
		if conv.writeNote != "" {
			desc += "\n\n" + conv.writeNote
		}
		for _, n := range conv.reachNotes {
			if reaches(input, n.message, map[protoreflect.FullName]bool{}) {
				desc += " " + n.note
			}
		}
	} else if t.readOnly && conv.readNote != "" {
		desc += "\n\n" + conv.readNote
	}
	t.description = desc
	if t.schema, err = encodeSchema(schema, nil); err != nil {
		return t, err
	}
	t.result, err = encodeSchema(result, nil)
	return t, err
}

// emit writes the service's tables as Go beside the file's own package, in
// a package named for it as connect-go names its own, and each tool's
// schema as a JSON file the Go embeds.
func emit(gen *protogen.Plugin, cfg config, conv conventions, f *protogen.File, s *protogen.Service, groups []group, commands []command, tools []tool, requests map[string][]byte, masks []maskRule) {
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
	g.Import("embed")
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
		g.P("RequestSchema: ", lowerFirst(m.GoName), "RequestSchema,")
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

	// Every procedure's request schema, which --schema prints, and each
	// tool's argument and result schemas.
	for _, m := range s.Methods {
		name := schemaName(m)
		g.P("//go:embed requests/", name, ".json")
		g.P("var ", lowerFirst(m.GoName), "RequestSchema []byte")
		g.P()
		rf := gen.NewGeneratedFile(path.Join(dir, "requests", name+".json"), "")
		_, _ = rf.Write(requests[name])
	}
	for _, t := range tools {
		g.P("//go:embed schemas/", t.name, ".json")
		g.P("var ", schemaVar(t), " []byte")
		g.P()
		g.P("//go:embed results/", t.name, ".json")
		g.P("var ", lowerFirst(t.method.GoName), "ResultSchema []byte")
		g.P()
		sf := gen.NewGeneratedFile(path.Join(dir, "schemas", t.name+".json"), "")
		_, _ = sf.Write(t.schema)
		of := gen.NewGeneratedFile(path.Join(dir, "results", t.name+".json"), "")
		_, _ = of.Write(t.result)
	}

	g.P("// ", svc, "Instructions are what ", svc, "'s MCP server tells a client")
	g.P("// on connecting.")
	g.P("const ", svc, "Instructions = ", strconv.Quote(conv.instructions))
	g.P()

	g.P("// ", svc, "Masks are the field masks ", svc, "'s tools derive when a")
	g.P("// call leaves one out.")
	g.P("var ", svc, "Masks = []", rt.Ident("Mask"), "{")
	for _, mr := range masks {
		g.P("{Message: ", strconv.Quote(string(mr.message)), ", Field: ", strconv.Quote(mr.field), ", Of: ", strconv.Quote(mr.patch), "},")
	}
	g.P("}")
	g.P()

	g.P("// ", svc, "Tools are ", svc, "'s MCP tools, one per procedure the")
	g.P("// contract does not keep out of MCP, in the contract's order.")
	g.P("var ", svc, "Tools = []", rt.Ident("Tool"), "{")
	for _, t := range tools {
		g.P("{")
		g.P("Name: ", strconv.Quote(t.name), ",")
		g.P("Title: ", strconv.Quote(t.title), ",")
		g.P("Description: ", strconv.Quote(t.description), ",")
		if t.readOnly {
			g.P("ReadOnly: true,")
		}
		if t.inline != "" {
			g.P("Inline: ", strconv.Quote(t.inline), ",")
		}
		g.P("Schema: ", schemaVar(t), ",")
		g.P("ResultSchema: ", lowerFirst(t.method.GoName), "ResultSchema,")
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
