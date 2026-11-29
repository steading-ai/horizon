package domain_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/testsupport"
)

// export reads a whole export, calling between before each page after the
// first.
func (w world) export(ctx context.Context, size int32, between func(page int)) (*horizonv1.ExportManifest, []*horizonv1.ExportItem, *horizonv1.ExportCompletion, int) {
	GinkgoHelper()
	var (
		manifest *horizonv1.ExportManifest
		items    []*horizonv1.ExportItem
		token    string
		pages    int
	)
	for {
		if pages > 0 && between != nil {
			between(pages)
		}
		res, err := w.svc.ExportSnapshot(ctx, &horizonv1.ExportSnapshotRequest{PageToken: token, PageSize: size})
		Expect(err).NotTo(HaveOccurred())
		pages++
		if pages == 1 {
			manifest = res.GetManifest()
			Expect(manifest).NotTo(BeNil())
		} else {
			Expect(res.GetManifest()).To(BeNil(), "only the first page carries the manifest")
		}
		Expect(len(res.GetItems())).To(BeNumerically("<=", size))
		items = append(items, res.GetItems()...)
		if res.GetNextPageToken() == "" {
			Expect(res.GetCompletion()).NotTo(BeNil())
			return manifest, items, res.GetCompletion(), pages
		}
		Expect(res.GetCompletion()).To(BeNil(), "only the last page carries the completion")
		token = res.GetNextPageToken()
	}
}

func rename(id string, rev int64, name string) *horizonv1.Mutation {
	return updateArea(&horizonv1.UpdateAreaMutation{AreaId: id, ExpectedRevision: rev, Patch: &horizonv1.AreaPatch{Name: name}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}})
}

var _ = Describe("An export taken while another client writes", Label(testsupport.DBLabel), func() {
	It("holds exactly the state at its watermark, on every page", func(ctx SpecContext) {
		w := newWorld(ctx)
		parent := w.area(ctx, "Parent")
		child := w.area(ctx, "Child", parent.GetId())
		rec := w.must(ctx, createRecord(interest("An interest"))).GetResources()[0].GetResource().GetRecord()
		other := w.must(ctx, createRecord(interest("Another interest"))).GetResources()[0].GetResource().GetRecord()
		finding := w.must(ctx, addContribution(rec.GetId(), "finding", "A first finding")).GetResources()[0].GetResource().GetContribution()
		decision := w.must(ctx, recordDecision("A first choice", "Spec person", rec.GetId())).GetResources()[0].GetResource().GetDecision()
		relation := w.must(ctx, createRelation("relates_to", recordRef(rec.GetId()), recordRef(other.GetId()))).GetResources()[0].GetResource().GetRelation()
		w.must(ctx, rename(child.GetId(), 1, "Child, renamed"))

		By("an export with nothing written while it runs is the reference")
		ref, want, wantDone, _ := w.export(ctx, 200, nil)

		By("an export of two items a page, with writes between every page")
		writes := 0
		manifest, got, done, pages := w.export(ctx, 2, func(page int) {
			switch {
			case page == 1:
				// Before the contributions, decisions, and relations are
				// read: what the export says of them, a supersession or a
				// retraction, must be as of the watermark, not as written
				// since.
				w.must(ctx,
					supersedeContribution(finding.GetId(), "finding", "A correction made during the export"),
					&horizonv1.Mutation{Operation: &horizonv1.Mutation_SupersedeDecision{SupersedeDecision: &horizonv1.SupersedeDecisionMutation{
						DecisionId: decision.GetId(), Replacement: &horizonv1.DecisionDraft{Choice: "A choice made during the export", AffectedRecordIds: []string{rec.GetId()}, DecisionMaker: &horizonv1.Actor{Name: "Spec person"}}}}},
					removeRelation(relation.GetId(), 1))
			case page%3 == 0:
				w.area(ctx, "Written during the export")
			case page%3 == 1:
				current := w.get(ctx, child.GetId())
				w.must(ctx, rename(child.GetId(), current.GetMeta().GetRevision(), "Renamed during the export"))
			default:
				w.must(ctx, addContribution(rec.GetId(), "observation", "Observed during the export"))
			}
			writes++
		})
		Expect(want[len(want)-1].GetChangeset()).NotTo(BeNil())
		for _, it := range want {
			if c := it.GetResource().GetContribution(); c != nil {
				Expect(c.GetSupersededById()).To(BeEmpty(), "the reference predates the supersession")
			}
		}
		Expect(pages).To(BeNumerically(">", 5))
		Expect(writes).To(Equal(pages - 1))

		Expect(manifest.GetSnapshot()).To(Equal(ref.GetSnapshot()), "nothing was written between the two exports")
		Expect(got).To(HaveLen(len(want)))
		for i := range want {
			Expect(proto.Equal(got[i], want[i])).To(BeTrue(), "item %d:\n%v\n%v", i, got[i], want[i])
		}
		Expect(proto.Equal(done, wantDone)).To(BeTrue())

		By("the writes are real, and the next export sees them")
		after, _, _, _ := w.export(ctx, 200, nil)
		Expect(after.GetSnapshot()).To(BeNumerically(">", ref.GetSnapshot()))
	})

	It("counts what it exports, and names what it leaves out", func(ctx SpecContext) {
		w := newWorld(ctx)
		a := w.area(ctx, "Kept")
		w.must(ctx, rename(a.GetId(), 1, "Kept, renamed"))
		w.must(ctx, createRecord(interest("An interest")))
		manifest, items, done, _ := w.export(ctx, 2, nil)
		Expect(manifest.GetFormatVersion()).To(BeEquivalentTo(1))
		Expect(manifest.GetExcluded()).To(ContainElement("idempotency_receipts"))
		Expect(done.GetCounts()).To(Equal(map[string]int64{
			"areas": 2, "references": 0, "records": 1, "relations": 0, "contributions": 0,
			"decisions": 0, "assessments": 0, "placements": 0, "changesets": 3,
		}))
		Expect(done.GetTotal()).To(BeEquivalentTo(len(items)))
		Expect(items[0].GetResource().GetArea().GetMeta().GetRevision()).To(BeEquivalentTo(1), "a resource's revisions, oldest first")
		Expect(items[1].GetResource().GetArea().GetName()).To(Equal("Kept, renamed"))
		Expect(items[len(items)-1].GetChangeset()).NotTo(BeNil(), "ChangeSets follow the resources")
	})

	It("refuses a page token it did not issue", func(ctx SpecContext) {
		w := newWorld(ctx)
		_, err := w.svc.ExportSnapshot(ctx, &horizonv1.ExportSnapshotRequest{PageToken: "not-a-token"})
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_PAGE_TOKEN))
	})
})
