package transport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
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
	// Tags are the ACL tags the node advertises, such as tag:service. An
	// OAuth client secret enrols only a tagged node.
	Tags []string
	// StateDir is where tsnet keeps the node's state between runs.
	StateDir string
	// ControlURL is the coordination server, Tailscale's own when empty,
	// which is the only one serve uses; specs run their own.
	ControlURL string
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
	// self is the node's own address and stable ID, once it is up.
	self   netip.Addr
	selfID string
}

// NewTailnet prepares the node; it joins in Listen.
func NewTailnet(cfg TailnetConfig) (*Tailnet, error) {
	if cfg.Hostname == "" {
		return nil, errors.New("transport: tailnet hostname is required")
	}
	for _, tag := range cfg.Tags {
		if !validTag(tag) {
			return nil, fmt.Errorf("transport: tailnet tag %q is not tag: followed by letters, digits, and hyphens", tag)
		}
	}
	if strings.HasPrefix(cfg.AuthKey, oauthSecretPrefix) && len(cfg.Tags) == 0 {
		return nil, errors.New("transport: TS_AUTHKEY is an OAuth client secret, which enrols only a tagged node; name the node's tags with --tailnet-tag or HORIZON_TAILNET_TAGS")
	}
	if cfg.Port == 0 {
		cfg.Port = 80
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	log := cfg.Logger.With("transport", "tailnet")
	return &Tailnet{cfg: cfg, log: log, ts: &tsnet.Server{
		Hostname:      cfg.Hostname,
		AuthKey:       cfg.AuthKey,
		AdvertiseTags: cfg.Tags,
		Dir:           cfg.StateDir,
		ControlURL:    cfg.ControlURL,
		Logf:          func(format string, args ...any) { log.Debug(fmt.Sprintf(format, args...)) },
		UserLogf:      func(format string, args ...any) { log.Info(fmt.Sprintf(format, args...)) },
	}}, nil
}

// oauthSecretPrefix starts a Tailscale OAuth client secret, which tsnet
// exchanges for an auth key only when the node advertises tags.
const oauthSecretPrefix = "tskey-client-"

// validTag reports whether tag is an ACL tag as Tailscale spells one.
func validTag(tag string) bool {
	name, ok := strings.CutPrefix(tag, "tag:")
	if !ok || name == "" || !isAlpha(name[0]) {
		return false
	}
	for _, r := range name {
		if !isAlpha(byte(r)) && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}

func isAlpha(b byte) bool { return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') }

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
	if len(status.TailscaleIPs) > 0 {
		t.self = status.TailscaleIPs[0]
	}
	if status.Self != nil {
		t.selfID = string(status.Self.ID)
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

// Probe is what a caller on the tailnet would see: the node dials its own
// address on the tailnet, asks the health check as a browser would, by the
// node's name, and resolves the connection's peer through WhoIs, which must
// name the node itself. It passes only when a caller could reach the
// service there and be identified.
func (t *Tailnet) Probe(ctx context.Context, path string) error {
	if !t.self.IsValid() || t.lc == nil {
		return errors.New("transport: tailnet is not up")
	}
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return t.ts.Dial(ctx, network, netip.AddrPortFrom(t.self, t.cfg.Port).String())
		},
		DisableKeepAlives: true,
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+t.hosts[0]+path, nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("transport: reach the service over the tailnet: %w", err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("transport: the health check over the tailnet answered %s", res.Status)
	}
	id, err := t.WhoIs(ctx, netip.AddrPortFrom(t.self, 1).String())
	if err != nil {
		return fmt.Errorf("transport: identify a caller over the tailnet: %w", err)
	}
	if id != t.selfID {
		return fmt.Errorf("transport: WhoIs named %s for this node's own address, not %s", id, t.selfID)
	}
	return nil
}

// Healthy reports whether the node is still on the tailnet: its backend
// running, as it must be for any caller to reach it.
func (t *Tailnet) Healthy(ctx context.Context) error {
	if t.lc == nil {
		return errors.New("transport: tailnet is not up")
	}
	st, err := t.lc.StatusWithoutPeers(ctx)
	if err != nil {
		return fmt.Errorf("transport: tailnet status: %w", err)
	}
	if st.BackendState != "Running" {
		return fmt.Errorf("transport: tailnet backend is %s", st.BackendState)
	}
	return nil
}

// Names are the names the node answers to on the tailnet, once it is up.
func (t *Tailnet) Names() []string {
	var names []string
	for _, h := range t.hosts {
		if !strings.Contains(h, ":") {
			names = append(names, h)
		}
	}
	if len(names) == 0 {
		return t.hosts
	}
	return names
}
