// Package server is the service face of the binary: horizon's Connect
// handlers mounted on an HTTP server that listens on a unix socket and on
// any further [Transport] it is given.
//
// One mux carries every handler and every transport serves that mux, so a
// second way in cannot serve a different set or a stronger path
// (docs/architecture.md §2, docs/adrs/003-identity-and-local-trust.md).
// The store is never reached from here: handlers call the domain.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/steading-ai/horizon/gen/horizon/v1/horizonv1connect"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/domain"
	"github.com/steading-ai/horizon/internal/server/interceptor"
)

// Defaults for the fields of Config that may be left zero.
const (
	DefaultSocketMode      = os.FileMode(0o660)
	DefaultShutdownTimeout = 30 * time.Second
	// healthTimeout bounds one database probe from the health endpoint.
	healthTimeout = 2 * time.Second
)

// HealthPath is the route of the health check, outside the Connect
// namespace so a plain HTTP probe can hit it.
const HealthPath = "/healthz"

// Config is everything the transport needs to know.
type Config struct {
	// SocketPath is where the unix socket is created. Its parent directory
	// is created when missing. A stale socket nobody listens on is
	// replaced; a live one is an error.
	SocketPath string
	// SocketMode is the permission set on the socket. Zero means
	// [DefaultSocketMode], which admits the owner and the group only.
	SocketMode os.FileMode
	// SocketGroup is the group the socket is owned by, as a name or a
	// numeric id. Empty keeps the process's group.
	SocketGroup string
	// ShutdownTimeout bounds the drain. Zero means [DefaultShutdownTimeout].
	ShutdownTimeout time.Duration
	// Logger receives the server's structured log. Nil means slog.Default.
	Logger *slog.Logger
	// Interceptors wrap every Connect handler, in order, inside the
	// server's own logging and readiness interceptors.
	Interceptors []connect.ServerInterceptor
	// Transports are the ways in besides the unix socket.
	Transports []Transport
	// Ready reports whether the server can take work: nil once the
	// database answers and its schema is current. Calls made before then
	// fail as unavailable, and the health check says why, so the error's
	// text must be fit for any caller to read. Nil means always ready.
	Ready func(context.Context) error
	// Assets serves the web UI on the HTTP transports, under every path the
	// Connect handlers and the health check do not claim. Nil serves
	// nothing there.
	Assets http.Handler
}

// Transport is a way into the handlers besides the unix socket, which is
// built in.
type Transport interface {
	// Name identifies the transport in the log.
	Name() string
	// Listen binds the transport. It returns once the listener accepts
	// connections.
	Listen() (net.Listener, error)
	// ConnContext is the http.Server ConnContext for connections accepted
	// from the listener: what every request on the connection inherits,
	// and what the transport's identity resolver reads.
	ConnContext(ctx context.Context, conn net.Conn) context.Context
	// Guard wraps the shared handler with the transport's own checks, such
	// as Host and Origin validation, which run before anything else.
	Guard(next http.Handler) http.Handler
	// Close releases the transport once its listener has been closed.
	Close() error
}

// Server is the Connect handlers and the health check on one mux, served
// by one HTTP server per transport.
type Server struct {
	cfg Config
	log *slog.Logger
	db  domain.Pinger
	mux *http.ServeMux
	// servers and listeners are paired by index: the socket first, then
	// one per configured Transport.
	servers   []*http.Server
	listeners []net.Listener
	// draining closes when shutdown begins, before the listeners do.
	draining chan struct{}
}

// New builds a server around handler, with db answering the health check.
func New(cfg Config, handler horizonv1connect.HorizonServiceHandler, db domain.Pinger) *Server {
	if cfg.SocketMode == 0 {
		cfg.SocketMode = DefaultSocketMode
	}
	if cfg.ShutdownTimeout == 0 {
		cfg.ShutdownTimeout = DefaultShutdownTimeout
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Ready == nil {
		cfg.Ready = func(context.Context) error { return nil }
	}
	s := &Server{
		cfg:      cfg,
		log:      cfg.Logger,
		db:       db,
		mux:      http.NewServeMux(),
		draining: make(chan struct{}),
	}
	interceptors := append([]connect.ServerInterceptor{interceptor.NewLogging(cfg.Logger), newReadiness(cfg.Ready)}, cfg.Interceptors...)
	rpc := connect.NewServer(interceptors...)
	horizonv1connect.RegisterHorizonServiceHandler(rpc, handler)
	opts := append(codec.HandlerOptions(), connecthttp.WithReadMaxBytes(domain.MaxRequestBytes))
	connecthttp.Mount(s.mux, rpc, opts...)
	s.mux.HandleFunc("GET "+HealthPath, s.health)

	socket := s.newHTTPServer(interceptor.UnixConnContext, s.mux)
	s.servers = append(s.servers, socket)
	for _, t := range cfg.Transports {
		var handler http.Handler = s.mux
		if cfg.Assets != nil {
			handler = withAssets(s.mux, cfg.Assets)
		}
		s.servers = append(s.servers, s.newHTTPServer(t.ConnContext, t.Guard(handler)))
	}
	return s
}

// withAssets serves the web UI for every path the Connect mux does not
// claim, so the UI and the API share one origin.
func withAssets(api *http.ServeMux, assets http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := api.Handler(r); pattern != "" {
			api.ServeHTTP(w, r)
			return
		}
		assets.ServeHTTP(w, r)
	})
}

