package domain_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/proto"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("The change log of a scope", Label(testsupport.DBLabel), func() {
	It("keeps the ChangeSets that concern it as of each, by tag, and newest first on request", func(ctx SpecContext) {
		w := newWorld(ctx)
		home, work := w.area(ctx, "Home"), w.area(ctx, "Work")
		inHome, inWork := interest("Home thought"), interest("Work thought")
		inHome.AreaIds, inWork.AreaIds = []string{home.GetId()}, []string{work.GetId()}
		h := w.record(ctx, inHome)
		k := w.record(ctx, inWork)
		loose := w.record(ctx, interest("Loose thought"))

		tagged := addContribution(h.GetId(), "finding", "Noticed at home")
		tagged.GetAddContribution().GetContribution().Tags = []string{"mode:explore"}
		w.must(ctx, tagged)
		w.must(ctx, recordDecision("Keep it at work", "A person", k.GetId()))
		w.must(ctx, createRelation("relates_to", recordRef(h.GetId()), recordRef(k.GetId())))
		// Moved to Work: the move concerns both, and from then on only Work.
		w.must(ctx, setAreas(h.GetId(), 1, work.GetId()))
		w.must(ctx, addContribution(h.GetId(), "observation", "Now at work"))

		procedures := func(req *horizonv1.ListChangesRequest) []string {
			GinkgoHelper()
			res, err := w.svc.ListChanges(ctx, req)
			Expect(err).NotTo(HaveOccurred())
			var out []string
			for _, cs := range res.GetChangesets() {
				for _, e := range cs.GetEntries() {
					out = append(out, e.GetMutation()+":"+e.GetResource().GetType().String())
				}
			}
			return out
		}
		scope := func(area string) *horizonv1.Scope {
			return &horizonv1.Scope{Scope: &horizonv1.Scope_Area{Area: &horizonv1.AreaScope{AreaId: area}}}
		}

		Expect(procedures(&horizonv1.ListChangesRequest{Scope: scope(home.GetId())})).To(Equal([]string{
			"create_area:RESOURCE_TYPE_AREA",
			"create_record:RESOURCE_TYPE_RECORD",
			"add_contribution:RESOURCE_TYPE_CONTRIBUTION",
			"create_relation:RESOURCE_TYPE_RELATION",
			"set_record_areas:RESOURCE_TYPE_RECORD",
		}), "its own creation, its record, the contribution and relation while it was there, and the move away; nothing after")

		Expect(procedures(&horizonv1.ListChangesRequest{Scope: scope(work.GetId())})).To(Equal([]string{
			"create_area:RESOURCE_TYPE_AREA",
			"create_record:RESOURCE_TYPE_RECORD",
			"record_decision:RESOURCE_TYPE_DECISION",
			"create_relation:RESOURCE_TYPE_RELATION",
			"set_record_areas:RESOURCE_TYPE_RECORD",
			"add_contribution:RESOURCE_TYPE_CONTRIBUTION",
		}), "the decision about its record, the relation's other end, and the moved record from then on")

		unassigned := &horizonv1.Scope{Scope: &horizonv1.Scope_Unassigned{Unassigned: &horizonv1.Unit{}}}
		Expect(procedures(&horizonv1.ListChangesRequest{Scope: unassigned})).To(Equal([]string{"create_record:RESOURCE_TYPE_RECORD"}))
		Expect(loose.GetAreaIds()).To(BeEmpty())

		Expect(procedures(&horizonv1.ListChangesRequest{ContributionTags: []string{"mode:explore"}})).To(Equal([]string{"add_contribution:RESOURCE_TYPE_CONTRIBUTION"}))

		By("and newest first, a page at a time, continuing below the last one returned")
		all, err := w.svc.ListChanges(ctx, &horizonv1.ListChangesRequest{})
		Expect(err).NotTo(HaveOccurred())
		count := len(all.GetChangesets())
		first, err := w.svc.ListChanges(ctx, &horizonv1.ListChangesRequest{NewestFirst: true, PageSize: 2})
		Expect(err).NotTo(HaveOccurred())
		Expect(first.GetChangesets()).To(HaveLen(2))
		Expect(first.GetChangesets()[0].GetSequence()).To(Equal(all.GetChangesets()[count-1].GetSequence()))
		Expect(first.GetHasMore()).To(BeTrue())
		next, err := w.svc.ListChanges(ctx, &horizonv1.ListChangesRequest{NewestFirst: true, PageSize: 2, BeforeCursor: proto.Int64(first.GetNextCursor())})
		Expect(err).NotTo(HaveOccurred())
		Expect(next.GetChangesets()[0].GetSequence()).To(Equal(all.GetChangesets()[count-3].GetSequence()))

		_, err = w.svc.ListChanges(ctx, &horizonv1.ListChangesRequest{AfterCursor: 5, BeforeCursor: proto.Int64(6)})
		Expect(detail(err).GetFieldPath()).To(Equal("before_cursor"))
	})

	It("scopes a relation from a contribution by the record it is of", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b := w.area(ctx, "A"), w.area(ctx, "B")
		inA, inB := interest("In A"), interest("In B")
		inA.AreaIds, inB.AreaIds = []string{a.GetId()}, []string{b.GetId()}
		ra, rb := w.record(ctx, inA), w.record(ctx, inB)
		c := w.must(ctx, addContribution(ra.GetId(), "finding", "Seen in A")).GetResources()[0].GetResource().GetContribution()
		w.must(ctx, createRelation("informs", &horizonv1.ResourceRef{Type: horizonv1.ResourceType_RESOURCE_TYPE_CONTRIBUTION, Id: c.GetId()}, recordRef(rb.GetId())))
		for _, area := range []string{a.GetId(), b.GetId()} {
			res, err := w.svc.ListChanges(ctx, &horizonv1.ListChangesRequest{NewestFirst: true, PageSize: 1, Scope: &horizonv1.Scope{Scope: &horizonv1.Scope_Area{Area: &horizonv1.AreaScope{AreaId: area}}}})
			Expect(err).NotTo(HaveOccurred())
			Expect(res.GetChangesets()[0].GetEntries()[0].GetMutation()).To(Equal("create_relation"), "the relation concerns both areas")
		}
	})
})
