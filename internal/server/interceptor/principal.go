// Package interceptor holds what sits between the transports and the
// handlers: identifying the caller, recording what the caller asserts about
// its client, and logging each call.
//
// A [Resolver] per transport turns the connection into an [Identity]; a
// [Lookup] turns that identity into the [Principal] it belongs to; both land
// in the request context. Handlers read them with [PrincipalFromContext] and
// [IdentityFromContext] and never learn which transport the request arrived
// over. The authenticated writer comes only from here, never from a request
// body (docs/adrs/003-identity-and-local-trust.md).
package interceptor

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
)

// Kind is what sort of actor a principal is. The values match the
// principals.kind column and Principal.kind in the domain model.
type Kind string

// The three kinds of principal.
const (
	KindUser    Kind = "user"
	KindAgent   Kind = "agent"
	KindService Kind = "service"
)

// Principal is the authenticated writer every ChangeSet records.
type Principal struct {
	// ID is the principal's ULID.
	ID string
	// Kind is a user, an agent, or a service.
	Kind Kind
	// DisplayName is how the principal is shown.
	DisplayName string
}

// Identity is how a transport recognised the caller: one row of
// identities, keyed by scheme and value. Several identities may reach one
// principal.
type Identity struct {
	// Scheme names the transport, such as [SchemeUnix]. It is what a
	// ChangeSet records as identity_scheme.
	Scheme string
	// Value is the transport's name for the caller, in the scheme's own
	// terms.
	Value string
}

func (id Identity) String() string {
	return id.Scheme + ":" + id.Value
}

// Peer is the network address a request arrived from, as the transport
// reports it. A resolver that identifies the caller by its connection,
// such as the unix socket's, reads the connection from the context instead.
type Peer struct {
	Addr string
}

// Resolver identifies the caller of one request from its transport. One
// exists per transport, and the principal interceptor tries them in order.
type Resolver interface {
	// Scheme is the identity scheme this resolver produces.
	Scheme() string
	// Resolve returns the caller's identity. It returns [ErrNoIdentity]
	// when the request did not arrive over this resolver's transport, so
	// the next resolver is tried; any other error fails the request.
	Resolve(ctx context.Context, peer Peer, header http.Header) (Identity, error)
}

// ErrNoIdentity is returned by a Resolver whose transport carries nothing it
// recognises for this request.
var ErrNoIdentity = errors.New("interceptor: no identity on this transport")

// Lookup maps an identity to its principal. The domain provides one over
// the identities table; [StaticLookup] is one for specs and fixtures.
type Lookup interface {
	// LookupIdentity returns the principal holding id, or an
	// [*UnmappedIdentityError] when no principal does.
	LookupIdentity(ctx context.Context, id Identity) (Principal, error)
}

// UnmappedIdentityError is the typed failure for an identity the transport
// resolved but no principal holds. The interceptor reports it to the caller
// as Unauthenticated.
type UnmappedIdentityError struct {
	Identity Identity
}

func (e *UnmappedIdentityError) Error() string {
	return fmt.Sprintf("identity %s maps to no principal; an operator maps it with `horizon admin bootstrap`", e.Identity)
}

// StaticLookup is a Lookup over a fixed table.
type StaticLookup map[Identity]Principal

// LookupIdentity implements [Lookup].
func (s StaticLookup) LookupIdentity(_ context.Context, id Identity) (Principal, error) {
	p, ok := s[id]
	if !ok {
		return Principal{}, &UnmappedIdentityError{Identity: id}
	}
	return p, nil
}

// caller is what the interceptor places in the request context.
type caller struct {
	principal Principal
	identity  Identity
}

type callerKey struct{}

// WithCaller returns a context attributing requests to principal, reached
// through identity. The interceptor calls it; handler specs call it to stand
// in for a transport.
func WithCaller(ctx context.Context, principal Principal, identity Identity) context.Context {
	return context.WithValue(ctx, callerKey{}, caller{principal: principal, identity: identity})
}

// PrincipalFromContext returns the resolved principal of the request, and
// false when the request was not attributed. A handler behind the principal
// interceptor always finds one.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	c, ok := ctx.Value(callerKey{}).(caller)
	return c.principal, ok
}

