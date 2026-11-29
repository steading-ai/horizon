package domain_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/testsupport"
	"github.com/steading-ai/horizon/internal/ulid"
)

var _ = Describe("Reordering areas without dragging", Label(testsupport.DBLabel), func() {
	It("Given root areas A, B, and C, when C is reordered before A, then ListAreas returns C, A, B and only C has a new revision", func(ctx SpecContext) {
		By("given root areas A, B, and C in that order")
		w := newWorld(ctx)
		a, b, c := w.area(ctx, "A"), w.area(ctx, "B"), w.area(ctx, "C")
		Expect(w.names(ctx, rootsOnly())).To(Equal([]string{"A", "B", "C"}))

		By("when C is reordered before A with its current revision")
		res := w.must(ctx, reorderArea(&horizonv1.ReorderAreaMutation{AreaId: c.GetId(), ExpectedRevision: 1, Position: before(a.GetId())}))

		By("then ListAreas returns C, A, B and only C has a new revision")
		Expect(w.names(ctx, rootsOnly())).To(Equal([]string{"C", "A", "B"}))
		Expect(res.GetResources()).To(HaveLen(1))
		Expect(w.get(ctx, c.GetId()).GetMeta().GetRevision()).To(Equal(int64(2)))
		Expect(w.get(ctx, a.GetId()).GetMeta().GetRevision()).To(Equal(int64(1)))
		Expect(w.get(ctx, b.GetId()).GetMeta().GetRevision()).To(Equal(int64(1)))
	})

	It("makes no revision for a reorder that leaves the order as it is", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b, c := w.area(ctx, "A"), w.area(ctx, "B"), w.area(ctx, "C")
		for _, m := range []*horizonv1.Mutation{
			reorderArea(&horizonv1.ReorderAreaMutation{AreaId: c.GetId(), ExpectedRevision: 1, Position: &horizonv1.SiblingPosition{Position: &horizonv1.SiblingPosition_End{End: &horizonv1.Unit{}}}}),
			reorderArea(&horizonv1.ReorderAreaMutation{AreaId: a.GetId(), ExpectedRevision: 1, Position: before(b.GetId())}),
			reorderArea(&horizonv1.ReorderAreaMutation{AreaId: c.GetId(), ExpectedRevision: 1, Position: after(b.GetId())}),
			moveArea(&horizonv1.MoveAreaMutation{AreaId: b.GetId(), ExpectedRevision: 1, Destination: &horizonv1.MoveAreaMutation_Root{Root: &horizonv1.Unit{}}, Position: after(a.GetId())}),
		} {
			Expect(w.must(ctx, m).GetChanged()).To(BeFalse())
		}
		Expect(w.names(ctx, rootsOnly())).To(Equal([]string{"A", "B", "C"}))
	})

	It("reports a cycle at the mutation that closed it", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b := w.area(ctx, "A"), w.area(ctx, "B")
		_, err := w.apply(ctx,
			moveArea(&horizonv1.MoveAreaMutation{AreaId: a.GetId(), ExpectedRevision: 1, Destination: under(b.GetId())}),
			moveArea(&horizonv1.MoveAreaMutation{AreaId: b.GetId(), ExpectedRevision: 1, Destination: under(a.GetId())}),
		)
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_CYCLE))
		Expect(detail(err).GetMutationIndex()).To(Equal(int32(1)))
	})

	It("places before, after, and at the end, among a parent's children only", func(ctx SpecContext) {
		w := newWorld(ctx)
		p := w.area(ctx, "Parent")
		x, y := w.area(ctx, "X", p.GetId()), w.area(ctx, "Y", p.GetId())
		other := w.area(ctx, "Other root")
		w.must(ctx, createArea(&horizonv1.CreateAreaMutation{Name: "Between", ParentId: ptr(p.GetId()), Position: after(x.GetId())}))
		w.must(ctx, createArea(&horizonv1.CreateAreaMutation{Name: "First", ParentId: ptr(p.GetId()), Position: before(x.GetId())}))
		Expect(w.names(ctx, &horizonv1.ListAreasRequest{Parent: &horizonv1.ListAreasRequest_ParentId{ParentId: p.GetId()}})).
			To(Equal([]string{"First", "X", "Between", "Y"}))

		_, err := w.apply(ctx, reorderArea(&horizonv1.ReorderAreaMutation{AreaId: y.GetId(), ExpectedRevision: 1, Position: before(other.GetId())}))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_ANCHOR), "an anchor under another parent")
		_, err = w.apply(ctx, reorderArea(&horizonv1.ReorderAreaMutation{AreaId: y.GetId(), ExpectedRevision: 1}))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_FIELD))
	})

	It("keeps order through many insertions at one place", func(ctx SpecContext) {
		w := newWorld(ctx)
		first := w.area(ctx, "0")
		last := first
		for i := range 30 {
			last = w.must(ctx, createArea(&horizonv1.CreateAreaMutation{Name: string(rune('a' + i)), Position: after(first.GetId())})).GetResources()[0].GetResource().GetArea()
		}
		names := w.names(ctx, rootsOnly())
		Expect(names[0]).To(Equal("0"))
		Expect(names[1]).To(Equal(last.GetName()), "each new area goes immediately after the first")
		Expect(names).To(HaveLen(31))
	})
})

