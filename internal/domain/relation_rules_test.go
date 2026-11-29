package domain_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("The advertised relation rules", Label(testsupport.DBLabel), func() {
	It("name every relation kind once, with the endpoints the table of docs/domain-model.md §8 allows", func(ctx SpecContext) {
		w := newWorld(ctx)
		caps, err := w.svc.Capabilities(ctx)
		Expect(err).NotTo(HaveOccurred())
		rules := map[horizonv1.RelationKind]*horizonv1.RelationRule{}
		for _, r := range caps.GetRelationRules() {
			Expect(rules).NotTo(HaveKey(r.GetKind()), "each kind once")
			rules[r.GetKind()] = r
		}
		Expect(rules).To(HaveLen(len(horizonv1.RelationKind_name)-1), "every kind but unspecified")

		advances := rules[horizonv1.RelationKind_RELATION_KIND_ADVANCES]
		Expect(advances.GetSources()).To(ConsistOf("outcome", "strategy"))
		Expect(advances.GetTargets()).To(ConsistOf("outcome"))
		Expect(rules[horizonv1.RelationKind_RELATION_KIND_SUPERSEDES].GetSameKind()).To(BeTrue())
		Expect(rules[horizonv1.RelationKind_RELATION_KIND_PRECEDES].GetAcyclic()).To(BeTrue())
		Expect(rules[horizonv1.RelationKind_RELATION_KIND_RELATES_TO].GetAcyclic()).To(BeFalse())
	})

	It("are the rules a relation is held to: what they leave out is refused", func(ctx SpecContext) {
		w := newWorld(ctx)
		caps, err := w.svc.Capabilities(ctx)
		Expect(err).NotTo(HaveOccurred())
		var precedes *horizonv1.RelationRule
		for _, r := range caps.GetRelationRules() {
			if r.GetKind() == horizonv1.RelationKind_RELATION_KIND_PRECEDES {
				precedes = r
			}
		}
		Expect(precedes.GetSources()).NotTo(ContainElement("strategy"))
		s := w.record(ctx, strategy("A way"))
		o := w.record(ctx, outcome("A goal", "x"))
		_, err = w.apply(ctx, &horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRelation{CreateRelation: &horizonv1.CreateRelationMutation{Relation: &horizonv1.Relation{
			Kind: horizonv1.RelationKind_RELATION_KIND_PRECEDES, Source: recordRef(s.GetId()), Target: recordRef(o.GetId())}}}})
		Expect(detail(err).GetAllowed()).To(ConsistOf(precedes.GetSources()))
	})
})
