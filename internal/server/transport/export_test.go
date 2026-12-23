package transport

import (
	"context"
	"net"
	"net/http"
	"net/netip"
)

// TailnetGuard is the guard of a tailnet node whose certificate is for dns,
// admitting cors, for specs of Host and Origin that need no tailnet.
func TailnetGuard(dns string, cors []string, next http.Handler) http.Handler {
	t := &Tailnet{dns: dns, cfg: TailnetConfig{CORSOrigins: cors}}
	return t.Guard(next)
}

// TailnetRedirectFor is the redirect of a tailnet node whose certificate is
// for dns, for specs that need no tailnet.
func TailnetRedirectFor(dns string) http.Handler {
	return (&Tailnet{dns: dns}).Redirect().Guard(nil)
}

// PlainGet is a plain HTTP GET of path at the node's own address on
// HTTPPort, from the node itself, without following a redirect.
func PlainGet(ctx context.Context, t *Tailnet, path string) (*http.Response, error) {
	client := &http.Client{
		Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return t.ts.Dial(ctx, network, netip.AddrPortFrom(t.self, HTTPPort).String())
		}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+t.cfg.Hostname+path, nil)
	if err != nil {
		return nil, err
	}
	return client.Do(req)
}

// NodeTags are the ACL tags the tailnet has for the node itself.
func NodeTags(ctx context.Context, t *Tailnet) ([]string, error) {
	res, err := t.lc.WhoIs(ctx, netip.AddrPortFrom(t.self, 1).String())
	if err != nil {
		return nil, err
	}
	return res.Node.Tags, nil
}

// WireGuardPortOf is the UDP port the node's tsnet server was given.
func WireGuardPortOf(t *Tailnet) uint16 { return t.ts.Port }
