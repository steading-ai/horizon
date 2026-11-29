package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/spf13/cobra"

	"github.com/steading-ai/horizon/internal/admin"
	"github.com/steading-ai/horizon/internal/config"
	"github.com/steading-ai/horizon/internal/domain"
	"github.com/steading-ai/horizon/internal/server"
	"github.com/steading-ai/horizon/internal/server/interceptor"
	"github.com/steading-ai/horizon/internal/server/transport"
	"github.com/steading-ai/horizon/internal/version"
	"github.com/steading-ai/horizon/internal/webui"
)

// schemaPoll is how often a server that is not ready checks its database.
const schemaPoll = 2 * time.Second

func newServeCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the service: the API over the unix socket, and optionally the web UI and API over loopback HTTP and the tailnet",
		Long: `Run the service. It always listens on its unix socket, where callers
are identified by their uid. --http-address adds a loopback HTTP listener
for the web UI and the browser, whose callers are identified only when
--http-trusted says to act on them as the server's own uid.
--tailnet-hostname joins the tailnet as its own node, where callers are
identified by their node.

The server answers its health check at once, and takes work once the
database answers and its schema is current. A schema migrated past what
this build can serve is refused, and the server exits. SIGTERM or SIGINT
drains in-flight requests and exits.`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := settings(cmd)
			if err != nil {
				return err
			}
			return serve(cmd.Context(), s, cmd.ErrOrStderr())
		},
	}
	config.AddFlags(cmd.Flags(), config.DatabaseURL, config.HTTPAddress, config.HTTPTrusted, config.CORSOrigins,
		config.TailnetHostname, config.TailnetStateDir, config.LogLevel, config.ShutdownTimeout)
	return cmd
}

func serve(ctx context.Context, s config.Settings, logOut interface{ Write([]byte) (int, error) }) error {
	if s.DatabaseURL == "" {
		return usageError{errors.New("--database-url (or HORIZON_DATABASE_URL, or database_url in the config file) is required")}
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(s.LogLevel)); err != nil {
		return usageError{fmt.Errorf("log level %q: %w", s.LogLevel, err)}
	}
	log := slog.New(slog.NewJSONHandler(logOut, &slog.HandlerOptions{Level: level}))

	st, err := admin.Open(ctx, s.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()
	d := domain.New(st, version.String())

	resolvers := []interceptor.Resolver{interceptor.UnixResolver{}}
	var transports []server.Transport
	if err := transport.ValidateCORSOrigins(s.CORSOrigins); err != nil {
		return usageError{err}
	}
	if s.HTTPTrusted && s.HTTPAddress == "" {
		return usageError{errors.New("--http-trusted needs --http-address: there is no loopback listener to trust")}
	}
	if len(s.CORSOrigins) > 0 && s.TailnetHostname == "" {
		return usageError{errors.New("--cors-origin applies to the tailnet listener only, and --tailnet-hostname is not set")}
	}
	if s.HTTPAddress != "" {
		lb, err := transport.NewLoopback(s.HTTPAddress, s.HTTPTrusted)
		if err != nil {
			return usageError{err}
		}
		transports = append(transports, lb)
		if s.HTTPTrusted {
			resolvers = append(resolvers, interceptor.LoopbackResolver{UID: os.Getuid()})
		}
	}
	if s.TailnetHostname != "" {
		tn, err := transport.NewTailnet(transport.TailnetConfig{
			Hostname: s.TailnetHostname, AuthKey: os.Getenv("TS_AUTHKEY"), StateDir: s.TailnetStateDir,
			CORSOrigins: s.CORSOrigins, Logger: log,
		})
		if err != nil {
			return usageError{err}
		}
		transports = append(transports, tn)
		resolvers = append(resolvers, tn.Resolver())
	}

	ready := newReadiness(s.DatabaseURL, log)
	srv := server.New(server.Config{
		SocketPath:      s.Socket,
		ShutdownTimeout: s.ShutdownTimeout,
		Logger:          log,
		Interceptors: []connect.ServerInterceptor{
			interceptor.NewClient(),
			interceptor.NewPrincipal(server.NewIdentityLookup(d), resolvers...),
		},
		Transports: transports,
		Ready:      ready.check,
		Assets:     webui.Handler(),
	}, server.NewService(d), d)
	if err := srv.Listen(); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	refused := make(chan error, 1)
	go ready.watch(ctx, refused)
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ctx) }()
	select {
	case err := <-refused:
		stop()
		return errors.Join(err, <-served)
	case err := <-served:
		return err
	}
}

// readiness tracks whether the database answers and its schema is current.
type readiness struct {
	url string
	log *slog.Logger
	// state holds nil once ready, and otherwise why not.
	state atomic.Pointer[error]
}

func newReadiness(url string, log *slog.Logger) *readiness {
	r := &readiness{url: url, log: log}
	notYet := errors.New("checking the database")
	r.state.Store(&notYet)
	return r
}

func (r *readiness) check(context.Context) error {
	if err := r.state.Load(); err != nil {
		return *err
	}
	return nil
}

// watch checks the schema until it is current, then stops. A schema whose
// floor is above this build is refused on refused, which ends the server.
func (r *readiness) watch(ctx context.Context, refused chan<- error) {
	var last string
	for {
		status, err := admin.Status(ctx, r.url)
		if err == nil {
			err = status.Check()
		}
		var floor *admin.SchemaFloorError
		var behind *admin.SchemaBehindError
		var public error
		switch {
		case err == nil:
			r.state.Store(nil)
			r.log.Info("ready", "schema", status.Current)
			return
		case errors.As(err, &floor):
			refused <- fmt.Errorf("refusing to serve: %w", err)
			return
		case errors.As(err, &behind):
			// Schema versions say nothing an operator would keep private.
			public = behind
		default:
			// The cause can name the database's host and user, and the
			// health check answers anyone who can reach a listener, so
			// callers learn only that the database does not answer.
			public = errors.New("the database does not answer")
		}
		r.state.Store(&public)
		if err.Error() != last {
			r.log.Warn("not ready", "reason", err.Error())
			last = err.Error()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(schemaPoll):
		}
	}
}
