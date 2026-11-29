package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/spf13/cobra"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/admin"
	"github.com/steading-ai/horizon/internal/client"
	"github.com/steading-ai/horizon/internal/config"
	"github.com/steading-ai/horizon/internal/server"
	"github.com/steading-ai/horizon/internal/webui"
)

// doctorTimeout bounds each network check.
const doctorTimeout = 5 * time.Second

// Check is one finding of horizon doctor.
type Check struct {
	// Name is what was checked.
	Name string `json:"name"`
	// Status is ok, warn, fail, or skip.
	Status string `json:"status"`
	// Detail says what was found.
	Detail string `json:"detail"`
	// Fix says what to do about a warning or a failure.
	Fix string `json:"fix,omitempty"`
}

func newDoctorCommand(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check that horizon is configured and the service is reachable, authenticates this caller, and is ready",
		Long: `Run each check and print them as a JSON list: the configuration, whether
the service is reachable, whether it authenticates this caller, the
database and its schema as the server reports them, the schema itself when
--database-url (or HORIZON_DATABASE_URL) is given, and whether this binary
carries the web UI. The schema check tells a migration this build has
pending apart from a schema this build cannot serve at all, which the
service refuses before it answers anything. Each has a status (ok, warn,
fail, or skip), a detail, and a fix. Exits 1 when any check fails.`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			checks := doctor(cmd)
			if err := a.printChecks(cmd, checks); err != nil {
				return err
			}
			for _, c := range checks {
				if c.Status == "fail" {
					return errors.New("horizon doctor: a check failed")
				}
			}
			return nil
		},
	}
	config.AddFlags(cmd.Flags(), config.DatabaseURL)
	return cmd
}

func doctor(cmd *cobra.Command) []Check {
	s, err := config.Load(cmd.Flags())
	if err != nil {
		return []Check{{Name: "configuration", Status: "fail", Detail: err.Error(), Fix: "correct the flag, HORIZON_* variable, or config file it names"}}
	}
	cfg := Check{Name: "configuration", Status: "ok", Detail: "no config file; flags, environment, and defaults"}
	if s.File != "" {
		cfg.Detail = "read " + s.File
	}
	checks := []Check{cfg}

	cl, err := client.New(s, client.Identity{Kind: horizonv1.ClientKind_CLIENT_KIND_CLI, Label: "doctor"})
	if err != nil {
		return append(checks, Check{Name: "service", Status: "fail", Detail: err.Error(), Fix: "set --address to an http or https URL, or leave it empty to use the unix socket"})
	}

	ctx, cancel := context.WithTimeout(cmd.Context(), doctorTimeout)
	defer cancel()
	health, healthErr := fetchHealth(ctx, cl)
	if healthErr != nil {
		checks = append(checks,
			Check{Name: "service", Status: "fail", Detail: healthErr.Error(),
				Fix: "start the service with horizon serve, or point --socket or --address at the one that is running"},
			Check{Name: "authentication", Status: "skip", Detail: "the service is not reachable"},
			Check{Name: "database", Status: "skip", Detail: "the service is not reachable"})
	} else {
		checks = append(checks, Check{Name: "service", Status: "ok", Detail: "reachable at " + cl.Target()})
		checks = append(checks, authCheck(ctx, cl))
		checks = append(checks, databaseCheck(health))
	}

	checks = append(checks, schemaCheck(cmd.Context(), s.DatabaseURL))

	ui := Check{Name: "web_ui", Status: "ok", Detail: "this binary carries the built web UI"}
	if !webui.Available() {
		ui = Check{Name: "web_ui", Status: "warn", Detail: "this binary was built without the web UI; the API, the CLI, and MCP still work",
			Fix: "build with make build, which builds the UI before the binary"}
	}
	return append(checks, ui)
}

