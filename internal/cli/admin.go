package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"os/user"
	"strconv"
	"syscall"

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
	cmd.AddCommand(newAdminMigrateCommand(), newAdminBootstrapCommand(), newAdminDemoResetCommand(), newAdminSnapshotCommand(), newAdminRestoreCommand())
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
		principal   string
		name, kind  string
	)
	cmd := &cobra.Command{
		Use:   "bootstrap",
		Short: "Map a uid or a tailnet node to a principal, so it can call the service",
		Long: `Map a transport identity to a new principal: a uid, the invoking user's by
default, or a tailnet node's stable ID with --tailnet-node. With
--principal, map it to that existing principal instead, so one person's
uid and devices act as one principal. Mapping is an operator's act on the
database, never an RPC. Mapping an identity that is already mapped changes
nothing and prints the existing principal; mapping one that is another
principal's than --principal names is refused. Prints the principal as
JSON.`,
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
			if principal != "" {
				if cmd.Flags().Changed("name") || cmd.Flags().Changed("kind") {
					return usageError{errors.New("--principal maps to an existing principal, whose name and kind are its own; leave out --name and --kind")}
				}
				m.PrincipalID, m.Kind = principal, ""
			} else if m.DisplayName == "" {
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
	cmd.Flags().StringVar(&principal, "principal", "", "an existing principal's ID to map the identity to, instead of a new principal")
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

func newAdminSnapshotCommand() *cobra.Command {
	var (
		file, dir string
		keep      int
		ifBehind  int64
	)
	cmd := &cobra.Command{
		Use:   "snapshot",
		Short: "Copy every table to a snapshot file, for a restore",
		Long: `Copy every table of the database to a snapshot file in one consistent
transaction, while the service goes on writing: the records and every
revision, the ChangeSets, external keys, idempotency receipts, and the
instance. The file is a zip of each table's rows in COPY format with a
manifest naming the schema version and the instance; it is written under a
temporary name and renamed into place only when whole, so a snapshot that
fails leaves none. Print what was done as JSON.

--file names the file. --dir writes it into a directory instead, named
horizon-snapshot-<UTC time>-schema<version>.zip, and then removes all but
the --keep newest snapshots there; a failed snapshot removes nothing.

With --if-behind VERSION it first reads the database's schema version and,
when that is already VERSION or later, takes no snapshot, prints why under
"skipped", and exits 0. The rpm's pre-install step runs it this way with
the schema the incoming release migrates to, so an upgrade that migrates
nothing takes no snapshot. A database horizon has never migrated has
nothing to lose, so --if-behind skips it too; without --if-behind, a
snapshot of it fails.

The database's schema need not be this build's: the snapshot records
whatever version it holds. This is the operator's backup. horizon admin
restore brings a database back to exactly it. The logical export, horizon
export, is not a backup.`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			switch {
			case file == "" && dir == "":
				return usageError{errors.New("--file or --dir is required: where to write the snapshot")}
			case file != "" && dir != "":
				return usageError{errors.New("--file and --dir name two places; give one")}
			case keep < 1:
				return usageError{fmt.Errorf("--keep must be at least 1, not %d", keep)}
			case cmd.Flags().Changed("keep") && dir == "":
				return usageError{errors.New("--keep prunes the snapshots in --dir; without --dir there is nothing to prune")}
			case cmd.Flags().Changed("if-behind") && ifBehind < 1:
				return usageError{fmt.Errorf("--if-behind must be a schema version, 1 or more, not %d", ifBehind)}
			}
			databaseURL, err := requireDatabaseURL(cmd)
			if err != nil {
				return err
			}
			// An interrupted snapshot removes its partial file.
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			res, err := admin.TakeSnapshot(ctx, databaseURL, admin.SnapshotParams{File: file, Dir: dir, Keep: keep, IfBehind: ifBehind})
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(res)
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "the snapshot file to write")
	cmd.Flags().StringVar(&dir, "dir", "", "a directory to write the snapshot into, under a name of its own")
	cmd.Flags().IntVar(&keep, "keep", admin.DefaultSnapshotKeep, "how many snapshots to leave in --dir, this one included")
	cmd.Flags().Int64Var(&ifBehind, "if-behind", 0, "take a snapshot only if the database's schema version is below this one")
	config.AddFlags(cmd.Flags(), config.DatabaseURL)
	return cmd
}

func newAdminRestoreCommand() *cobra.Command {
	var (
		file  string
		clean bool
	)
	cmd := &cobra.Command{
		Use:   "restore",
		Short: "Restore a database to exactly a snapshot",
		Long: `Restore the database to exactly the snapshot --file names: every ID, the
instance, every revision and ChangeSet, and the idempotency receipts, so a
retried request replays as it did before. The schema is rebuilt with this
build's migrations, to exactly the snapshot's version, before the rows are
copied back in one transaction.

It refuses a damaged snapshot, one whose rows or revision history do not
add up, a snapshot whose schema this build does not carry (one taken by a
newer horizon), and a database that already holds anything, unless --clean,
which drops everything it holds first. Every check the file can answer runs
before anything is dropped, but a restore that then fails while copying
leaves the database empty, and what --clean dropped is not brought back:
take a snapshot of it first if it matters. Stop the service before
restoring; anything written after the snapshot was taken is not in it.
Print what was restored as JSON.`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if file == "" {
				return usageError{errors.New("--file is required: the snapshot file to restore")}
			}
			databaseURL, err := requireDatabaseURL(cmd)
			if err != nil {
				return err
			}
			log := slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), nil))
			// An interrupted restore rolls back its copy and drops what it
			// migrated, as any failed one does.
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			res, err := admin.Restore(ctx, databaseURL, admin.RestoreParams{Path: file, Clean: clean}, log)
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(res)
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "the snapshot file to restore")
	cmd.Flags().BoolVar(&clean, "clean", false, "drop everything the database holds before restoring")
	config.AddFlags(cmd.Flags(), config.DatabaseURL)
	return cmd
}
