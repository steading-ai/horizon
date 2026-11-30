// Package client is the Connect client behind the horizon CLI and horizon
// mcp: one client over a transport chosen by configuration, the unix socket
// by default or an address. Which transport a call uses is a setting, never
// a code path, so the CLI and the MCP server reach the service through
// identical code, and neither opens the database (docs/architecture.md §2).
package client

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/gen/horizon/v1/horizonv1connect"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/config"
	"github.com/steading-ai/horizon/internal/server/interceptor"
)

// socketBaseURL is the base URL of calls over the unix socket, whose host
// the server's socket listener does not check.
const socketBaseURL = "http://horizon"

// Client reaches one horizon service.
type Client struct {
	// Service is the generated client.
	Service horizonv1connect.HorizonServiceClient

	rpc    *connect.Client
	http   *http.Client
	base   string
	target string
}

// Identity is what a client asserts about itself in every request, which
// the server records as "via" and never uses for authorization.
type Identity struct {
	Kind  horizonv1.ClientKind
	Label string
}

// New returns a client for the service the settings name: Address when set,
// and the unix socket otherwise.
func New(s config.Settings, id Identity) (*Client, error) {
	base, target, transport, err := roundTripper(s)
	if err != nil {
		return nil, err
	}
	httpClient := &http.Client{Transport: asserting{next: transport, id: id}}
	// Calls travel as binary protobuf, which keeps any field this client
	// does not know rather than refusing it; output is rendered with the
	// codec afterwards.
	rpc := connect.NewClient(connecthttp.NewTransport(httpClient, base))
	return &Client{
		Service: horizonv1connect.NewHorizonServiceClient(rpc),
		rpc:     rpc,
		http:    httpClient,
		base:    base,
		target:  target,
	}, nil
}

// Target is where the client connects: the socket path or the address.
func (c *Client) Target() string { return c.target }

// Call calls method with req, decoding into res. It is how a client built
// from descriptors, such as the CLI's derived commands, calls a procedure
// it knows only by its descriptor.
func (c *Client) Call(ctx context.Context, method protoreflect.MethodDescriptor, req, res proto.Message) error {
	spec := connect.Spec{
		StreamType: connect.StreamTypeUnary,
		Schema:     method,
		Procedure:  "/" + string(method.Parent().FullName()) + "/" + string(method.Name()),
	}
	if opts, ok := method.Options().(*descriptorpb.MethodOptions); ok && opts.GetIdempotencyLevel() == descriptorpb.MethodOptions_NO_SIDE_EFFECTS {
		spec.IdempotencyLevel = connect.IdempotencyNoSideEffects
	}
	return c.rpc.CallUnary(ctx, spec, req, res)
}

// Health fetches the service's health check, as GET /healthz answers it.
func (c *Client) Health(ctx context.Context) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/healthz", nil)
	if err != nil {
		return nil, err
	}
	return c.http.Do(req)
}

func roundTripper(s config.Settings) (base, target string, rt http.RoundTripper, err error) {
	if s.Address != "" {
		u, err := url.Parse(s.Address)
		if err != nil {
			return "", "", nil, fmt.Errorf("client: address %q: %w", s.Address, err)
		}
		if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return "", "", nil, fmt.Errorf("client: address %q must be an http or https URL", s.Address)
		}
		base := strings.TrimSuffix(u.String(), "/")
		return base, base, http.DefaultTransport.(*http.Transport).Clone(), nil
	}
	socket := s.Socket
	if socket == "" || s.SocketDefaulted {
		socket = config.ClientSocketPath()
	}
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		conn, err := d.DialContext(ctx, "unix", socket)
		if err != nil {
			return nil, &UnreachableError{Target: socket, Err: errors.Unwrap(err)}
		}
		return conn, nil
	}
	return socketBaseURL, socket, &http.Transport{DialContext: dial}, nil
}

// UnreachableError is the failure to connect to the service at all.
type UnreachableError struct {
	Target string
	Err    error
}

func (e *UnreachableError) Error() string {
	return fmt.Sprintf("horizon is not reachable at %s (is horizon serve running?): %v", e.Target, e.Err)
}

func (e *UnreachableError) Unwrap() error { return e.Err }

// asserting sets the client headers on every request.
type asserting struct {
	next http.RoundTripper
	id   Identity
}

func (a asserting) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if a.id.Kind != horizonv1.ClientKind_CLIENT_KIND_UNSPECIFIED {
		r.Header.Set(interceptor.HeaderClientKind, codec.EnumName(a.id.Kind))
	}
	if a.id.Label != "" {
		r.Header.Set(interceptor.HeaderClientLabel, a.id.Label)
	}
	return a.next.RoundTrip(r)
}
