package server

import (
	"context"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
)

// CreateRecord implements horizonv1connect.HorizonServiceHandler.
func (s *Service) CreateRecord(ctx context.Context, req *horizonv1.CreateRecordRequest) (*horizonv1.CreateRecordResponse, error) {
	return mutate(ctx, s, "CreateRecord", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRecord{CreateRecord: req.GetMutation()}},
		func() *horizonv1.CreateRecordResponse { return &horizonv1.CreateRecordResponse{} })
}

// UpdateRecord implements horizonv1connect.HorizonServiceHandler.
func (s *Service) UpdateRecord(ctx context.Context, req *horizonv1.UpdateRecordRequest) (*horizonv1.UpdateRecordResponse, error) {
	return mutate(ctx, s, "UpdateRecord", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_UpdateRecord{UpdateRecord: req.GetMutation()}},
		func() *horizonv1.UpdateRecordResponse { return &horizonv1.UpdateRecordResponse{} })
}

// TransitionRecord implements horizonv1connect.HorizonServiceHandler.
func (s *Service) TransitionRecord(ctx context.Context, req *horizonv1.TransitionRecordRequest) (*horizonv1.TransitionRecordResponse, error) {
	return mutate(ctx, s, "TransitionRecord", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_TransitionRecord{TransitionRecord: req.GetMutation()}},
		func() *horizonv1.TransitionRecordResponse { return &horizonv1.TransitionRecordResponse{} })
}

// ArchiveRecord implements horizonv1connect.HorizonServiceHandler.
func (s *Service) ArchiveRecord(ctx context.Context, req *horizonv1.ArchiveRecordRequest) (*horizonv1.ArchiveRecordResponse, error) {
	return mutate(ctx, s, "ArchiveRecord", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_ArchiveRecord{ArchiveRecord: req.GetMutation()}},
		func() *horizonv1.ArchiveRecordResponse { return &horizonv1.ArchiveRecordResponse{} })
}

// RestoreRecord implements horizonv1connect.HorizonServiceHandler.
func (s *Service) RestoreRecord(ctx context.Context, req *horizonv1.RestoreRecordRequest) (*horizonv1.RestoreRecordResponse, error) {
	return mutate(ctx, s, "RestoreRecord", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_RestoreRecord{RestoreRecord: req.GetMutation()}},
		func() *horizonv1.RestoreRecordResponse { return &horizonv1.RestoreRecordResponse{} })
}

// SetRecordAreas implements horizonv1connect.HorizonServiceHandler.
func (s *Service) SetRecordAreas(ctx context.Context, req *horizonv1.SetRecordAreasRequest) (*horizonv1.SetRecordAreasResponse, error) {
	return mutate(ctx, s, "SetRecordAreas", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_SetRecordAreas{SetRecordAreas: req.GetMutation()}},
		func() *horizonv1.SetRecordAreasResponse { return &horizonv1.SetRecordAreasResponse{} })
}

// AdoptPossibility implements horizonv1connect.HorizonServiceHandler.
func (s *Service) AdoptPossibility(ctx context.Context, req *horizonv1.AdoptPossibilityRequest) (*horizonv1.AdoptPossibilityResponse, error) {
	return mutate(ctx, s, "AdoptPossibility", req, &horizonv1.Mutation{Operation: &horizonv1.Mutation_AdoptPossibility{AdoptPossibility: req.GetMutation()}},
		func() *horizonv1.AdoptPossibilityResponse { return &horizonv1.AdoptPossibilityResponse{} })
}

// ListRecords implements horizonv1connect.HorizonServiceHandler.
func (s *Service) ListRecords(ctx context.Context, req *horizonv1.ListRecordsRequest) (*horizonv1.ListRecordsResponse, error) {
	res, err := s.domain.ListRecords(ctx, req)
	return res, connectError(err)
}
