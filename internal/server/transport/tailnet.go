package transport

import (
	"context"
	"crypto/tls"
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
	// WireGuardPort is the UDP port the node's WireGuard listens on, on the
	// host's network. Zero picks a free port at every start; a fixed one is
	// what a router can forward, so peers behind a NAT that defeats hole
	// punching reach the node directly instead of through a relay.
	WireGuardPort uint16
	// ControlURL is the coordination server, Tailscale's own when empty,
	// which is the only one serve uses; specs run their own.
	ControlURL string
	// CORSOrigins are browser origins let through besides the node's own.
	CORSOrigins []string
	// Logger receives tsnet's log.
	Logger *slog.Logger
}

// HTTPSPort is where the node serves, over TLS with the tailnet's
// certificate for its name.
const HTTPSPort = 443

// HTTPPort is where the node redirects a plain request to HTTPSPort.
const HTTPPort = 80

// Tailnet joins the tailnet as its own node and serves there over TLS, at
// the name the tailnet's certificate is for. A caller is identified by
// WhoIs, and Host and Origin must name the node at that name.
type Tailnet struct {
	cfg TailnetConfig
	log *slog.Logger
	ts  *tsnet.Server
	lc  *local.Client
	// dns is the node's name in its certificate, once it is up.
	dns string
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
		Port:          cfg.WireGuardPort,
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

// Listen implements server.Transport: it joins the tailnet, then listens
// on HTTPSPort over TLS. A tailnet that gives the node no certificate, with
// MagicDNS or HTTPS certificates turned off, is refused here, since no
// caller could then reach the node by a name its certificate is for.
// tsnet fetches the certificate itself on the first handshake, not here.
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
	var self string
	if status.Self != nil {
		self = strings.TrimSuffix(status.Self.DNSName, ".")
	}
	t.dns = certificateName(self, status.CertDomains)
	if status.CurrentTailnet == nil || !status.CurrentTailnet.MagicDNSEnabled || t.dns == "" {
		return nil, errors.Join(errors.New("transport: the tailnet gives this node no HTTPS certificate; turn on MagicDNS and HTTPS certificates in the tailnet's DNS settings (https://tailscale.com/kb/1153/enabling-https)"), t.ts.Close())
	}
	l, err := t.ts.ListenTLS("tcp", fmt.Sprintf(":%d", HTTPSPort))
	if err != nil {
		return nil, errors.Join(fmt.Errorf("transport: listen on tailnet port %d: %w", HTTPSPort, err), t.ts.Close())
	}
	if len(status.TailscaleIPs) > 0 {
		t.self = status.TailscaleIPs[0]
	}
	if status.Self != nil {
		t.selfID = string(status.Self.ID)
	}
	t.log.Info("joined tailnet", "hostname", t.cfg.Hostname, "url", t.URL())
	return l, nil
}

// certificateName is the name the tailnet issues the node's certificate
// for: its own MagicDNS name when that is one of domains, and otherwise
// the first of them.
func certificateName(self string, domains []string) string {
	for _, d := range domains {
		if strings.EqualFold(d, self) {
			return d
		}
	}
	if len(domains) > 0 {
		return domains[0]
	}
	return ""
}

// hosts are the Host values a request to the node may carry: its name,
// with or without HTTPSPort.
func (t *Tailnet) hosts() []string {
	if t.dns == "" {
		return nil
	}
	return []string{t.dns, net.JoinHostPort(t.dns, strconv.Itoa(HTTPSPort))}
}

// origins are the node's own origins, as a browser at its name sends them.
func (t *Tailnet) origins() []string {
	var origins []string
	for _, h := range t.hosts() {
		origins = append(origins, "https://"+h)
	}
	return origins
}

// ConnContext implements server.Transport.
func (t *Tailnet) ConnContext(ctx context.Context, conn net.Conn) context.Context {
	return interceptor.TailnetConnContext(ctx, conn)
}

// Guard implements server.Transport.
func (t *Tailnet) Guard(next http.Handler) http.Handler {
	return guard(t.hosts, func(string) []string { return t.origins() }, t.cfg.CORSOrigins, next)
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

// Certificate fetches the node's certificate, issuing it if the tailnet
// has none for the node yet, which can take a while the first time.
func (t *Tailnet) Certificate(ctx context.Context) error {
	if t.lc == nil || t.dns == "" {
		return errors.New("transport: tailnet is not up")
	}
	if _, _, err := t.lc.CertPair(ctx, t.dns); err != nil {
		return fmt.Errorf("transport: certificate for %s: %w", t.dns, err)
	}
	return nil
}

// Probe is what a caller on the tailnet would see: the node dials its own
// address on the tailnet, verifies the certificate it is served for its
// name, asks the health check as a browser would, by that name, and
// resolves the connection's peer through WhoIs, which must name the node
// itself. It passes only when a caller could reach the service there over
// TLS and be identified.
func (t *Tailnet) Probe(ctx context.Context, path string) error {
	if !t.self.IsValid() || t.lc == nil {
		return errors.New("transport: tailnet is not up")
	}
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return t.ts.Dial(ctx, network, netip.AddrPortFrom(t.self, HTTPSPort).String())
		},
		TLSClientConfig:   &tls.Config{ServerName: t.dns, MinVersion: tls.VersionTLS12},
		DisableKeepAlives: true,
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.URL()+path, nil)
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

// URL is the node's base URL on the tailnet, once it is up.
func (t *Tailnet) URL() string {
	if t.dns == "" {
		return ""
	}
	return "https://" + t.dns
}

// Redirect is the node's plain HTTP listener on HTTPPort, which sends
// every request to the same path at URL. List it after t, which must be up
// first.
func (t *Tailnet) Redirect() *TailnetRedirect { return &TailnetRedirect{parent: t} }

// TailnetRedirect answers plain HTTP on the node with a redirect to its
// TLS listener, and serves nothing else there.
type TailnetRedirect struct{ parent *Tailnet }

// Name implements server.Transport.
func (r *TailnetRedirect) Name() string { return "tailnet redirect" }

// Listen implements server.Transport on the node its parent joined.
func (r *TailnetRedirect) Listen() (net.Listener, error) {
	if r.parent.dns == "" {
		return nil, errors.New("transport: the tailnet redirect needs the tailnet listener up first")
	}
	l, err := r.parent.ts.Listen("tcp", fmt.Sprintf(":%d", HTTPPort))
	if err != nil {
		return nil, fmt.Errorf("transport: listen on tailnet port %d: %w", HTTPPort, err)
	}
	return l, nil
}

// ConnContext implements server.Transport: no request here is served, so
// none needs its caller.
func (r *TailnetRedirect) ConnContext(ctx context.Context, _ net.Conn) context.Context { return ctx }

// Guard implements server.Transport by never passing a request on: each is
// answered with a permanent redirect to the node's own URL, whatever Host
// it carried, so the redirect cannot be pointed anywhere else.
func (r *TailnetRedirect) Guard(http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if !strings.HasPrefix(req.URL.RequestURI(), "/") {
			http.Error(w, "horizon: plain HTTP is redirected to "+r.parent.URL(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, req, r.parent.URL()+req.URL.RequestURI(), http.StatusPermanentRedirect)
	})
}

// Close implements server.Transport; the node is its parent's to close.
func (r *TailnetRedirect) Close() error { return nil }