// IdentityFromContext returns the identity the principal was resolved
// through. Its Scheme is what a ChangeSet records as identity_scheme.
func IdentityFromContext(ctx context.Context) (Identity, bool) {
	c, ok := ctx.Value(callerKey{}).(caller)
	return c.identity, ok
}

// Authenticator shares transport identity resolution between Connect and HTTP.
// It never accepts an identity from a request's application metadata.
type Authenticator struct {
	lookup    Lookup
	resolvers []Resolver
}

// NewAuthenticator uses the same ordered resolvers and principal lookup as Connect.
func NewAuthenticator(lookup Lookup, resolvers ...Resolver) *Authenticator {
	return &Authenticator{lookup: lookup, resolvers: resolvers}
}

// NewPrincipal returns the interceptor that attributes every request to a
// principal. Resolvers are consulted in order; the first that recognises the
// transport decides the identity. A request no resolver recognises, or whose
// identity no principal holds, fails with [connect.CodeUnauthenticated]
// before reaching a handler.
func NewPrincipal(lookup Lookup, resolvers ...Resolver) connect.ServerInterceptor {
	auth := NewAuthenticator(lookup, resolvers...)
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			info, ok := connect.CallInfoForServerContext(ctx)
			if !ok {
				return connect.NewError(connect.CodeInternal, "interceptor: no call info for "+spec.Procedure)
			}
			ctx, err := auth.Authenticate(ctx, Peer{Addr: info.PeerAddr}, httpHeader(info.RequestHeader()))
			if err != nil {
				return err
			}
			if r := RecordFromContext(ctx); r != nil {
				p, _ := PrincipalFromContext(ctx)
				r.Principal = p.ID
			}
			return next(ctx, spec, stream)
		}
	}
}

// httpHeader copies a Connect request header into the form a [Resolver]
// reads, the same one an HTTP request carries.
func httpHeader(h *connect.Header) http.Header {
	out := make(http.Header, h.Len())
	for key, values := range h.All() {
		out[key] = slices.Clone(values)
	}
	return out
}

// Authenticate runs the resolvers and lookup and returns the attributed context.
// Existing caller attribution is not trusted: Connect rechecks the transport.
func (p *Authenticator) Authenticate(ctx context.Context, peer Peer, header http.Header) (context.Context, error) {
	for _, r := range p.resolvers {
		id, err := r.Resolve(ctx, peer, header)
		if errors.Is(err, ErrNoIdentity) {
			continue
		}
		if err != nil {
			// What the transport could not establish is the caller's to
			// know; how it failed, such as the tailnet's local API error,
			// stays in the error's cause.
			err = fmt.Errorf("%s: %w", r.Scheme(), err)
			return nil, unauthenticated("the " + r.Scheme() + " transport could not identify this connection").WithCause(err)
		}
		principal, err := p.lookup.LookupIdentity(ctx, id)
		if err != nil {
			var unmapped *UnmappedIdentityError
			if errors.As(err, &unmapped) {
				return nil, unauthenticated(err.Error()).WithCause(err)
			}
			// The cause can name the database; the caller learns only that
			// the lookup failed, and the log line records why.
			err = fmt.Errorf("interceptor: look up %s: %w", id, err)
			return nil, connect.NewError(connect.CodeInternal, "internal error").WithCause(err)
		}
		return WithCaller(ctx, principal, id), nil
	}
	return nil, unauthenticated("no transport identity: reach the service over its unix socket, a trusted loopback listener, or the tailnet")
}

// unauthenticated is the Connect error for a caller the transport could not
// map to a principal, carrying the ErrorDetail every horizon error does.
func unauthenticated(message string) *connect.Error {
	e := connect.NewError(connect.CodeUnauthenticated, message)
	if d, err := connectproto.NewErrorDetail(&horizonv1.ErrorDetail{Reason: horizonv1.ErrorReason_ERROR_REASON_UNAUTHENTICATED}); err == nil {
		return e.WithDetail(d)
	}
	return e
}