var _ = Describe("Archiving an area", Label(testsupport.DBLabel), func() {
	It("Given an area with a child, when the parent is archived, then the child is still active and its path shows the archived ancestor", func(ctx SpecContext) {
		By("given an area with a child area")
		w := newWorld(ctx)
		parent := w.area(ctx, "Parent")
		child := w.area(ctx, "Child", parent.GetId())

		By("when the parent is archived")
		w.must(ctx, archiveArea(parent.GetId(), 1))

		By("then the child is still active and its path shows the archived ancestor")
		Expect(w.get(ctx, child.GetId()).GetArchived()).To(BeFalse())
		Expect(w.get(ctx, child.GetId()).GetMeta().GetRevision()).To(Equal(int64(1)), "nothing cascades")
		res, err := w.svc.ListAreas(ctx, &horizonv1.ListAreasRequest{})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.GetArchivedExcluded()).To(BeTrue())
		Expect(res.GetAreas()).To(HaveLen(1))
		entry := res.GetAreas()[0]
		Expect(entry.GetArea().GetId()).To(Equal(child.GetId()))
		Expect(entry.GetArchivedAncestor()).To(BeTrue())
		Expect(entry.GetAncestorIds()).To(Equal([]string{parent.GetId()}))

		By("and the archived parent is listed on request, and restorable")
		Expect(w.names(ctx, &horizonv1.ListAreasRequest{Archive: horizonv1.ArchiveFilter_ARCHIVE_FILTER_ONLY})).To(Equal([]string{"Parent"}))
		w.must(ctx, restoreArea(parent.GetId(), 2))
		Expect(w.names(ctx, &horizonv1.ListAreasRequest{})).To(Equal([]string{"Parent", "Child"}))
	})
})

var _ = Describe("Moving and renaming an area", Label(testsupport.DBLabel), func() {
	It("keeps its identity, its external keys, and its children", func(ctx SpecContext) {
		w := newWorld(ctx)
		a := w.must(ctx, createArea(&horizonv1.CreateAreaMutation{Name: "Writing", ExternalKeys: []*horizonv1.ExternalKey{{Namespace: "spec", Key: "writing"}}})).
			GetResources()[0].GetResource().GetArea()
		child := w.area(ctx, "Drafts", a.GetId())
		home := w.area(ctx, "Home")
		w.must(ctx,
			moveArea(&horizonv1.MoveAreaMutation{AreaId: a.GetId(), ExpectedRevision: 1, Destination: under(home.GetId())}),
			updateArea(&horizonv1.UpdateAreaMutation{AreaId: a.GetId(), ExpectedRevision: 1, Patch: &horizonv1.AreaPatch{Name: "Prose"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}}),
		)
		got := w.get(ctx, a.GetId())
		Expect(got.GetName()).To(Equal("Prose"))
		Expect(got.GetParentId()).To(Equal(home.GetId()))
		Expect(got.GetMeta().GetUri()).To(Equal(a.GetMeta().GetUri()))
		Expect(got.GetExternalKeys()).To(HaveLen(1))
		Expect(w.get(ctx, child.GetId()).GetParentId()).To(Equal(a.GetId()))
		Expect(w.names(ctx, &horizonv1.ListAreasRequest{})).To(Equal([]string{"Home", "Prose", "Drafts"}))

		By("and moving it back to the root is an explicit choice")
		w.must(ctx, moveArea(&horizonv1.MoveAreaMutation{AreaId: a.GetId(), ExpectedRevision: 2, Destination: &horizonv1.MoveAreaMutation_Root{Root: &horizonv1.Unit{}}}))
		Expect(w.get(ctx, a.GetId()).ParentId).To(BeNil())
	})

	It("refuses a move under itself or a descendant as a cycle", func(ctx SpecContext) {
		w := newWorld(ctx)
		a := w.area(ctx, "A")
		b := w.area(ctx, "B", a.GetId())
		_, err := w.apply(ctx, moveArea(&horizonv1.MoveAreaMutation{AreaId: a.GetId(), ExpectedRevision: 1, Destination: under(b.GetId())}))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_CYCLE))
		_, err = w.apply(ctx, moveArea(&horizonv1.MoveAreaMutation{AreaId: a.GetId(), ExpectedRevision: 1, Destination: under(a.GetId())}))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_CYCLE))
	})
})

