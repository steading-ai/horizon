package server

import (
	"context"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
)

// Search implements horizonv1connect.HorizonServiceHandler.
func (s *Service) Search(ctx context.Context, req *horizonv1.SearchRequest) (*horizonv1.SearchResponse, error) {
	res, err := s.domain.Search(ctx, req)
	return res, connectError(err)
}

// Traverse implements horizonv1connect.HorizonServiceHandler.
func (s *Service) Traverse(ctx context.Context, req *horizonv1.TraverseRequest) (*horizonv1.TraverseResponse, error) {
	res, err := s.domain.Traverse(ctx, req)
	return res, connectError(err)
}

// GetContext implements horizonv1connect.HorizonServiceHandler.
func (s *Service) GetContext(ctx context.Context, req *horizonv1.GetContextRequest) (*horizonv1.GetContextResponse, error) {
	res, err := s.domain.GetContext(ctx, req)
	return res, connectError(err)
}
