package server

import (
	"context"
	"errors"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/gen/horizon/v1/horizonv1connect"
	"github.com/steading-ai/horizon/internal/domain"
	"github.com/steading-ai/horizon/internal/server/interceptor"
)

// Service implements horizon.v1.HorizonService over the domain. Embedding
// the unimplemented handler keeps a procedure added to the contract
// answering Unimplemented until it is built.
type Service struct {
	horizonv1connect.UnimplementedHorizonServiceHandler
	domain *domain.Service
}

// NewService returns the handler over d.
func NewService(d *domain.Service) *Service {
	return &Service{domain: d}
}

// GetCapabilities implements horizonv1connect.HorizonServiceHandler.
func (s *Service) GetCapabilities(ctx context.Context, _ *horizonv1.GetCapabilitiesRequest) (*horizonv1.GetCapabilitiesResponse, error) {
	res, err := s.domain.Capabilities(ctx)
	return res, connectError(err)
}

// IdentityLookup is the [interceptor.Lookup] over the domain's identities.
type IdentityLookup struct {
	domain *domain.Service
}

// NewIdentityLookup returns the lookup the principal interceptor uses.
func NewIdentityLookup(d *domain.Service) *IdentityLookup {
	return &IdentityLookup{domain: d}
}

// LookupIdentity implements [interceptor.Lookup].
func (l *IdentityLookup) LookupIdentity(ctx context.Context, id interceptor.Identity) (interceptor.Principal, error) {
	scheme := id.Scheme
	if scheme == interceptor.SchemeLoopback {
		// A trusted loopback caller acts as the server process's own uid
		// (docs/adrs/003-identity-and-local-trust.md).
		scheme = interceptor.SchemeUnix
	}
	p, err := l.domain.PrincipalByIdentity(ctx, scheme, id.Value)
	if errors.Is(err, domain.ErrPrincipalNotFound) {
		return interceptor.Principal{}, &interceptor.UnmappedIdentityError{Identity: id}
	}
	if err != nil {
		return interceptor.Principal{}, err
	}
	return interceptor.Principal{ID: p.ID, Kind: interceptor.Kind(p.Kind), DisplayName: p.DisplayName}, nil
}
