package server

import (
	"context"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
)

// AddContribution implements horizonv1connect.HorizonServiceHandler.
func (s *Service) AddContribution(ctx context.Context, req *horizonv1.AddContributionRequest) (*horizonv1.AddContributionResponse, error) {
	return mutate(ctx, s, "AddContribution", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_AddContribution{AddContribution: req.GetMutation()}},
		func() *horizonv1.AddContributionResponse { return &horizonv1.AddContributionResponse{} })
}

// SupersedeContribution implements horizonv1connect.HorizonServiceHandler.
func (s *Service) SupersedeContribution(ctx context.Context, req *horizonv1.SupersedeContributionRequest) (*horizonv1.SupersedeContributionResponse, error) {
	return mutate(ctx, s, "SupersedeContribution", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_SupersedeContribution{SupersedeContribution: req.GetMutation()}},
		func() *horizonv1.SupersedeContributionResponse { return &horizonv1.SupersedeContributionResponse{} })
}

// RecordDecision implements horizonv1connect.HorizonServiceHandler.
func (s *Service) RecordDecision(ctx context.Context, req *horizonv1.RecordDecisionRequest) (*horizonv1.RecordDecisionResponse, error) {
	return mutate(ctx, s, "RecordDecision", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_RecordDecision{RecordDecision: req.GetMutation()}},
		func() *horizonv1.RecordDecisionResponse { return &horizonv1.RecordDecisionResponse{} })
}

// SupersedeDecision implements horizonv1connect.HorizonServiceHandler.
func (s *Service) SupersedeDecision(ctx context.Context, req *horizonv1.SupersedeDecisionRequest) (*horizonv1.SupersedeDecisionResponse, error) {
	return mutate(ctx, s, "SupersedeDecision", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_SupersedeDecision{SupersedeDecision: req.GetMutation()}},
		func() *horizonv1.SupersedeDecisionResponse { return &horizonv1.SupersedeDecisionResponse{} })
}

// RecordAssessment implements horizonv1connect.HorizonServiceHandler.
func (s *Service) RecordAssessment(ctx context.Context, req *horizonv1.RecordAssessmentRequest) (*horizonv1.RecordAssessmentResponse, error) {
	return mutate(ctx, s, "RecordAssessment", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_RecordAssessment{RecordAssessment: req.GetMutation()}},
		func() *horizonv1.RecordAssessmentResponse { return &horizonv1.RecordAssessmentResponse{} })
}

// SupersedeAssessment implements horizonv1connect.HorizonServiceHandler.
func (s *Service) SupersedeAssessment(ctx context.Context, req *horizonv1.SupersedeAssessmentRequest) (*horizonv1.SupersedeAssessmentResponse, error) {
	return mutate(ctx, s, "SupersedeAssessment", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_SupersedeAssessment{SupersedeAssessment: req.GetMutation()}},
		func() *horizonv1.SupersedeAssessmentResponse { return &horizonv1.SupersedeAssessmentResponse{} })
}

// ListContributions implements horizonv1connect.HorizonServiceHandler.
func (s *Service) ListContributions(ctx context.Context, req *horizonv1.ListContributionsRequest) (*horizonv1.ListContributionsResponse, error) {
	res, err := s.domain.ListContributions(ctx, req)
	return res, connectError(err)
}

// ListDecisions implements horizonv1connect.HorizonServiceHandler.
func (s *Service) ListDecisions(ctx context.Context, req *horizonv1.ListDecisionsRequest) (*horizonv1.ListDecisionsResponse, error) {
	res, err := s.domain.ListDecisions(ctx, req)
	return res, connectError(err)
}

// ListAssessments implements horizonv1connect.HorizonServiceHandler.
func (s *Service) ListAssessments(ctx context.Context, req *horizonv1.ListAssessmentsRequest) (*horizonv1.ListAssessmentsResponse, error) {
	res, err := s.domain.ListAssessments(ctx, req)
	return res, connectError(err)
}
