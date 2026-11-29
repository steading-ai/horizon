package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/steading-ai/horizon/gen/horizon/v1/horizonv1surface"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/surface"
)

// The CLI's client commands are generated from the contract
// (docs/adrs/010-clients-derived-from-the-contract.md): horizonv1surface
// holds every procedure's commands, their flags, arguments, and fixed
// values, which this file turns into cobra commands. A command written by
// hand at the same path wins, so a procedure that needs more than field
// mapping, such as the streaming export, keeps one place for it.

// fileFlag is the flag every generated command takes for its whole request.
const fileFlag = "file"

// addDerived adds every procedure's commands under root.
func addDerived(root *cobra.Command, app *app) {
	groups := map[string]string{}
	for _, g := range horizonv1surface.HorizonServiceGroups {
		groups[g.Path] = g.Short
	}
	for i := range horizonv1surface.HorizonServiceCommands {
		c := &horizonv1surface.HorizonServiceCommands[i]
		words := strings.Fields(c.Path)
		parent := groupAt(root, words[:len(words)-1], groups)
		if hasChild(parent, words[len(words)-1]) {
			continue
		}
		parent.AddCommand(derivedCommand(app, c))
	}
}

// groupAt is the command at path under root, creating each group command
// that does not exist yet.
func groupAt(root *cobra.Command, path []string, groups map[string]string) *cobra.Command {
	cmd := root
	for i, word := range path {
		next := child(cmd, word)
		if next == nil {
			next = &cobra.Command{
				Use:   word,
				Short: groups[strings.Join(path[:i+1], " ")],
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

// derivation is how a generated command builds its request.
type derivation struct {
	method  protoreflect.MethodDescriptor
	command *surface.Command
	flags   []surface.Flag
}

// derivations are the generated commands' recipes, by command.
var derivations = map[*cobra.Command]*derivation{}

func derivedCommand(app *app, c *surface.Command) *cobra.Command {
	cmd := &cobra.Command{
		Use:   c.Use,
		Short: c.Short,
		Long:  c.Long,
		Args:  atMostArgs(len(c.Args)),
	}
	cmd.Flags().StringP(fileFlag, "f", "", "the whole request as JSON, or - to read it from stdin")
	cmd.Flags().Bool(schemaFlag, false, "print the request's JSON Schema, every field described, and exit")
	for _, f := range c.Flags {
		f.Define(cmd.Flags())
	}
	derivations[cmd] = &derivation{method: c.Method, command: c, flags: c.Flags}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if show, _ := cmd.Flags().GetBool(schemaFlag); show {
			return printSchema(cmd, c.Method)
		}
		req, minted, err := buildRequest(cmd, c.Method.Input(), c, args, c.Flags)
		if err != nil {
			return usageError{err}
		}
		cl, err := app.client(cmd)
		if err != nil {
			return err
		}
		res := c.NewResponse()
		if err := cl.Call(cmd.Context(), c.Method, req, res); err != nil {
			return withKey(err, minted)
		}
		return app.print(cmd, res)
	}
	return cmd
}

// schemaFlag asks a command for its request's shape instead of calling it.
const schemaFlag = "schema"

// printSchema writes the JSON Schema of method's request: the MCP tool's
// input schema, generated from the same message, so a --file request can
// be written without guessing its fields or mask paths.
func printSchema(cmd *cobra.Command, method protoreflect.MethodDescriptor) error {
	for _, t := range horizonv1surface.HorizonServiceTools {
		if t.Method.FullName() != method.FullName() {
			continue
		}
		var out bytes.Buffer
		if err := json.Indent(&out, t.Schema, "", "  "); err != nil {
			return err
		}
		out.WriteByte('\n')
		_, err := cmd.OutOrStdout().Write(out.Bytes())
		return err
	}
	return fmt.Errorf("%s has no published schema", method.FullName())
}

// buildRequest assembles the request of input from --file, the
// positional arguments, the flags given, and the command's fixed values, in
// that order of increasing precedence. It mints an idempotency key for a
// mutation that carries none, and returns it so a failure can report it for
// a retry.
func buildRequest(cmd *cobra.Command, input protoreflect.MessageDescriptor, c *surface.Command, args []string, flags []surface.Flag) (proto.Message, string, error) {
	req := c.NewRequest()
	if got := req.ProtoReflect().Descriptor().FullName(); got != input.FullName() {
		return nil, "", fmt.Errorf("%s builds a %s, not a %s", c.Path, got, input.FullName())
	}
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
		if err := surface.Set(req.ProtoReflect(), c.Args[i], []string{arg}); err != nil {
			return nil, "", err
		}
	}
	for _, f := range flags {
		flag := cmd.Flags().Lookup(f.Name)
		if !flag.Changed {
			continue
		}
		if err := surface.Set(req.ProtoReflect(), f.Path, surface.Values(flag)); err != nil {
			return nil, "", fmt.Errorf("--%s: %w", f.Name, err)
		}
	}
	for _, fx := range c.Fixed {
		if err := surface.SetFixed(req.ProtoReflect(), fx.Path, fx.Value); err != nil {
			return nil, "", err
		}
	}
	key, minted := c.Key(req)
	if !minted {
		key = ""
	}
	return req, key, nil
}

func readFile(stdin io.Reader, name string) ([]byte, error) {
	if name == "-" {
		return io.ReadAll(stdin)
	}
	return os.ReadFile(name)
}

// atMostArgs refuses more positional arguments than the command names, as
// a usage error. Fewer is not refused here: --file can give what an
// argument would, so the service says what is missing.
func atMostArgs(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := cobra.MaximumNArgs(n)(cmd, args); err != nil {
			return usageError{err}
		}
		return nil
	}
}
