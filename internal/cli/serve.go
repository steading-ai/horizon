package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/spf13/cobra"

	"github.com/steading-ai/horizon/internal/admin"
	"github.com/steading-ai/horizon/internal/config"
	"github.com/steading-ai/horizon/internal/domain"
	"github.com/steading-ai/horizon/internal/sdnotify"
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
		config.TailnetHostname, config.TailnetTags, config.TailnetStateDir, config.TailnetWireGuardPort, config.LogLevel, config.ShutdownTimeout)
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
	if len(s.TailnetTags) > 0 && s.TailnetHostname == "" {
		return usageError{errors.New("--tailnet-tag applies to the tailnet node only, and --tailnet-hostname is not set")}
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
	var tailnet *transport.Tailnet
	if s.TailnetHostname != "" {
		tn, err := transport.NewTailnet(transport.TailnetConfig{
			Hostname: s.TailnetHostname, AuthKey: os.Getenv("TS_AUTHKEY"), Tags: s.TailnetTags, StateDir: s.TailnetStateDir,
			WireGuardPort: s.TailnetWireGuardPort,
			CORSOrigins:   s.CORSOrigins, Logger: log,
		})
		if err != nil {
			return usageError{err}
		}
		tailnet = tn
		transports = append(transports, tn, tn.Redirect())
		resolvers = append(resolvers, tn.Resolver())
	}

	notifier := sdnotify.FromEnvironment()
	ready := newReadiness(s.DatabaseURL, log, notifier)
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
	_ = notifier.Notify(sdnotify.Status("joining the tailnet and binding the socket"))
	if err := srv.Listen(); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	refused := make(chan error, 1)
	go ready.watch(ctx, refused)
	var status atomic.Pointer[string]
	go announce(ctx, ready, tailnet, notifier, &status, log)
	if interval, ok := sdnotify.WatchdogInterval(); ok && notifier.Enabled() {
		checks := []func(context.Context) error{answers(s.Socket)}
		if tailnet != nil {
			checks = append(checks, tailnet.Healthy)
		}
		go watchdog(ctx, interval, checks, notifier, &status, log)
	}
	// The stopping notice is sent once shutdown begins, and serve returns
	// only after it has been, so systemd hears it before the process exits
	// even when nothing in flight delays the shutdown.
	stopping := make(chan struct{})
	go func() {
		defer close(stopping)
		<-ctx.Done()
		_ = notifier.Notify(sdnotify.Stopping, sdnotify.Status("stopping: finishing requests in flight"))
	}()
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ctx) }()
	select {
	case err = <-refused:
		stop()
		err = errors.Join(err, <-served)
	case err = <-served:
		stop()
	}
	<-stopping
	return err
}

// probePoll is how often a server whose tailnet probe failed tries again.
const probePoll = 2 * time.Second

// probeGrace is how long a failing tailnet probe goes unreported: a node
// that has just joined can take a few seconds before it reaches itself.
const probeGrace = 10 * time.Second

// certificateTimeout bounds one attempt to fetch the node's certificate,
// which the first time is issued while the service waits.
const certificateTimeout = 3 * time.Minute

// certificateBackoff is the longest wait between attempts to fetch the
// node's certificate, which double from probePoll after each failure, so a
// certificate authority that refuses is not asked again at once.
const certificateBackoff = time.Minute

// readiness tracks whether the database answers and its schema is current.
type readiness struct {
	url    string
	log    *slog.Logger
	notify *sdnotify.Notifier
	// state holds nil once ready, and otherwise why not.
	state atomic.Pointer[error]
	// current is closed once the schema is current, with the schema's
	// version in schema.
	current chan struct{}
	schema  int64
}

func newReadiness(url string, log *slog.Logger, notify *sdnotify.Notifier) *readiness {
	r := &readiness{url: url, log: log, notify: notify, current: make(chan struct{})}
	notYet := errors.New("checking the database")
	r.state.Store(&notYet)
	return r
}

// announce tells systemd the service is ready once every caller can use
// it: the socket and every listener are bound, which Listen did, the
// database answers with a current schema, the tailnet node has its
// certificate, and a caller on the tailnet would reach the service over
// TLS and be identified. Until then its status says what it waits for.
func announce(ctx context.Context, r *readiness, tailnet *transport.Tailnet, notify *sdnotify.Notifier, serving *atomic.Pointer[string], log *slog.Logger) {
	select {
	case <-ctx.Done():
		return
	case <-r.current:
	}
	status := fmt.Sprintf("serving; schema %d", r.schema)
	if tailnet != nil {
		if !awaitCertificate(ctx, tailnet, notify, log) || !awaitProbe(ctx, func(ctx context.Context) error { return tailnet.Probe(ctx, server.HealthPath) }, probeGrace, probePoll, notify, log) {
			return
		}
		status += "; " + tailnet.URL()
	}
	serving.Store(&status)
	log.Info("serving", "status", status)
	_ = notify.Notify(sdnotify.Ready, sdnotify.Status(status))
}