func fetchHealth(ctx context.Context, cl *client.Client) (server.Health, error) {
	res, err := cl.Health(ctx)
	if err != nil {
		var unreachable *client.UnreachableError
		if errors.As(err, &unreachable) {
			return server.Health{}, unreachable
		}
		return server.Health{}, fmt.Errorf("horizon is not reachable at %s: %w", cl.Target(), err)
	}
	defer res.Body.Close() //nolint:errcheck // read-only response
	var h server.Health
	if err := json.NewDecoder(res.Body).Decode(&h); err != nil {
		return server.Health{}, fmt.Errorf("%s answered its health check with something that is not horizon's (HTTP %d)", cl.Target(), res.StatusCode)
	}
	if res.StatusCode != http.StatusOK && h.Status == "" {
		return server.Health{}, fmt.Errorf("%s answered its health check with HTTP %d", cl.Target(), res.StatusCode)
	}
	return h, nil
}

func authCheck(ctx context.Context, cl *client.Client) Check {
	_, err := cl.Service.GetCapabilities(ctx, &horizonv1.GetCapabilitiesRequest{})
	switch connect.CodeOf(err) {
	case connect.CodeUnauthenticated:
		var cerr *connect.Error
		detail := "the service does not know this caller"
		if errors.As(err, &cerr) {
			detail = cerr.Message()
		}
		return Check{Name: "authentication", Status: "fail", Detail: detail,
			Fix: "an operator maps this caller to a principal: horizon admin bootstrap --database-url URL (for the current uid), or --tailnet-node ID"}
	case connect.CodeUnavailable:
		return Check{Name: "authentication", Status: "skip", Detail: "the service is not ready, so it identifies no one yet"}
	}
	if err != nil {
		return Check{Name: "authentication", Status: "fail", Detail: err.Error(), Fix: "see the service's log"}
	}
	return Check{Name: "authentication", Status: "ok", Detail: "the service authenticates this caller"}
}

func databaseCheck(h server.Health) Check {
	if h.Database == "ok" {
		return Check{Name: "database", Status: "ok", Detail: "the database answers and its schema is current"}
	}
	return Check{Name: "database", Status: "fail", Detail: h.Database,
		Fix: "start PostgreSQL and check the service's database URL; if the schema is behind, run horizon admin migrate"}
}

func (a *app) printChecks(cmd *cobra.Command, checks []Check) error {
	s, _ := config.Load(cmd.Flags())
	out := cmd.OutOrStdout()
	if outputJSON(s, out) {
		return json.NewEncoder(out).Encode(checks)
	}
	for _, c := range checks {
		line := fmt.Sprintf("%-5s %-15s %s", c.Status, c.Name, c.Detail)
		if c.Fix != "" {
			line += "\n      fix: " + c.Fix
		}
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}
	return nil
}

// schemaCheck reads the database's schema directly, which tells a pending
// migration apart from a schema this build cannot serve. Its details name
// schema versions only, never the database URL.
func schemaCheck(ctx context.Context, databaseURL string) Check {
	if databaseURL == "" {
		return Check{Name: "schema", Status: "skip", Detail: "no database URL is configured, so the schema is judged only by the service",
			Fix: "pass --database-url, or set HORIZON_DATABASE_URL, to check the schema directly"}
	}
	ctx, cancel := context.WithTimeout(ctx, doctorTimeout)
	defer cancel()
	status, err := admin.Status(ctx, databaseURL)
	if err != nil {
		reason, fix := admin.Trouble(err)
		return Check{Name: "schema", Status: "fail", Detail: reason, Fix: fix}
	}
	if err := status.Servable(); err != nil {
		return Check{Name: "schema", Status: "fail", Detail: "incompatible schema: " + err.Error(),
			Fix: fmt.Sprintf("install a horizon that carries migration %d, or restore a snapshot taken before the upgrade with horizon admin restore", status.Floor)}
	}
	switch {
	case status.Pending():
		return Check{Name: "schema", Status: "fail", Detail: fmt.Sprintf("migration pending: the schema is at %d and this build's is %d", status.Current, status.Latest),
			Fix: "run horizon admin migrate"}
	case status.Ahead():
		return Check{Name: "schema", Status: "ok", Detail: fmt.Sprintf("the schema is at %d, newer than this build's %d, which can still serve it", status.Current, status.Latest)}
	}
	return Check{Name: "schema", Status: "ok", Detail: fmt.Sprintf("the schema is current, at %d", status.Current)}
}
