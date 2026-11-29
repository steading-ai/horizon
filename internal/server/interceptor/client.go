package interceptor

import (
	"context"
	"strings"
	"unicode"

	"connectrpc.com/connect/v2"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
)

// The request headers in which a client names itself. horizon records what
// they assert on each ChangeSet as "via", and never uses it for
// authorization (docs/adrs/003-identity-and-local-trust.md).
const (
	HeaderClientKind  = "Horizon-Client-Kind"
	HeaderClientLabel = "Horizon-Client-Label"
)

// maxClientLabel bounds the asserted label, in characters. It is shown,
// never trusted.
const maxClientLabel = 120

// cleanLabel makes an asserted label safe to store and show: valid UTF-8,
// no control characters, and at most maxClientLabel characters.
func cleanLabel(label string) string {
	label = strings.ToValidUTF8(label, "")
	var b strings.Builder
	n := 0
	for _, r := range label {
		if n == maxClientLabel {
			break
		}
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

type clientKey struct{}

// ClientFromContext returns what the request asserted about its client. An
// unnamed or unrecognised kind is unspecified.
func ClientFromContext(ctx context.Context) *horizonv1.ClientInfo {
	if c, ok := ctx.Value(clientKey{}).(*horizonv1.ClientInfo); ok {
		return c
	}
	return &horizonv1.ClientInfo{}
}

// WithClient returns a context carrying asserted client info, as the
// interceptor attaches it; specs use it to stand in for a header.
func WithClient(ctx context.Context, client *horizonv1.ClientInfo) context.Context {
	return context.WithValue(ctx, clientKey{}, client)
}

// NewClient returns the interceptor that reads the asserted client headers
// into the request context.
func NewClient() connect.ServerInterceptor {
	kinds := horizonv1.ClientKind(0).Descriptor()
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			info := &horizonv1.ClientInfo{}
			if call, ok := connect.CallInfoForServerContext(ctx); ok {
				h := call.RequestHeader()
				if v, ok := codec.Value(kinds, h.Get(HeaderClientKind)); ok {
					info.Kind = horizonv1.ClientKind(v.Number())
				}
				info.Label = cleanLabel(h.Get(HeaderClientLabel))
			}
			if r := RecordFromContext(ctx); r != nil && info.Kind != 0 {
				r.Client = codec.EnumName(info.Kind)
			}
			return next(WithClient(ctx, info), spec, stream)
		}
	}
}
