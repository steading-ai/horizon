package domain

import (
	"context"
	"fmt"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
)

// The engineering bounds every read and ChangeSet is held to, advertised
// through GetCapabilities (docs/api.md §3). They are adjustable choices,
// not product goals.
const (
	DefaultPageSize       = 50
	MaxPageSize           = 200
	DefaultTraverseDepth  = 2
	MaxTraverseDepth      = 8
	MaxTraverseNodes      = 500
	MaxTraverseLinks      = 2000
	MaxChangeSetMutations = 100
	MaxExcerptChars       = 1000
	MaxContextChars       = 200_000
	MaxRequestBytes       = 4 << 20
)

// Limits are the bounds as the contract carries them.
func Limits() *horizonv1.Limits {
	return &horizonv1.Limits{
		DefaultPageSize:       DefaultPageSize,
		MaxPageSize:           MaxPageSize,
		DefaultTraverseDepth:  DefaultTraverseDepth,
		MaxTraverseDepth:      MaxTraverseDepth,
		MaxTraverseNodes:      MaxTraverseNodes,
		MaxTraverseLinks:      MaxTraverseLinks,
		MaxChangesetMutations: MaxChangeSetMutations,
		MaxExcerptChars:       MaxExcerptChars,
		MaxContextChars:       MaxContextChars,
		MaxRequestBytes:       MaxRequestBytes,
	}
}

// Capabilities describes this server: versions, the instance, what it
// holds and accepts, and its bounds. It names no model or inference
// setting, because there is none.
func (s *Service) Capabilities(ctx context.Context) (*horizonv1.GetCapabilitiesResponse, error) {
	instance, err := s.store.Queries().GetInstance(ctx)
	if err != nil {
		return nil, fmt.Errorf("domain: read instance: %w", err)
	}
	res := &horizonv1.GetCapabilitiesResponse{
		ApiVersion:   "horizon.v1",
		BuildVersion: s.build,
		InstanceId:   instance.ID,
		Limits:       Limits(),
	}
	types := horizonv1.ResourceType(0).Descriptor().Values()
	for i := 1; i < types.Len(); i++ {
		res.ResourceTypes = append(res.ResourceTypes, horizonv1.ResourceType(types.Get(i).Number()))
	}
	kinds := horizonv1.RecordKind(0).Descriptor().Values()
	for i := 1; i < kinds.Len(); i++ {
		res.RecordKinds = append(res.RecordKinds, horizonv1.RecordKind(kinds.Get(i).Number()))
	}
	ops := (&horizonv1.Mutation{}).ProtoReflect().Descriptor().Oneofs().ByName("operation").Fields()
	for i := range ops.Len() {
		res.Mutations = append(res.Mutations, string(ops.Get(i).Name()))
	}
	if res.DemoContent, err = s.store.Queries().HasDemoKeys(ctx); err != nil {
		return nil, fmt.Errorf("domain: look for demo content: %w", err)
	}
	return res, nil
}