// awaitCertificate fetches the tailnet node's certificate until it has
// one, saying so in the status, and reports false if ctx ends first.
func awaitCertificate(ctx context.Context, tailnet *transport.Tailnet, notify *sdnotify.Notifier, log *slog.Logger) bool {
	waiting := "waiting for a tailnet certificate for " + strings.TrimPrefix(tailnet.URL(), "https://")
	log.Info(waiting)
	_ = notify.Notify(sdnotify.Status(waiting))
	var last string
	wait := probePoll
	for {
		cctx, cancel := context.WithTimeout(ctx, certificateTimeout)
		err := tailnet.Certificate(cctx)
		cancel()
		if err == nil {
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		if err.Error() != last {
			log.Warn("not ready", "reason", err.Error())
			_ = notify.Notify(sdnotify.Status(waiting + ": " + err.Error()))
			last = err.Error()
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(wait):
		}
		wait = min(2*wait, certificateBackoff)
	}
}

// awaitProbe runs probe, every poll, until a caller on the tailnet would
// reach the service and be identified, and reports false if ctx ends
// first. Failures within grace of the first are logged at debug only.
func awaitProbe(ctx context.Context, probe func(context.Context) error, grace, poll time.Duration, notify *sdnotify.Notifier, log *slog.Logger) bool {
	_ = notify.Notify(sdnotify.Status("checking the service over the tailnet"))
	quiet := time.Now().Add(grace)
	var last string
	for {
		pctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := probe(pctx)
		cancel()
		if err == nil {
			return true
		}
		switch {
		case ctx.Err() != nil:
			return false
		case time.Now().Before(quiet):
			log.Debug("tailnet probe failed; trying again", "reason", err.Error())
		case err.Error() != last:
			log.Warn("not ready", "reason", err.Error())
			_ = notify.Notify(sdnotify.Status("waiting for the tailnet: " + err.Error()))
			last = err.Error()
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(poll):
		}
	}
}

// watchdog tells systemd the service is alive as often as the unit's
// WatchdogSec= asks, while every check passes: each is something a restart
// would mend, such as the server no longer answering on its socket or the
// node having left the tailnet. A database that stops answering is no
// reason to restart, which would not bring it back; readiness reports it
// instead. A failed check says so in the status, and the status says what
// the service is doing again once every check passes.
func watchdog(ctx context.Context, interval time.Duration, checks []func(context.Context) error, notify *sdnotify.Notifier, status *atomic.Pointer[string], log *slog.Logger) {
	tick := time.NewTicker(interval / 3)
	defer tick.Stop()
	var last string
	for {
		var failed error
		for _, check := range checks {
			cctx, cancel := context.WithTimeout(ctx, interval/3)
			failed = check(cctx)
			cancel()
			if failed != nil {
				break
			}
		}
		switch {
		case failed == nil:
			if last != "" {
				log.Info("healthy")
				if current := status.Load(); current != nil {
					_ = notify.Notify(sdnotify.Watchdog, sdnotify.Status(*current))
				} else {
					_ = notify.Notify(sdnotify.Watchdog)
				}
			} else {
				_ = notify.Notify(sdnotify.Watchdog)
			}
			last = ""
		case failed.Error() != last:
			log.Warn("unhealthy", "reason", failed.Error())
			_ = notify.Notify(sdnotify.Status("unhealthy: " + failed.Error()))
			last = failed.Error()
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// answers is a check that the server still answers its health check on
// the unix socket at path, whatever it says: only a server that has stopped
// serving fails it.
func answers(path string) func(context.Context) error {
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", path)
		},
		DisableKeepAlives: true,
	}}
	return func(ctx context.Context) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://horizon"+server.HealthPath, nil)
		if err != nil {
			return err
		}
		res, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("the server does not answer on its socket: %w", err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		return res.Body.Close()
	}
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
			r.schema = status.Current
			close(r.current)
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
			_ = r.notify.Notify(sdnotify.Status("waiting for the database: " + public.Error()))
			last = err.Error()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(schemaPoll):
		}
	}
}
