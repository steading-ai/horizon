package server

import (
	"context"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
)

// SetPlanningPlacement implements horizonv1connect.HorizonServiceHandler.
func (s *Service) SetPlanningPlacement(ctx context.Context, req *horizonv1.SetPlanningPlacementRequest) (*horizonv1.SetPlanningPlacementResponse, error) {
	return mutate(ctx, s, "SetPlanningPlacement", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_SetPlanningPlacement{SetPlanningPlacement: req.GetMutation()}},
		func() *horizonv1.SetPlanningPlacementResponse { return &horizonv1.SetPlanningPlacementResponse{} })
}

// RemovePlanningPlacement implements horizonv1connect.HorizonServiceHandler.
func (s *Service) RemovePlanningPlacement(ctx context.Context, req *horizonv1.RemovePlanningPlacementRequest) (*horizonv1.RemovePlanningPlacementResponse, error) {
	return mutate(ctx, s, "RemovePlanningPlacement", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_RemovePlanningPlacement{RemovePlanningPlacement: req.GetMutation()}},
		func() *horizonv1.RemovePlanningPlacementResponse { return &horizonv1.RemovePlanningPlacementResponse{} })
}

// GetRoadmap implements horizonv1connect.HorizonServiceHandler.
func (s *Service) GetRoadmap(ctx context.Context, req *horizonv1.GetRoadmapRequest) (*horizonv1.GetRoadmapResponse, error) {
	res, err := s.domain.GetRoadmap(ctx, req)
	return res, connectError(err)
}
