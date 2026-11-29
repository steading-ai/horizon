package cli

import (
	"encoding/json"
	"errors"
	"os"
	"os/user"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/steading-ai/horizon/internal/admin"
	"github.com/steading-ai/horizon/internal/config"
)

// newAdminCommand is the operator's command family: it acts on the
// database directly, never through the API, and is distinct from record
// authoring.
func newAdminCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "admin",
		Short: "Administer a deployment directly against its database",
		Args:  noArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(newAdminMigrateCommand(), newAdminBootstrapCommand(), newAdminDemoResetCommand())
	return cmd
}

func newAdminMigrateCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "migrate",
		Short: "Apply every pending migration, and print what was applied as JSON",
		Long: `Apply every pending migration to the database, and print a JSON object
naming the migrations applied and the schema version afterwards. Running it
on a current database applies nothing. A database migrated by a newer
horizon past what this build can serve is refused before anything changes.`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			databaseURL, err := requireDatabaseURL(cmd)
			if err != nil {
				return err
			}
			report, err := admin.Migrate(cmd.Context(), databaseURL)
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(report)
		},
	}
	config.AddFlags(cmd.Flags(), config.DatabaseURL)
	return cmd
}

// requireDatabaseURL is the database URL the settings give, which an admin
// command cannot act without.
func requireDatabaseURL(cmd *cobra.Command) (string, error) {
	s, err := settings(cmd)
	if err != nil {
		return "", err
	}
	if s.DatabaseURL == "" {
		return "", usageError{errors.New("--database-url (or HORIZON_DATABASE_URL, or database_url in the config file) is required")}
	}
	return s.DatabaseURL, nil
}

func newAdminBootstrapCommand() *cobra.Command {
	var (
		uid         int
		tailnetNode string
		name, kind  string
	)
	cmd := &cobra.Command{
		Use:   "bootstrap",
		Short: "Map a uid or a tailnet node to a principal, so it can call the service",
		Long: `Map a transport identity to a new principal: a uid, the invoking user's by
default, or a tailnet node's stable ID with --tailnet-node. Mapping is an
operator's act on the database, never an RPC. Mapping an identity that is
already mapped changes nothing and prints the existing principal. Prints
the principal as JSON.`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			databaseURL, err := requireDatabaseURL(cmd)
			if err != nil {
				return err
			}
			m := admin.Mapping{Scheme: "unix", Value: strconv.Itoa(uid), Kind: kind, DisplayName: name}
			if tailnetNode != "" {
				if cmd.Flags().Changed("uid") {
					return usageError{errors.New("give --uid or --tailnet-node, not both")}
				}
				m.Scheme, m.Value = "tailscale", tailnetNode
			}
			if m.DisplayName == "" {
				m.DisplayName = defaultDisplayName()
			}
			out, err := admin.Bootstrap(cmd.Context(), databaseURL, m)
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(out)
		},
	}
	config.AddFlags(cmd.Flags(), config.DatabaseURL)
	cmd.Flags().IntVar(&uid, "uid", os.Getuid(), "the uid to map (default the invoking user's)")
	cmd.Flags().StringVar(&tailnetNode, "tailnet-node", "", "a tailnet node's stable ID to map instead of a uid")
	cmd.Flags().StringVar(&name, "name", "", "the principal's display name (default the invoking user's login name)")
	cmd.Flags().StringVar(&kind, "kind", "user", "the principal's kind: user, agent, or service")
	return cmd
}

// defaultDisplayName is the invoking user's login name, or a generic name
// when the system cannot say.
func defaultDisplayName() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	return "operator"
}

func newAdminDemoResetCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "demo-reset",
		Short: "Drop, recreate, and migrate a demo database",
		Long: `Drop the database --database-url names, recreate it empty, and migrate
it, ready for "horizon demo seed". It acts only on a database whose name
ends in _demo, and refuses any other, so real data is never at risk.`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			databaseURL, err := requireDatabaseURL(cmd)
			if err != nil {
				return err
			}
			report, err := admin.DemoReset(cmd.Context(), databaseURL)
			if errors.Is(err, admin.ErrNotDemo) {
				return usageError{err}
			}
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(report)
		},
	}
	config.AddFlags(cmd.Flags(), config.DatabaseURL)
	return cmd
}
