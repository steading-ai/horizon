package server

import (
	"context"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
)

// CreateArea implements horizonv1connect.HorizonServiceHandler.
func (s *Service) CreateArea(ctx context.Context, req *horizonv1.CreateAreaRequest) (*horizonv1.CreateAreaResponse, error) {
	return mutate(ctx, s, "CreateArea", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateArea{CreateArea: req.GetMutation()}},
		func() *horizonv1.CreateAreaResponse { return &horizonv1.CreateAreaResponse{} })
}

// UpdateArea implements horizonv1connect.HorizonServiceHandler.
func (s *Service) UpdateArea(ctx context.Context, req *horizonv1.UpdateAreaRequest) (*horizonv1.UpdateAreaResponse, error) {
	return mutate(ctx, s, "UpdateArea", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_UpdateArea{UpdateArea: req.GetMutation()}},
		func() *horizonv1.UpdateAreaResponse { return &horizonv1.UpdateAreaResponse{} })
}

// MoveArea implements horizonv1connect.HorizonServiceHandler.
func (s *Service) MoveArea(ctx context.Context, req *horizonv1.MoveAreaRequest) (*horizonv1.MoveAreaResponse, error) {
	return mutate(ctx, s, "MoveArea", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_MoveArea{MoveArea: req.GetMutation()}},
		func() *horizonv1.MoveAreaResponse { return &horizonv1.MoveAreaResponse{} })
}

// ReorderArea implements horizonv1connect.HorizonServiceHandler.
func (s *Service) ReorderArea(ctx context.Context, req *horizonv1.ReorderAreaRequest) (*horizonv1.ReorderAreaResponse, error) {
	return mutate(ctx, s, "ReorderArea", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_ReorderArea{ReorderArea: req.GetMutation()}},
		func() *horizonv1.ReorderAreaResponse { return &horizonv1.ReorderAreaResponse{} })
}

// ArchiveArea implements horizonv1connect.HorizonServiceHandler.
func (s *Service) ArchiveArea(ctx context.Context, req *horizonv1.ArchiveAreaRequest) (*horizonv1.ArchiveAreaResponse, error) {
	return mutate(ctx, s, "ArchiveArea", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_ArchiveArea{ArchiveArea: req.GetMutation()}},
		func() *horizonv1.ArchiveAreaResponse { return &horizonv1.ArchiveAreaResponse{} })
}

// RestoreArea implements horizonv1connect.HorizonServiceHandler.
func (s *Service) RestoreArea(ctx context.Context, req *horizonv1.RestoreAreaRequest) (*horizonv1.RestoreAreaResponse, error) {
	return mutate(ctx, s, "RestoreArea", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_RestoreArea{RestoreArea: req.GetMutation()}},
		func() *horizonv1.RestoreAreaResponse { return &horizonv1.RestoreAreaResponse{} })
}

// ListAreas implements horizonv1connect.HorizonServiceHandler.
func (s *Service) ListAreas(ctx context.Context, req *horizonv1.ListAreasRequest) (*horizonv1.ListAreasResponse, error) {
	res, err := s.domain.ListAreas(ctx, req)
	return res, connectError(err)
}