func (s *Server) newHTTPServer(connContext func(context.Context, net.Conn) context.Context, handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       time.Minute,
		IdleTimeout:       2 * time.Minute,
		BaseContext: func(net.Listener) context.Context {
			return withDraining(context.Background(), s.draining)
		},
		ConnContext: connContext,
	}
}

// Listen binds the socket and applies its permissions, then binds each
// transport. It returns once every listener accepts connections. A
// transport that fails to bind unwinds the ones before it.
func (s *Server) Listen() error {
	if len(s.listeners) > 0 {
		return errors.New("server: already listening")
	}
	l, err := listenUnix(s.cfg)
	if err != nil {
		return err
	}
	listeners := []net.Listener{l}
	s.log.Info("listening", "socket", s.cfg.SocketPath, "mode", fmt.Sprintf("%#o", s.cfg.SocketMode))
	for i, t := range s.cfg.Transports {
		tl, err := t.Listen()
		if err != nil {
			err = fmt.Errorf("server: %s: %w", t.Name(), err)
			for j := len(listeners) - 1; j >= 0; j-- {
				err = errors.Join(err, listeners[j].Close())
			}
			for j := i - 1; j >= 0; j-- {
				err = errors.Join(err, s.cfg.Transports[j].Close())
			}
			return err
		}
		listeners = append(listeners, tl)
		s.log.Info("listening", "transport", t.Name(), "addr", tl.Addr().String())
	}
	s.listeners = listeners
	return nil
}

// Addrs are the addresses the listeners are bound to, the socket first.
func (s *Server) Addrs() []net.Addr {
	addrs := make([]net.Addr, len(s.listeners))
	for i, l := range s.listeners {
		addrs[i] = l.Addr()
	}
	return addrs
}

// Serve accepts connections on every listener until ctx is cancelled, then
// drains: the listeners close and in-flight requests finish, bounded by the
// shutdown timeout. The socket file is removed and the transports closed on
// the way out. Serve returns nil after a clean drain.
func (s *Server) Serve(ctx context.Context) error {
	if len(s.listeners) == 0 {
		return errors.New("server: Serve called before Listen")
	}
	defer func() {
		if err := os.Remove(s.cfg.SocketPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.log.Warn("remove socket", "socket", s.cfg.SocketPath, "err", err)
		}
		for _, t := range s.cfg.Transports {
			if err := t.Close(); err != nil {
				s.log.Warn("close transport", "transport", t.Name(), "err", err)
			}
		}
	}()

	served := make(chan error, len(s.servers))
	for i, srv := range s.servers {
		go func() {
			served <- srv.Serve(s.listeners[i])
		}()
	}

	select {
	case err := <-served:
		return fmt.Errorf("server: serve: %w", errors.Join(err, s.closeAll()))
	case <-ctx.Done():
	}

	s.log.Info("draining", "timeout", s.cfg.ShutdownTimeout)
	close(s.draining)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), s.cfg.ShutdownTimeout)
	defer cancel()
	var shutdownErr error
	for _, srv := range s.servers {
		shutdownErr = errors.Join(shutdownErr, srv.Shutdown(shutdownCtx))
	}
	if shutdownErr != nil {
		s.log.Error("drain timed out; closing connections", "err", shutdownErr)
		return fmt.Errorf("server: shutdown: %w", errors.Join(shutdownErr, s.closeAll()))
	}
	for range s.servers {
		if err := <-served; !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("server: serve: %w", err)
		}
	}
	s.log.Info("stopped")
	return nil
}

func (s *Server) closeAll() error {
	var err error
	for _, srv := range s.servers {
		err = errors.Join(err, srv.Close())
	}
	return err
}

type drainingKey struct{}

func withDraining(ctx context.Context, ch <-chan struct{}) context.Context {
	return context.WithValue(ctx, drainingKey{}, ch)
}

// Draining returns a channel that closes when the server handling ctx's
// request starts shutting down. Outside a request it never closes.
func Draining(ctx context.Context) <-chan struct{} {
	if ch, ok := ctx.Value(drainingKey{}).(<-chan struct{}); ok {
		return ch
	}
	return nil
}
