package cli

import (
	"io"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/client"
	"github.com/steading-ai/horizon/internal/mcptools"
)

// newMCPCommand serves every procedure as an MCP tool over stdio, calling
// the service through the same client, settings, and precedence as the CLI.
// The service records the MCP client's name as the calls' client label.
func newMCPCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Serve horizon's operations as MCP tools over stdio",
		Long: `Serve horizon's operations as MCP tools over stdio, for an agent that
speaks MCP. Each tool is one procedure of the API, with its request as the
input schema; it reaches the service over the unix socket, or --address, as
the CLI does, and can do nothing the API does not allow.`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := settings(cmd)
			if err != nil {
				return err
			}
			// A transport the settings cannot make is a mistake in how the
			// command was run, found before any agent connects.
			if _, err := client.New(s, client.Identity{Kind: horizonv1.ClientKind_CLIENT_KIND_MCP}); err != nil {
				return usageError{err}
			}
			server := mcptools.NewServer(func(label string) (mcptools.Caller, error) {
				return client.New(s, client.Identity{Kind: horizonv1.ClientKind_CLIENT_KIND_MCP, Label: label})
			})
			return server.Run(cmd.Context(), &mcp.IOTransport{Reader: readCloser{cmd.InOrStdin()}, Writer: writeCloser{cmd.OutOrStdout()}})
		},
	}
}

// readCloser and writeCloser give the command's streams the Close an MCP
// transport asks for, leaving the process's own stdio open.
type readCloser struct{ io.Reader }

func (readCloser) Close() error { return nil }

type writeCloser struct{ io.Writer }

func (writeCloser) Close() error { return nil }
