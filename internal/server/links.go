package server

import (
	"context"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
)

// CreateReference implements horizonv1connect.HorizonServiceHandler.
func (s *Service) CreateReference(ctx context.Context, req *horizonv1.CreateReferenceRequest) (*horizonv1.CreateReferenceResponse, error) {
	return mutate(ctx, s, "CreateReference", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateReference{CreateReference: req.GetMutation()}},
		func() *horizonv1.CreateReferenceResponse { return &horizonv1.CreateReferenceResponse{} })
}

// UpdateReference implements horizonv1connect.HorizonServiceHandler.
func (s *Service) UpdateReference(ctx context.Context, req *horizonv1.UpdateReferenceRequest) (*horizonv1.UpdateReferenceResponse, error) {
	return mutate(ctx, s, "UpdateReference", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_UpdateReference{UpdateReference: req.GetMutation()}},
		func() *horizonv1.UpdateReferenceResponse { return &horizonv1.UpdateReferenceResponse{} })
}

// ArchiveReference implements horizonv1connect.HorizonServiceHandler.
func (s *Service) ArchiveReference(ctx context.Context, req *horizonv1.ArchiveReferenceRequest) (*horizonv1.ArchiveReferenceResponse, error) {
	return mutate(ctx, s, "ArchiveReference", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_ArchiveReference{ArchiveReference: req.GetMutation()}},
		func() *horizonv1.ArchiveReferenceResponse { return &horizonv1.ArchiveReferenceResponse{} })
}

// RestoreReference implements horizonv1connect.HorizonServiceHandler.
func (s *Service) RestoreReference(ctx context.Context, req *horizonv1.RestoreReferenceRequest) (*horizonv1.RestoreReferenceResponse, error) {
	return mutate(ctx, s, "RestoreReference", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_RestoreReference{RestoreReference: req.GetMutation()}},
		func() *horizonv1.RestoreReferenceResponse { return &horizonv1.RestoreReferenceResponse{} })
}

// CreateRelation implements horizonv1connect.HorizonServiceHandler.
func (s *Service) CreateRelation(ctx context.Context, req *horizonv1.CreateRelationRequest) (*horizonv1.CreateRelationResponse, error) {
	return mutate(ctx, s, "CreateRelation", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRelation{CreateRelation: req.GetMutation()}},
		func() *horizonv1.CreateRelationResponse { return &horizonv1.CreateRelationResponse{} })
}

// UpdateRelation implements horizonv1connect.HorizonServiceHandler.
func (s *Service) UpdateRelation(ctx context.Context, req *horizonv1.UpdateRelationRequest) (*horizonv1.UpdateRelationResponse, error) {
	return mutate(ctx, s, "UpdateRelation", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_UpdateRelation{UpdateRelation: req.GetMutation()}},
		func() *horizonv1.UpdateRelationResponse { return &horizonv1.UpdateRelationResponse{} })
}

// RemoveRelation implements horizonv1connect.HorizonServiceHandler.
func (s *Service) RemoveRelation(ctx context.Context, req *horizonv1.RemoveRelationRequest) (*horizonv1.RemoveRelationResponse, error) {
	return mutate(ctx, s, "RemoveRelation", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_RemoveRelation{RemoveRelation: req.GetMutation()}},
		func() *horizonv1.RemoveRelationResponse { return &horizonv1.RemoveRelationResponse{} })
}

// ListReferences implements horizonv1connect.HorizonServiceHandler.
func (s *Service) ListReferences(ctx context.Context, req *horizonv1.ListReferencesRequest) (*horizonv1.ListReferencesResponse, error) {
	res, err := s.domain.ListReferences(ctx, req)
	return res, connectError(err)
}

// ListRelations implements horizonv1connect.HorizonServiceHandler.
func (s *Service) ListRelations(ctx context.Context, req *horizonv1.ListRelationsRequest) (*horizonv1.ListRelationsResponse, error) {
	res, err := s.domain.ListRelations(ctx, req)
	return res, connectError(err)
}
