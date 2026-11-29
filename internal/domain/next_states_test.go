package domain_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/proto"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/testsupport"
)

// nextOf is the short names of the states a record can move to.
func (w world) nextOf(ctx context.Context, id string, revision ...int64) []string {
	GinkgoHelper()
	req := &horizonv1.GetResourceRequest{Selector: &horizonv1.GetResourceRequest_Ref{Ref: &horizonv1.ResourceRef{Type: horizonv1.ResourceType_RESOURCE_TYPE_RECORD, Id: id}}}
	if len(revision) > 0 {
		req.Revision = proto.Int64(revision[0])
	}
	res, err := w.svc.GetResource(ctx, req)
	Expect(err).NotTo(HaveOccurred())
	var out []string
	for _, s := range res.GetNextStates() {
		m := s.ProtoReflect()
		f := m.WhichOneof(m.Descriptor().Oneofs().ByName("state"))
		out = append(out, codec.Short(f.Enum(), string(f.Enum().Values().ByNumber(m.Get(f).Enum()).Name())))
	}
	return out
}

var _ = Describe("A record's next states", Label(testsupport.DBLabel), func() {
	It("are its kind's transitions from its state, without achieved for a maintain outcome", func(ctx SpecContext) {
		w := newWorld(ctx)
		achieve := w.must(ctx, createRecord(outcome("Achieve it", "It is done"))).GetResources()[0].GetResource().GetRecord()
		Expect(w.nextOf(ctx, achieve.GetId())).To(ConsistOf("pursuing", "paused", "achieved", "retired"))

		keep := outcome("Keep it", "It stays true")
		keep.GetOutcome().Mode = horizonv1.OutcomeMode_OUTCOME_MODE_MAINTAIN
		maintain := w.must(ctx, createRecord(keep)).GetResources()[0].GetResource().GetRecord()
		w.must(ctx, transition(maintain.GetId(), 1, "outcome", "pursuing"))
		Expect(w.nextOf(ctx, maintain.GetId())).To(ConsistOf("proposed", "paused", "retired"))

		By("and none for a record read at an earlier revision, which cannot be transitioned")
		Expect(w.nextOf(ctx, maintain.GetId(), 1)).To(BeEmpty())
	})

	It("offer a retired strategy only its explicit return", func(ctx SpecContext) {
		w := newWorld(ctx)
		s := w.must(ctx, createRecord(strategy("Retire it"))).GetResources()[0].GetResource().GetRecord()
		w.must(ctx, transition(s.GetId(), 1, "strategy", "retired"))
		Expect(w.nextOf(ctx, s.GetId())).To(Equal([]string{"proposed"}), "only the explicit return")
	})
})
