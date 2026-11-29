package transport

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"tailscale.com/client/local"
	"tailscale.com/tsnet"

	"github.com/steading-ai/horizon/internal/server/interceptor"
)

// DefaultUpTimeout bounds joining the tailnet at startup.
const DefaultUpTimeout = 60 * time.Second

// TailnetConfig configures the tailnet listener.
type TailnetConfig struct {
	// Hostname is the node's name on the tailnet.
	Hostname string
	// AuthKey enrols the node the first time; tsnet also reads TS_AUTHKEY.
	AuthKey string
	// StateDir is where tsnet keeps the node's state between runs.
	StateDir string
	// Port is the tailnet port to listen on, 80 by default.
	Port uint16
	// CORSOrigins are browser origins let through besides the node's own.
	CORSOrigins []string
	// Logger receives tsnet's log.
	Logger *slog.Logger
}

// Tailnet joins the tailnet as its own node and listens there. A caller is
// identified by WhoIs, and Host and Origin must name the node.
type Tailnet struct {
	cfg   TailnetConfig
	log   *slog.Logger
	ts    *tsnet.Server
	lc    *local.Client
	hosts []string
}

// NewTailnet prepares the node; it joins in Listen.
func NewTailnet(cfg TailnetConfig) (*Tailnet, error) {
	if cfg.Hostname == "" {
		return nil, errors.New("transport: tailnet hostname is required")
	}
	if cfg.Port == 0 {
		cfg.Port = 80
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	log := cfg.Logger.With("transport", "tailnet")
	return &Tailnet{cfg: cfg, log: log, ts: &tsnet.Server{
		Hostname: cfg.Hostname,
		AuthKey:  cfg.AuthKey,
		Dir:      cfg.StateDir,
		Logf:     func(format string, args ...any) { log.Debug(fmt.Sprintf(format, args...)) },
		UserLogf: func(format string, args ...any) { log.Info(fmt.Sprintf(format, args...)) },
	}}, nil
}

// Name implements server.Transport.
func (t *Tailnet) Name() string { return "tailnet" }

// Listen implements server.Transport: it joins the tailnet, then listens.
func (t *Tailnet) Listen() (net.Listener, error) {
	ctx, cancel := context.WithTimeout(context.Background(), DefaultUpTimeout)
	defer cancel()
	status, err := t.ts.Up(ctx)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("transport: join tailnet as %q: %w", t.cfg.Hostname, err), t.ts.Close())
	}
	lc, err := t.ts.LocalClient()
	if err != nil {
		return nil, errors.Join(fmt.Errorf("transport: tailnet local client: %w", err), t.ts.Close())
	}
	t.lc = lc
	l, err := t.ts.Listen("tcp", fmt.Sprintf(":%d", t.cfg.Port))
	if err != nil {
		return nil, errors.Join(fmt.Errorf("transport: listen on tailnet port %d: %w", t.cfg.Port, err), t.ts.Close())
	}
	names := []string{t.cfg.Hostname}
	if status.Self != nil && status.Self.DNSName != "" {
		names = append(names, strings.TrimSuffix(status.Self.DNSName, "."))
	}
	t.hosts = hostsFor(names, t.cfg.Port)
	t.log.Info("joined tailnet", "hostname", t.cfg.Hostname, "names", names, "port", t.cfg.Port)
	return l, nil
}

// hostsFor is the Host values a request to one of names on port may carry.
func hostsFor(names []string, port uint16) []string {
	var hosts []string
	for _, name := range names {
		if port == 80 {
			hosts = append(hosts, name)
		}
		hosts = append(hosts, net.JoinHostPort(name, strconv.Itoa(int(port))))
	}
	return hosts
}

// ConnContext implements server.Transport.
func (t *Tailnet) ConnContext(ctx context.Context, conn net.Conn) context.Context {
	return interceptor.TailnetConnContext(ctx, conn)
}

// Guard implements server.Transport.
func (t *Tailnet) Guard(next http.Handler) http.Handler {
	return guard(func() []string { return t.hosts }, t.cfg.CORSOrigins, next)
}

// Close implements server.Transport.
func (t *Tailnet) Close() error {
	if err := t.ts.Close(); err != nil {
		return fmt.Errorf("transport: close tailnet: %w", err)
	}
	return nil
}

// WhoIs implements interceptor.WhoIs over tsnet's local client.
func (t *Tailnet) WhoIs(ctx context.Context, remoteAddr string) (string, error) {
	if t.lc == nil {
		return "", errors.New("transport: tailnet is not up")
	}
	res, err := t.lc.WhoIs(ctx, remoteAddr)
	if err != nil {
		return "", err
	}
	if res == nil || res.Node == nil {
		return "", errors.New("transport: WhoIs returned no node")
	}
	return string(res.Node.StableID), nil
}

// Resolver is the identity resolver for callers on this tailnet.
func (t *Tailnet) Resolver() interceptor.TailscaleResolver {
	return interceptor.TailscaleResolver{WhoIs: t}
}
