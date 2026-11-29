// Package cli is horizon's command tree: the client commands, and the
// commands that serve, run MCP over stdio, diagnose, and administer.
package cli

import (
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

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

// Run executes the command line in args and returns the process's exit
// status.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	root := newRoot()
	if args == nil {
		args = []string{} // cobra reads os.Args when given nil
	}
	root.SetArgs(args)
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(stderr)
	if err := root.Execute(); err != nil {
		_, _ = fmt.Fprintln(stderr, "horizon:", err)
		var usage usageError
		if errors.As(err, &usage) {
			return exitUsage
		}
		return exitError
	}
	return exitOK
}

func newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:   "horizon",
		Short: "What you're exploring, what you want to achieve or maintain, and where you've chosen to invest",
		Long: `horizon is one binary: the CLI, the MCP server, and the service.

Run without a subcommand it prints this help.`,
		SilenceUsage:  true,
		SilenceErrors: true,
		// The root runs, so cobra hands an unknown subcommand to RunE as an
		// argument, and noArgs reports it as a usage error.
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return usageError{err} })
	root.AddCommand(newVersionCommand(), newAdminCommand())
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
