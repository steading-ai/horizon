package server

import (
	"context"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
)

// GetPortfolio implements horizonv1connect.HorizonServiceHandler.
func (s *Service) GetPortfolio(ctx context.Context, req *horizonv1.GetPortfolioRequest) (*horizonv1.GetPortfolioResponse, error) {
	res, err := s.domain.GetPortfolio(ctx, req)
	return res, connectError(err)
}
