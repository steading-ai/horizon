package domain

import horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"

// Caller is who makes a request, as the transport established it, and what
// the request asserted about its client. The writer comes only from the
// transport; the client is recorded as "via" and never trusted
// (docs/adrs/003-identity-and-local-trust.md).
type Caller struct {
	// PrincipalID is the authenticated writer.
	PrincipalID string
	// IdentityScheme is how the transport identified it: unix, loopback,
	// or tailscale.
	IdentityScheme string
	// Client is what the request asserted about its client.
	Client *horizonv1.ClientInfo
}
