package cli

import (
	"encoding/json"
	"errors"

	"github.com/spf13/cobra"

	"github.com/steading-ai/horizon/internal/admin"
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
	cmd.AddCommand(newAdminMigrateCommand())
	return cmd
}

func newAdminMigrateCommand() *cobra.Command {
	var databaseURL string
	cmd := &cobra.Command{
		Use:   "migrate",
		Short: "Apply every pending migration, and print what was applied as JSON",
		Long: `Apply every pending migration to the database, and print a JSON object
naming the migrations applied and the schema version afterwards. Running it
on a current database applies nothing. A database migrated by a newer
horizon past what this build can serve is refused before anything changes.`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if databaseURL == "" {
				return usageError{errors.New("--database-url is required")}
			}
			report, err := admin.Migrate(cmd.Context(), databaseURL)
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(report)
		},
	}
	cmd.Flags().StringVar(&databaseURL, "database-url", "", "PostgreSQL connection URL of the database to migrate")
	return cmd
}
