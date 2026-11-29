package domain_test

import (
	"fmt"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/testsupport"
)

// pageBound is how long one page of a scope's change log may take over a
// few thousand ChangeSets, at best of a few tries: generous for a loaded
// machine, and well below a page that judges every ChangeSet on its own.
const pageBound = 100 * time.Millisecond

var _ = Describe("The change log of a scope, at scale", Label(testsupport.DBLabel), func() {
	It("reads a page of any scope without judging every ChangeSet", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b, rare := w.area(ctx, "A"), w.area(ctx, "B"), w.area(ctx, "Rare")
		in := func(area string, i int) *horizonv1.Record {
			r := interest(fmt.Sprintf("Thought %d", i))
			r.AreaIds = []string{area}
			return r
		}
		for i := range 3000 {
			area := a.GetId()
			if i%2 == 1 {
				area = b.GetId()
			}
			r := w.record(ctx, in(area, i))
			if i%10 == 0 {
				w.must(ctx, addContribution(r.GetId(), "finding", "noted"))
			}
		}
		w.record(ctx, in(rare.GetId(), -1))

		scope := func(area string) *horizonv1.Scope {
			return &horizonv1.Scope{Scope: &horizonv1.Scope_Area{Area: &horizonv1.AreaScope{AreaId: area}}}
		}
		timed := func(name string, req *horizonv1.ListChangesRequest) {
			GinkgoHelper()
			req.PageSize = 20
			best := time.Duration(1<<63 - 1)
			for range 3 {
				start := time.Now()
				_, err := w.svc.ListChanges(ctx, req)
				best = min(best, time.Since(start))
				Expect(err).NotTo(HaveOccurred(), name)
			}
			GinkgoWriter.Printf("%s: %v\n", name, best)
			Expect(best).To(BeNumerically("<", pageBound), name)
		}
		unassigned := &horizonv1.Scope{Scope: &horizonv1.Scope_Unassigned{Unassigned: &horizonv1.Unit{}}}
		timed("records in no area, newest", &horizonv1.ListChangesRequest{Scope: unassigned, NewestFirst: true})
		timed("A newest", &horizonv1.ListChangesRequest{Scope: scope(a.GetId()), NewestFirst: true})
		timed("A oldest", &horizonv1.ListChangesRequest{Scope: scope(a.GetId())})
		timed("rare newest", &horizonv1.ListChangesRequest{Scope: scope(rare.GetId()), NewestFirst: true})
		timed("rare oldest", &horizonv1.ListChangesRequest{Scope: scope(rare.GetId())})
		timed("A, a tag nothing carries", &horizonv1.ListChangesRequest{Scope: scope(a.GetId()), ContributionTags: []string{"none"}})
		timed("a tag nothing carries", &horizonv1.ListChangesRequest{ContributionTags: []string{"none"}, NewestFirst: true})
	})
})
