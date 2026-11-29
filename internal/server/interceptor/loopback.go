package interceptor

import (
	"context"
	"net"
	"net/http"
	"strconv"
)

// SchemeLoopback is the identity scheme of callers on a trusted loopback
// HTTP listener. Such a caller acts as the principal mapped to the server
// process's own uid (docs/adrs/003-identity-and-local-trust.md), so its
// identity is looked up as that uid's unix identity, and the ChangeSet
// records that it came over loopback.
const SchemeLoopback = "loopback"

type loopbackKey struct{}

// LoopbackConnContext is the http.Server ConnContext of a trusted loopback
// listener: it marks every connection so [LoopbackResolver] recognises it.
// An untrusted loopback listener does not use it, so its callers have no
// identity and are refused.
func LoopbackConnContext(ctx context.Context, _ net.Conn) context.Context {
	return context.WithValue(ctx, loopbackKey{}, true)
}

// LoopbackResolver identifies a caller on a trusted loopback listener as
// the server process's own uid.
type LoopbackResolver struct {
	// UID is the server process's uid.
	UID int
}

// Scheme implements [Resolver].
func (LoopbackResolver) Scheme() string { return SchemeLoopback }

// Resolve implements [Resolver].
func (r LoopbackResolver) Resolve(ctx context.Context, _ Peer, _ http.Header) (Identity, error) {
	if trusted, _ := ctx.Value(loopbackKey{}).(bool); !trusted {
		return Identity{}, ErrNoIdentity
	}
	return Identity{Scheme: SchemeLoopback, Value: strconv.Itoa(r.UID)}, nil
}