var _ = Describe("An area update", Label(testsupport.DBLabel), func() {
	DescribeTable("refuses masks it cannot apply",
		func(ctx SpecContext, update, clear []string) {
			w := newWorld(ctx)
			a := w.area(ctx, "A")
			_, err := w.apply(ctx, updateArea(&horizonv1.UpdateAreaMutation{AreaId: a.GetId(), ExpectedRevision: 1,
				Patch: &horizonv1.AreaPatch{Name: "N"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: update}, ClearMask: &fieldmaskpb.FieldMask{Paths: clear}}))
			Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_MASK))
		},
		Entry("an unknown path", []string{"colour"}, nil),
		Entry("a required field cleared", nil, []string{"name"}),
		Entry("one path in both masks", []string{"description"}, []string{"description"}),
		Entry("no path at all", nil, nil),
	)

	It("assigns an explicit empty value through the update mask, and clears through the clear mask", func(ctx SpecContext) {
		w := newWorld(ctx)
		a := w.must(ctx, createArea(&horizonv1.CreateAreaMutation{Name: "A", Description: "first"})).GetResources()[0].GetResource().GetArea()
		w.must(ctx, updateArea(&horizonv1.UpdateAreaMutation{AreaId: a.GetId(), ExpectedRevision: 1,
			Patch: &horizonv1.AreaPatch{Name: "B"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}}))
		Expect(w.get(ctx, a.GetId()).GetDescription()).To(Equal("first"), "a field outside the masks is unchanged")
		w.must(ctx, updateArea(&horizonv1.UpdateAreaMutation{AreaId: a.GetId(), ExpectedRevision: 2, ClearMask: &fieldmaskpb.FieldMask{Paths: []string{"description"}}}))
		Expect(w.get(ctx, a.GetId()).GetDescription()).To(BeEmpty())
	})
})

var _ = Describe("External keys", Label(testsupport.DBLabel), func() {
	It("are unique per type and namespace, and find the resource holding them", func(ctx SpecContext) {
		w := newWorld(ctx)
		key := &horizonv1.ExternalKey{Namespace: "horizon.demo.v1", Key: "area-writing"}
		a := w.must(ctx, createArea(&horizonv1.CreateAreaMutation{Name: "Writing", ExternalKeys: []*horizonv1.ExternalKey{key}})).GetResources()[0].GetResource().GetArea()
		_, err := w.apply(ctx, createArea(&horizonv1.CreateAreaMutation{Name: "Again", ExternalKeys: []*horizonv1.ExternalKey{key}}))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_DUPLICATE_EXTERNAL_KEY))
		Expect(detail(err).GetResource().GetId()).To(Equal(a.GetId()))
		_, err = w.apply(ctx, createArea(&horizonv1.CreateAreaMutation{Name: "One"}), createArea(&horizonv1.CreateAreaMutation{Name: "Two", ExternalKeys: []*horizonv1.ExternalKey{{Namespace: "n", Key: "k"}}}),
			createArea(&horizonv1.CreateAreaMutation{Name: "Three", ExternalKeys: []*horizonv1.ExternalKey{{Namespace: "n", Key: "k"}}}))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_DUPLICATE_EXTERNAL_KEY), "within one ChangeSet too")

		found, err := w.svc.LookupExternalKey(ctx, &horizonv1.LookupExternalKeyRequest{Type: horizonv1.ResourceType_RESOURCE_TYPE_AREA, Namespace: key.GetNamespace(), Key: key.GetKey()})
		Expect(err).NotTo(HaveOccurred())
		Expect(found.GetResource().GetArea().GetId()).To(Equal(a.GetId()))
		_, err = w.svc.LookupExternalKey(ctx, &horizonv1.LookupExternalKeyRequest{Type: horizonv1.ResourceType_RESOURCE_TYPE_AREA, Namespace: "nope", Key: "nope"})
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_NOT_FOUND))
	})
})

