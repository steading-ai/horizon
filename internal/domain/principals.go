package domain

import (
	"context"
	"errors"
	"fmt"

	"github.com/steading-ai/horizon/internal/store"
)

// ErrPrincipalNotFound is the failure for an identity no principal holds.
var ErrPrincipalNotFound = errors.New("domain: no principal holds the identity")

// Principal is an authenticated writer.
type Principal struct {
	ID          string
	Kind        string
	DisplayName string
}

// PrincipalByIdentity returns the principal an identity maps to.
func (s *Service) PrincipalByIdentity(ctx context.Context, scheme, value string) (Principal, error) {
	p, err := s.store.Queries().GetPrincipalByIdentity(ctx, store.GetPrincipalByIdentityParams{Scheme: scheme, Value: value})
	if errors.Is(err, store.ErrNoRows) {
		return Principal{}, ErrPrincipalNotFound
	}
	if err != nil {
		return Principal{}, fmt.Errorf("domain: look up principal: %w", err)
	}
	return Principal{ID: p.ID, Kind: p.Kind, DisplayName: p.DisplayName}, nil
}
