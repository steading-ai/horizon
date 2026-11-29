package server

import (
	"context"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/domain"
	"github.com/steading-ai/horizon/internal/server/interceptor"
)

// caller is the request's authenticated writer and asserted client. The
// principal interceptor stands in front of every handler, so a request
// without one never arrives; if one did, it is refused rather than given
// an invented writer.
func caller(ctx context.Context) (domain.Caller, error) {
	p, ok := interceptor.PrincipalFromContext(ctx)
	if !ok {
		return domain.Caller{}, connect.NewError(connect.CodeUnauthenticated, "no authenticated caller")
	}
	id, _ := interceptor.IdentityFromContext(ctx)
	return domain.Caller{PrincipalID: p.ID, IdentityScheme: id.Scheme, Client: interceptor.ClientFromContext(ctx)}, nil
}

// standalone is what every standalone mutation request carries.
type standalone interface {
	proto.Message
	GetIdempotencyKey() string
	GetRationale() string
	GetSources() []*horizonv1.SourceAssociation
}

// mutate runs a standalone mutation as a ChangeSet of one, through the same
// engine as ApplyChangeSet.
func mutate[Res proto.Message](ctx context.Context, s *Service, procedure string, req standalone, m *horizonv1.Mutation, newRes func() Res) (Res, error) {
	var zero Res
	c, err := caller(ctx)
	if err != nil {
		return zero, err
	}
	out, err := s.domain.Mutate(ctx, c, domain.ChangeRequest{
		Procedure: procedure, Key: req.GetIdempotencyKey(), Request: req,
		Rationale: req.GetRationale(), Sources: req.GetSources(),
		Mutations: []*horizonv1.Mutation{m},
		Response:  func() proto.Message { return newRes() },
	})
	if err != nil {
		return zero, connectError(err)
	}
	res := out.(Res)
	noteResult(ctx, res)
	return res, nil
}

// noteResult puts the ChangeSet a mutation wrote on its log line.
func noteResult(ctx context.Context, res proto.Message) {
	r := res.ProtoReflect()
	if f := r.Descriptor().Fields().ByName("result"); f != nil {
		if result, ok := r.Get(f).Message().Interface().(*horizonv1.MutationResult); ok {
			interceptor.NoteChangeSet(ctx, result.GetChangesetId())
		}
	}
}

// ApplyChangeSet implements horizonv1connect.HorizonServiceHandler.
func (s *Service) ApplyChangeSet(ctx context.Context, req *horizonv1.ApplyChangeSetRequest) (*horizonv1.ApplyChangeSetResponse, error) {
	c, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	out, err := s.domain.Mutate(ctx, c, domain.ChangeRequest{
		Procedure: "ApplyChangeSet", Key: req.GetIdempotencyKey(), Request: req,
		Rationale: req.GetRationale(), Sources: req.GetSources(), Preconditions: req.GetPreconditions(),
		Mutations: req.GetMutations(),
		Response:  func() proto.Message { return &horizonv1.ApplyChangeSetResponse{} },
	})
	if err != nil {
		return nil, connectError(err)
	}
	res := out.(*horizonv1.ApplyChangeSetResponse)
	noteResult(ctx, res)
	return res, nil
}

// ValidateChangeSet implements horizonv1connect.HorizonServiceHandler.
func (s *Service) ValidateChangeSet(ctx context.Context, req *horizonv1.ValidateChangeSetRequest) (*horizonv1.ValidateChangeSetResponse, error) {
	c, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	violation, err := s.domain.Validate(ctx, c, domain.ChangeRequest{
		Procedure: "ApplyChangeSet", Request: req, Rationale: req.GetRationale(), Sources: req.GetSources(),
		Preconditions: req.GetPreconditions(), Mutations: req.GetMutations(),
	})
	if err != nil {
		return nil, connectError(err)
	}
	return &horizonv1.ValidateChangeSetResponse{Valid: violation == nil, Violation: violation}, nil
}
