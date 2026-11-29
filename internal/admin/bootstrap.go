package admin

import (
	"context"
	"errors"
	"fmt"

	"github.com/steading-ai/horizon/internal/store"
	"github.com/steading-ai/horizon/internal/ulid"
)

// Mapping says which transport identity to map to which principal.
type Mapping struct {
	// Scheme is unix or tailscale.
	Scheme string
	// Value is the decimal uid for unix, or the node's stable ID for
	// tailscale.
	Value string
	// Kind is the principal's kind, user by default.
	Kind string
	// DisplayName is how the principal is shown.
	DisplayName string
}

// Bootstrapped is what [Bootstrap] did.
type Bootstrapped struct {
	PrincipalID string `json:"principal_id"`
	Kind        string `json:"kind"`
	DisplayName string `json:"display_name"`
	Scheme      string `json:"scheme"`
	Value       string `json:"value"`
	// Created is false when the identity was already mapped, in which case
	// nothing changed.
	Created bool `json:"created"`
}

// Bootstrap maps a transport identity to a new principal, which is how an
// operator lets a uid or a tailnet node call the service. Mapping is an
// operator act on the database, never an RPC
// (docs/adrs/003-identity-and-local-trust.md). Mapping an identity that is
// already mapped changes nothing and reports the existing principal.
func Bootstrap(ctx context.Context, databaseURL string, m Mapping) (Bootstrapped, error) {
	if m.Scheme != "unix" && m.Scheme != "tailscale" {
		return Bootstrapped{}, fmt.Errorf("admin: identity scheme %q is not unix or tailscale", m.Scheme)
	}
	if m.Value == "" {
		return Bootstrapped{}, errors.New("admin: identity value is required")
	}
	if m.Kind == "" {
		m.Kind = "user"
	}
	if m.DisplayName == "" {
		return Bootstrapped{}, errors.New("admin: a display name is required")
	}
	s, err := OpenServable(ctx, databaseURL)
	if err != nil {
		return Bootstrapped{}, err
	}
	defer s.Close()

	var out Bootstrapped
	err = s.WithTx(ctx, func(ctx context.Context, tx store.Tx) error {
		existing, err := tx.GetPrincipalByIdentity(ctx, store.GetPrincipalByIdentityParams{Scheme: m.Scheme, Value: m.Value})
		switch {
		case err == nil:
			out = Bootstrapped{PrincipalID: existing.ID, Kind: existing.Kind, DisplayName: existing.DisplayName, Scheme: m.Scheme, Value: m.Value}
			return nil
		case !errors.Is(err, store.ErrNoRows):
			return err
		}
		p, err := tx.CreatePrincipal(ctx, store.CreatePrincipalParams{ID: ulid.New(), Kind: m.Kind, DisplayName: m.DisplayName})
		if err != nil {
			return err
		}
		if _, err := tx.AddIdentity(ctx, store.AddIdentityParams{Scheme: m.Scheme, Value: m.Value, PrincipalID: p.ID}); err != nil {
			return err
		}
		out = Bootstrapped{PrincipalID: p.ID, Kind: p.Kind, DisplayName: p.DisplayName, Scheme: m.Scheme, Value: m.Value, Created: true}
		return nil
	})
	return out, err
}
