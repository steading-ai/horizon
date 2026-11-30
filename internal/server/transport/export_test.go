package transport

import (
	"context"
	"net/netip"
)

// Guard is the request guard every HTTP transport puts in front of the
// handlers, for specs about CORS, which only the tailnet admits.
var Guard = guard

// NodeTags are the ACL tags the tailnet has for the node itself.
func NodeTags(ctx context.Context, t *Tailnet) ([]string, error) {
	res, err := t.lc.WhoIs(ctx, netip.AddrPortFrom(t.self, 1).String())
	if err != nil {
		return nil, err
	}
	return res.Node.Tags, nil
}
