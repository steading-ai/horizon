// Package transport holds the ways into the server besides its unix
// socket: a loopback HTTP listener for the local browser, and the tailnet
// for remote callers (docs/adrs/003-identity-and-local-trust.md).
package transport

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/steading-ai/horizon/internal/server/interceptor"
)

// Loopback is an HTTP listener on a loopback address, for the web UI and
// the browser's API calls. Its callers have no identity unless it is
// trusted, in which case every request acts as the principal mapped to the
// server process's own uid. It binds loopback addresses only, whether or
// not it is trusted, and validates Host and Origin on every request, which
// defeats DNS rebinding and cross-site requests.
type Loopback struct {
	address string
	trusted bool
	ln      net.Listener
	hosts   []string
}

// NewLoopback prepares a listener on address, a host and port whose host is
// a loopback IP or localhost. It admits no other origin than its own: a
// site let through to a trusted listener would act as the server's uid, so
// CORS origins apply to the tailnet only.
func NewLoopback(address string, trusted bool) (*Loopback, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("transport: HTTP address %q: %w", address, err)
	}
	if !isLoopback(host) {
		reason := "the HTTP listener binds loopback addresses only"
		if trusted {
			reason = "trust cannot be enabled on a non-loopback address"
		}
		return nil, fmt.Errorf("transport: HTTP address %q: %s; reach horizon remotely over the tailnet", address, reason)
	}
	return &Loopback{address: address, trusted: trusted}, nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Name implements server.Transport.
func (l *Loopback) Name() string {
	if l.trusted {
		return "loopback (trusted)"
	}
	return "loopback"
}

// Listen implements server.Transport. A port of 0 binds a free one, which
// the Host check then expects.
func (l *Loopback) Listen() (net.Listener, error) {
	ln, err := net.Listen("tcp", l.address)
	if err != nil {
		return nil, fmt.Errorf("transport: listen on %s: %w", l.address, err)
	}
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	l.ln = ln
	host, _, _ := net.SplitHostPort(l.address)
	l.hosts = []string{
		net.JoinHostPort("127.0.0.1", port),
		net.JoinHostPort("localhost", port),
		net.JoinHostPort("::1", port),
	}
	if host != "" && !slices.Contains([]string{"127.0.0.1", "localhost", "::1"}, host) {
		l.hosts = append(l.hosts, net.JoinHostPort(host, port))
	}
	return ln, nil
}

// Addr is the bound address, once listening.
func (l *Loopback) Addr() net.Addr {
	if l.ln == nil {
		return nil
	}
	return l.ln.Addr()
}

// ConnContext implements server.Transport.
func (l *Loopback) ConnContext(ctx context.Context, conn net.Conn) context.Context {
	if l.trusted {
		return interceptor.LoopbackConnContext(ctx, conn)
	}
	return ctx
}

// Guard implements server.Transport.
func (l *Loopback) Guard(next http.Handler) http.Handler {
	return guard(func() []string { return l.hosts }, func(host string) []string { return []string{"http://" + host} }, nil, next)
}

// Close implements server.Transport; the listener is closed by the server.
func (l *Loopback) Close() error { return nil }

// ValidateCORSOrigins refuses an origin that could never match a browser's
// Origin header: one that is not exactly scheme://host[:port], lower case.
func ValidateCORSOrigins(origins []string) error {
	for _, origin := range origins {
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil ||
			u.Path != "" || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(u.Host, "*") ||
			!validPort(u.Port()) || origin != strings.ToLower(origin) {
			return fmt.Errorf("transport: CORS origin %q is not a lower-case http or https origin with no path", origin)
		}
	}
	return nil
}

// validPort reports whether an origin's port, if it has one, is a TCP port.
func validPort(port string) bool {
	if port == "" {
		return true
	}
	n, err := strconv.Atoi(port)
	return err == nil && n > 0 && n < 65536
}

// guard refuses a request whose Host is not one the listener serves; one
// whose Origin is present and neither one of the origins a browser would
// send to the listener at that Host nor a configured CORS origin; and a cross-site request a browser sent without an Origin,
// such as an embedded image's GET. A configured origin's requests are
// answered with CORS headers, preflight included. Every response forbids
// framing and content sniffing, so no other site can frame the UI.
func guard(hosts func() []string, origins func(host string) []string, cors []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		if !slices.Contains(hosts(), r.Host) {
			http.Error(w, "horizon: unexpected Host "+strconv.Quote(r.Host), http.StatusMisdirectedRequest)
			return
		}
		origin := r.Header.Get("Origin")
		switch {
		case origin == "" && !slices.Contains([]string{"", "same-origin", "none"}, r.Header.Get("Sec-Fetch-Site")):
			// A browser request from another site, or another port of this
			// host, that carried no Origin, such as an embedded image's GET.
			http.Error(w, "horizon: cross-site request refused", http.StatusForbidden)
			return
		case origin == "":
		case slices.Contains(origins(r.Host), origin):
		case slices.Contains(cors, origin):
			h.Set("Access-Control-Allow-Origin", origin)
			h.Add("Vary", "Origin")
			h.Set("Access-Control-Expose-Headers", "Grpc-Status, Grpc-Message, Grpc-Status-Details-Bin, Connect-Protocol-Version")
			if r.Method == http.MethodOptions {
				h.Set("Access-Control-Allow-Methods", "GET, POST")
				h.Set("Access-Control-Allow-Headers", "Content-Type, Connect-Protocol-Version, Connect-Timeout-Ms, "+interceptor.HeaderClientKind+", "+interceptor.HeaderClientLabel)
				h.Set("Access-Control-Max-Age", "600")
				w.WriteHeader(http.StatusNoContent)
				return
			}
		default:
			http.Error(w, "horizon: cross-origin request from "+strconv.Quote(origin)+" refused", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
