package domain_test

import (
	"context"
	"errors"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/proto"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/domain"
	"github.com/steading-ai/horizon/internal/store"
	"github.com/steading-ai/horizon/internal/testsupport"
	"github.com/steading-ai/horizon/internal/ulid"
)

// world is a domain over a fresh database, with one principal to write as.
type world struct {
	svc    *domain.Service
	store  *store.Store
	caller domain.Caller
}

func newWorld(ctx context.Context) world {
	GinkgoHelper()
	st := testsupport.Store(pg.Database(ctx))
	p, err := st.Queries().CreatePrincipal(ctx, store.CreatePrincipalParams{ID: ulid.New(), Kind: "user", DisplayName: "Spec person"})
	Expect(err).NotTo(HaveOccurred())
	return world{
		svc:    domain.New(st, "0.0.0-spec"),
		store:  st,
		caller: domain.Caller{PrincipalID: p.ID, IdentityScheme: "unix", Client: &horizonv1.ClientInfo{Kind: horizonv1.ClientKind_CLIENT_KIND_CLI}},
	}
}

// apply applies mutations as one ChangeSet under a fresh key.
func (w world) apply(ctx context.Context, mutations ...*horizonv1.Mutation) (*horizonv1.MutationResult, error) {
	return w.applyKeyed(ctx, ulid.New(), mutations...)
}

func (w world) applyKeyed(ctx context.Context, key string, mutations ...*horizonv1.Mutation) (*horizonv1.MutationResult, error) {
	res, err := w.applyRequest(ctx, &horizonv1.ApplyChangeSetRequest{IdempotencyKey: key, Mutations: mutations})
	if err != nil {
		return nil, err
	}
	return res.GetResult(), nil
}

func (w world) applyRequest(ctx context.Context, req *horizonv1.ApplyChangeSetRequest) (*horizonv1.ApplyChangeSetResponse, error) {
	out, err := w.svc.Mutate(ctx, w.caller, domain.ChangeRequest{
		Procedure: "ApplyChangeSet", Key: req.GetIdempotencyKey(), Request: req,
		Rationale: req.GetRationale(), Sources: req.GetSources(), Preconditions: req.GetPreconditions(),
		Mutations: req.GetMutations(),
		Response:  func() proto.Message { return &horizonv1.ApplyChangeSetResponse{} },
	})
	if err != nil {
		return nil, err
	}
	return out.(*horizonv1.ApplyChangeSetResponse), nil
}

// must applies mutations and fails the spec on an error.
func (w world) must(ctx context.Context, mutations ...*horizonv1.Mutation) *horizonv1.MutationResult {
	GinkgoHelper()
	res, err := w.apply(ctx, mutations...)
	Expect(err).NotTo(HaveOccurred())
	return res
}

// area creates a root area, or a child of parent, and returns it.
func (w world) area(ctx context.Context, name string, parent ...string) *horizonv1.Area {
	GinkgoHelper()
	m := &horizonv1.CreateAreaMutation{Name: name}
	if len(parent) > 0 {
		m.ParentId = &parent[0]
	}
	return w.must(ctx, createArea(m)).GetResources()[0].GetResource().GetArea()
}

// get is an area's current state.
func (w world) get(ctx context.Context, id string) *horizonv1.Area {
	GinkgoHelper()
	res, err := w.svc.GetResource(ctx, &horizonv1.GetResourceRequest{Selector: &horizonv1.GetResourceRequest_Ref{Ref: &horizonv1.ResourceRef{Type: horizonv1.ResourceType_RESOURCE_TYPE_AREA, Id: id}}})
	Expect(err).NotTo(HaveOccurred())
	return res.GetResource().GetArea()
}

// count is how many rows a table holds.
func (w world) count(ctx context.Context, table string) int64 {
	GinkgoHelper()
	var n int64
	Expect(w.store.Pool().QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&n)).To(Succeed())
	return n
}

// names are the listed areas' names, in order.
func (w world) names(ctx context.Context, req *horizonv1.ListAreasRequest) []string {
	GinkgoHelper()
	res, err := w.svc.ListAreas(ctx, req)
	Expect(err).NotTo(HaveOccurred())
	var out []string
	for _, e := range res.GetAreas() {
		out = append(out, e.GetArea().GetName())
	}
	return out
}

// detail is a domain error's detail.
func detail(err error) *horizonv1.ErrorDetail {
	GinkgoHelper()
	var e *domain.Error
	Expect(errors.As(err, &e)).To(BeTrue(), "%v is not a domain error", err)
	return e.Detail
}

func createArea(m *horizonv1.CreateAreaMutation) *horizonv1.Mutation {
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateArea{CreateArea: m}}
}

func moveArea(m *horizonv1.MoveAreaMutation) *horizonv1.Mutation {
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_MoveArea{MoveArea: m}}
}

func reorderArea(m *horizonv1.ReorderAreaMutation) *horizonv1.Mutation {
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_ReorderArea{ReorderArea: m}}
}

func updateArea(m *horizonv1.UpdateAreaMutation) *horizonv1.Mutation {
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_UpdateArea{UpdateArea: m}}
}

func archiveArea(id string, rev int64) *horizonv1.Mutation {
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_ArchiveArea{ArchiveArea: &horizonv1.ArchiveAreaMutation{AreaId: id, ExpectedRevision: rev}}}
}

func restoreArea(id string, rev int64) *horizonv1.Mutation {
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_RestoreArea{RestoreArea: &horizonv1.RestoreAreaMutation{AreaId: id, ExpectedRevision: rev}}}
}

func under(parent string) *horizonv1.MoveAreaMutation_ParentId {
	return &horizonv1.MoveAreaMutation_ParentId{ParentId: parent}
}

func before(id string) *horizonv1.SiblingPosition {
	return &horizonv1.SiblingPosition{Position: &horizonv1.SiblingPosition_BeforeId{BeforeId: id}}
}

func after(id string) *horizonv1.SiblingPosition {
	return &horizonv1.SiblingPosition{Position: &horizonv1.SiblingPosition_AfterId{AfterId: id}}
}

func rootsOnly() *horizonv1.ListAreasRequest {
	return &horizonv1.ListAreasRequest{Parent: &horizonv1.ListAreasRequest_Roots{Roots: &horizonv1.Unit{}}}
}

// changeOf is a ChangeRequest for a request and its mutations.
func changeOf(procedure string, req proto.Message, mutations ...*horizonv1.Mutation) domain.ChangeRequest {
	key := ""
	if r, ok := req.(interface{ GetIdempotencyKey() string }); ok {
		key = r.GetIdempotencyKey()
	}
	return domain.ChangeRequest{
		Procedure: procedure, Key: key, Request: req, Mutations: mutations,
		Response: func() proto.Message { return &horizonv1.ApplyChangeSetResponse{} },
	}
}

func ptr[T any](v T) *T { return &v }