var _ = Describe("Reading a resource", Label(testsupport.DBLabel), func() {
	It("finds it by URI, at a revision, and as of a snapshot, and refuses another instance's URI", func(ctx SpecContext) {
		w := newWorld(ctx)
		a := w.area(ctx, "First name")
		snap, err := w.svc.GetChangeHead(ctx, &horizonv1.GetChangeHeadRequest{})
		Expect(err).NotTo(HaveOccurred())
		w.must(ctx, updateArea(&horizonv1.UpdateAreaMutation{AreaId: a.GetId(), ExpectedRevision: 1, Patch: &horizonv1.AreaPatch{Name: "Second name"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}}))

		byURI, err := w.svc.GetResource(ctx, &horizonv1.GetResourceRequest{Selector: &horizonv1.GetResourceRequest_Uri{Uri: a.GetMeta().GetUri()}})
		Expect(err).NotTo(HaveOccurred())
		Expect(byURI.GetResource().GetArea().GetName()).To(Equal("Second name"))

		rev := int64(1)
		atRev, err := w.svc.GetResource(ctx, &horizonv1.GetResourceRequest{Selector: &horizonv1.GetResourceRequest_Uri{Uri: a.GetMeta().GetUri()}, Revision: &rev})
		Expect(err).NotTo(HaveOccurred())
		Expect(atRev.GetResource().GetArea().GetName()).To(Equal("First name"))

		seq := snap.GetCursor()
		atSnap, err := w.svc.GetResource(ctx, &horizonv1.GetResourceRequest{Selector: &horizonv1.GetResourceRequest_Uri{Uri: a.GetMeta().GetUri()}, Snapshot: &seq})
		Expect(err).NotTo(HaveOccurred())
		Expect(atSnap.GetResource().GetArea().GetName()).To(Equal("First name"))
		Expect(atSnap.GetSnapshot().GetWatermark()).To(Equal(seq))

		foreign := "horizon:" + ulid.New() + "/area/" + a.GetId()
		_, err = w.svc.GetResource(ctx, &horizonv1.GetResourceRequest{Selector: &horizonv1.GetResourceRequest_Uri{Uri: foreign}})
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_FOREIGN_INSTANCE))
		_, err = w.svc.GetResource(ctx, &horizonv1.GetResourceRequest{Selector: &horizonv1.GetResourceRequest_Ref{Ref: &horizonv1.ResourceRef{Type: horizonv1.ResourceType_RESOURCE_TYPE_AREA, Id: ulid.New()}}})
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_NOT_FOUND))
	})

	It("records its history: before and after each revision, with the writer, client, and ChangeSet", func(ctx SpecContext) {
		w := newWorld(ctx)
		parent := w.area(ctx, "Parent")
		a := w.area(ctx, "A")
		w.must(ctx, moveArea(&horizonv1.MoveAreaMutation{AreaId: a.GetId(), ExpectedRevision: 1, Destination: under(parent.GetId())}))
		res, err := w.svc.GetResourceHistory(ctx, &horizonv1.GetResourceHistoryRequest{Ref: &horizonv1.ResourceRef{Type: horizonv1.ResourceType_RESOURCE_TYPE_AREA, Id: a.GetId()}})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.GetEntries()).To(HaveLen(2))
		latest := res.GetEntries()[0]
		Expect(latest.GetRevision()).To(Equal(int64(2)))
		Expect(latest.GetBefore().GetArea().ParentId).To(BeNil())
		Expect(latest.GetAfter().GetArea().GetParentId()).To(Equal(parent.GetId()))
		Expect(latest.GetChangedFields()).To(ConsistOf("parent_id", "rank"))
		Expect(latest.GetChangeset().GetWriter().GetId()).To(Equal(w.caller.PrincipalID))
		Expect(latest.GetChangeset().GetClient().GetKind()).To(Equal(horizonv1.ClientKind_CLIENT_KIND_CLI))
		Expect(latest.GetChangeset().GetIdentityScheme()).To(Equal("unix"))
		Expect(latest.GetChangeset().GetProcedure()).To(Equal("ApplyChangeSet"))
		Expect(res.GetEntries()[1].GetBefore()).To(BeNil(), "revision 1 has no before")

		links, err := w.svc.GetResource(ctx, &horizonv1.GetResourceRequest{Selector: &horizonv1.GetResourceRequest_Ref{Ref: &horizonv1.ResourceRef{Type: horizonv1.ResourceType_RESOURCE_TYPE_AREA, Id: a.GetId()}}})
		Expect(err).NotTo(HaveOccurred())
		Expect(links.GetLinks()).To(HaveLen(1))
		Expect(links.GetLinks()[0].GetStructural()).To(Equal(horizonv1.StructuralKind_STRUCTURAL_KIND_AREA_PARENT))
	})
})

