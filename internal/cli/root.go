// Package cli is horizon's command tree: the client commands, derived from
// the contract, and the commands that serve, run MCP over stdio, diagnose,
// and administer.
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
	"golang.org/x/term"
	"google.golang.org/protobuf/proto"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/client"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/config"
	"github.com/steading-ai/horizon/internal/version"
)

// Exit statuses, part of the public CLI contract
// (docs/adrs/004-wire-formats-and-error-details.md).
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

// usageError marks a failure in how the command was invoked, as opposed to a
// failure of the operation it asked for.
type usageError struct{ err error }

func (e usageError) Error() string { return e.err.Error() }
func (e usageError) Unwrap() error { return e.err }

// app is what every command shares: where it writes, and how it reaches
// the service.
type app struct {
	stdout io.Writer
	stderr io.Writer
}

// Run executes the command line in args and returns the process's exit
// status. A failure is one JSON object on stderr.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	a := &app{stdout: stdout, stderr: stderr}
	root := newRoot(a)
	if args == nil {
		args = []string{} // cobra reads os.Args when given nil
	}
	root.SetArgs(args)
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(stderr)
	if err := root.Execute(); err != nil {
		writeError(stderr, err)
		var usage usageError
		if errors.As(err, &usage) {
			return exitUsage
		}
		return exitError
	}
	return exitOK
}

func newRoot(a *app) *cobra.Command {
	root := &cobra.Command{
		Use:   "horizon",
		Short: "What you're exploring, what you want to achieve or maintain, and where you've chosen to invest",
		Long: `horizon is one binary: the CLI, the MCP server, and the service.

Run with a command it is the CLI, a Connect client of the service over its
unix socket, or of --address. "horizon serve" runs the service, "horizon
mcp" serves the CLI's operations as MCP tools over stdio, "horizon admin"
operates the database directly, and "horizon doctor" says what is wrong.

Output is text on a terminal and JSON otherwise, or as -o says. A failure
is one JSON object on stderr: {"code": ..., "message": ..., "details": [...]}.
Exit status is 0 on success, 1 on a failure, and 2 on a usage error.`,
		SilenceUsage:  true,
		SilenceErrors: true,
		// The root runs, so cobra hands an unknown subcommand to RunE as an
		// argument, and noArgs reports it as a usage error.
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return usageError{err} })
	config.AddConfigFlag(root.PersistentFlags())
	config.AddFlags(root.PersistentFlags(), config.Address, config.Socket, config.Output)
	root.AddCommand(newVersionCommand(), newAdminCommand(), newServeCommand(), newDoctorCommand(a), newMCPCommand(), newDemoCommand(), newExportCommand(a))
	addDerived(root, a)
	return root
}

// noArgs rejects positional arguments as a usage error, which is also what
// an unknown subcommand is.
func noArgs(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return usageError{fmt.Errorf("unknown command %q for %q", args[0], cmd.CommandPath())}
	}
	return nil
}

func newVersionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version of this build",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), version.String())
			return err
		},
	}
}

// settings resolves the configuration for cmd.
func settings(cmd *cobra.Command) (config.Settings, error) {
	s, err := config.Load(cmd.Flags())
	if err != nil {
		return config.Settings{}, usageError{err}
	}
	return s, nil
}

// client is the service client the settings name, asserting the CLI as its
// client kind.
func (a *app) client(cmd *cobra.Command) (*client.Client, error) {
	s, err := settings(cmd)
	if err != nil {
		return nil, err
	}
	return client.New(s, client.Identity{Kind: horizonv1.ClientKind_CLIENT_KIND_CLI})
}

// print writes a response in the output format: one line of the codec's
// JSON, or that JSON laid out for a person.
func (a *app) print(cmd *cobra.Command, msg proto.Message) error {
	s, err := settings(cmd)
	if err != nil {
		return err
	}
	var raw []byte
	if outputJSON(s, cmd.OutOrStdout()) {
		raw, err = codec.Marshal(msg)
	} else {
		raw, err = codec.MarshalIndent(msg)
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s\n", raw)
	return err
}

// outputJSON reports whether output is JSON: when -o says so, or when it
// says nothing and stdout is not a terminal.
func outputJSON(s config.Settings, out io.Writer) bool {
	switch s.Output {
	case "json":
		return true
	case "text":
		return false
	}
	f, ok := out.(*os.File)
	return !ok || !term.IsTerminal(int(f.Fd()))
}
