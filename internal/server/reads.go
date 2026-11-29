package server

import (
	"context"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
)

// GetResource implements horizonv1connect.HorizonServiceHandler.
func (s *Service) GetResource(ctx context.Context, req *horizonv1.GetResourceRequest) (*horizonv1.GetResourceResponse, error) {
	res, err := s.domain.GetResource(ctx, req)
	return res, connectError(err)
}

// LookupExternalKey implements horizonv1connect.HorizonServiceHandler.
func (s *Service) LookupExternalKey(ctx context.Context, req *horizonv1.LookupExternalKeyRequest) (*horizonv1.LookupExternalKeyResponse, error) {
	res, err := s.domain.LookupExternalKey(ctx, req)
	return res, connectError(err)
}

// GetResourceHistory implements horizonv1connect.HorizonServiceHandler.
func (s *Service) GetResourceHistory(ctx context.Context, req *horizonv1.GetResourceHistoryRequest) (*horizonv1.GetResourceHistoryResponse, error) {
	res, err := s.domain.GetResourceHistory(ctx, req)
	return res, connectError(err)
}

// GetChangeSet implements horizonv1connect.HorizonServiceHandler.
func (s *Service) GetChangeSet(ctx context.Context, req *horizonv1.GetChangeSetRequest) (*horizonv1.GetChangeSetResponse, error) {
	res, err := s.domain.GetChangeSet(ctx, req)
	return res, connectError(err)
}

// GetChangeHead implements horizonv1connect.HorizonServiceHandler.
func (s *Service) GetChangeHead(ctx context.Context, req *horizonv1.GetChangeHeadRequest) (*horizonv1.GetChangeHeadResponse, error) {
	res, err := s.domain.GetChangeHead(ctx, req)
	return res, connectError(err)
}

// ListChanges implements horizonv1connect.HorizonServiceHandler.
func (s *Service) ListChanges(ctx context.Context, req *horizonv1.ListChangesRequest) (*horizonv1.ListChangesResponse, error) {
	res, err := s.domain.ListChanges(ctx, req)
	return res, connectError(err)
}

// ExportSnapshot implements horizonv1connect.HorizonServiceHandler.
func (s *Service) ExportSnapshot(ctx context.Context, req *horizonv1.ExportSnapshotRequest) (*horizonv1.ExportSnapshotResponse, error) {
	res, err := s.domain.ExportSnapshot(ctx, req)
	return res, connectError(err)
}