var _ = Describe("Listing areas", Label(testsupport.DBLabel), func() {
	It("pages through one snapshot while another client edits", func(ctx SpecContext) {
		w := newWorld(ctx)
		for _, n := range []string{"A", "B", "C", "D", "E"} {
			w.area(ctx, n)
		}
		first, err := w.svc.ListAreas(ctx, &horizonv1.ListAreasRequest{PageSize: 2})
		Expect(err).NotTo(HaveOccurred())
		Expect(first.GetAreas()).To(HaveLen(2))
		Expect(first.GetNextPageToken()).NotTo(BeEmpty())

		By("when another client inserts before the next page, moves an area of it to the front, and renames one")
		page2, err := w.svc.ListAreas(ctx, &horizonv1.ListAreasRequest{})
		Expect(err).NotTo(HaveOccurred())
		c, d := page2.GetAreas()[2].GetArea(), page2.GetAreas()[3].GetArea()
		w.must(ctx, createArea(&horizonv1.CreateAreaMutation{Name: "Inserted", Position: before(c.GetId())}))
		w.must(ctx, reorderArea(&horizonv1.ReorderAreaMutation{AreaId: d.GetId(), ExpectedRevision: 1, Position: before(first.GetAreas()[0].GetArea().GetId())}))
		w.must(ctx, updateArea(&horizonv1.UpdateAreaMutation{AreaId: c.GetId(), ExpectedRevision: 1, Patch: &horizonv1.AreaPatch{Name: "Renamed"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}}))
		Expect(w.names(ctx, &horizonv1.ListAreasRequest{})).To(Equal([]string{"D", "A", "B", "Inserted", "Renamed", "E"}), "the edits did move the current order")

		var names []string
		for _, e := range first.GetAreas() {
			names = append(names, e.GetArea().GetName())
		}
		token := first.GetNextPageToken()
		for token != "" {
			page, err := w.svc.ListAreas(ctx, &horizonv1.ListAreasRequest{PageSize: 2, PageToken: token})
			Expect(err).NotTo(HaveOccurred())
			Expect(page.GetSnapshot().GetWatermark()).To(Equal(first.GetSnapshot().GetWatermark()))
			for _, e := range page.GetAreas() {
				names = append(names, e.GetArea().GetName())
			}
			token = page.GetNextPageToken()
		}
		Expect(names).To(Equal([]string{"A", "B", "C", "D", "E"}), "later pages see the first page's snapshot")

		_, err = w.svc.ListAreas(ctx, &horizonv1.ListAreasRequest{PageSize: 2, PageToken: first.GetNextPageToken(), Archive: horizonv1.ArchiveFilter_ARCHIVE_FILTER_INCLUDE})
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_PAGE_TOKEN), "a token continues only its own query")
		_, err = w.svc.ListAreas(ctx, &horizonv1.ListAreasRequest{PageSize: 500})
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_LIMIT_EXCEEDED))
	})
})

var _ = Describe("A cycle closed in a ChangeSet that also moves an area leading into it", Label(testsupport.DBLabel), func() {
	It("is reported at the mutation that closed the cycle, not the later one off it", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b := w.area(ctx, "A"), w.area(ctx, "B")
		c := w.area(ctx, "C")
		_, err := w.apply(ctx,
			moveArea(&horizonv1.MoveAreaMutation{AreaId: c.GetId(), ExpectedRevision: 1, Destination: under(a.GetId())}),
			moveArea(&horizonv1.MoveAreaMutation{AreaId: a.GetId(), ExpectedRevision: 1, Destination: under(b.GetId())}),
			moveArea(&horizonv1.MoveAreaMutation{AreaId: b.GetId(), ExpectedRevision: 1, Destination: under(a.GetId())}),
			updateArea(&horizonv1.UpdateAreaMutation{AreaId: c.GetId(), ExpectedRevision: 1, Patch: &horizonv1.AreaPatch{Name: "C, renamed"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}}),
		)
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_CYCLE))
		Expect(detail(err).GetMutationIndex()).To(Equal(int32(2)), "C leads into the cycle and was touched last, at 3, but did not close it")
	})
})

var _ = Describe("Creating an area and placing it in the same ChangeSet", Label(testsupport.DBLabel), func() {
	It("is allowed when the creation left its position to the default", func(ctx SpecContext) {
		w := newWorld(ctx)
		a := w.area(ctx, "A")
		res := w.must(ctx,
			createArea(&horizonv1.CreateAreaMutation{Name: "New", Alias: "n"}),
			reorderArea(&horizonv1.ReorderAreaMutation{AreaId: "n", Position: before(a.GetId())}),
		)
		Expect(res.GetChanged()).To(BeTrue())
		Expect(w.names(ctx, rootsOnly())).To(Equal([]string{"New", "A"}))
	})
})
