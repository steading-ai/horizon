package domain_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/domain"
	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("One outcome, three placements", Label(testsupport.DBLabel), func() {
	It("shows a child area with no placement the global fallback", func(ctx SpecContext) {
		w := newWorld(ctx)
		steading := w.area(ctx, "Steading")
		writing := w.area(ctx, "Writing")
		community := w.area(ctx, "Community", steading.GetId())
		o := outcome("Shared goal", "x")
		o.AreaIds = []string{writing.GetId(), community.GetId()}
		goal := w.record(ctx, o)

		By("given an outcome placed Later globally, Now in Writing, and Next in Steading")
		w.place(ctx, goal.GetId(), "", "Later")
		w.place(ctx, goal.GetId(), writing.GetId(), "Now")
		w.place(ctx, goal.GetId(), steading.GetId(), "Next")

		By("when the roadmap is read for Community, a child of Steading with no placement for it")
		e := w.entry(ctx, areaScope(community.GetId(), false), goal.GetId())

		By("then the outcome shows Later, from the global fallback")
		Expect(e.GetPlacement().GetHorizon()).To(Equal("Later"))
		Expect(e.GetSource()).To(Equal(horizonv1.PlacementSource_PLACEMENT_SOURCE_GLOBAL_FALLBACK))

		Expect(w.entry(ctx, areaScope(writing.GetId(), false), goal.GetId()).GetPlacement().GetHorizon()).To(Equal("Now"))
		parent := w.entry(ctx, areaScope(steading.GetId(), true), goal.GetId())
		Expect(parent.GetPlacement().GetHorizon()).To(Equal("Next"), "a parent view with descendants uses the parent's placement")
		Expect(parent.GetSource()).To(Equal(horizonv1.PlacementSource_PLACEMENT_SOURCE_EXACT))
		Expect(w.entry(ctx, nil, goal.GetId()).GetPlacement().GetHorizon()).To(Equal("Later"))
	})
})

var _ = Describe("Resetting an override reveals the fallback", Label(testsupport.DBLabel), func() {
	It("shows the global placement once the area's is removed", func(ctx SpecContext) {
		w := newWorld(ctx)
		area := w.area(ctx, "Area")
		o := outcome("Goal", "x")
		o.AreaIds = []string{area.GetId()}
		goal := w.record(ctx, o)
		w.place(ctx, goal.GetId(), "", "Next")
		By("given an area placement overriding a global one")
		override := w.place(ctx, goal.GetId(), area.GetId(), "Now")
		Expect(w.entry(ctx, areaScope(area.GetId(), false), goal.GetId()).GetSource()).To(Equal(horizonv1.PlacementSource_PLACEMENT_SOURCE_EXACT))

		By("when the area placement is removed")
		w.must(ctx, unplace(override))

		By("then the area's roadmap shows the global placement")
		e := w.entry(ctx, areaScope(area.GetId(), false), goal.GetId())
		Expect(e.GetSource()).To(Equal(horizonv1.PlacementSource_PLACEMENT_SOURCE_GLOBAL_FALLBACK))
		Expect(e.GetPlacement().GetHorizon()).To(Equal("Next"))
	})
})

var _ = Describe("Scoped roadmaps", Label(testsupport.DBLabel), func() {
	It("show the global fallback where an area has no override, and an override changes only its area", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b := w.area(ctx, "A"), w.area(ctx, "B")
		o := outcome("Goal", "x")
		o.AreaIds = []string{a.GetId(), b.GetId()}
		goal := w.record(ctx, o)
		w.place(ctx, goal.GetId(), "", "Next")
		Expect(w.entry(ctx, areaScope(a.GetId(), false), goal.GetId()).GetSource()).To(Equal(horizonv1.PlacementSource_PLACEMENT_SOURCE_GLOBAL_FALLBACK))

		w.place(ctx, goal.GetId(), a.GetId(), "Now")
		Expect(w.entry(ctx, areaScope(a.GetId(), false), goal.GetId()).GetPlacement().GetHorizon()).To(Equal("Now"))
		Expect(w.entry(ctx, areaScope(b.GetId(), false), goal.GetId()).GetPlacement().GetHorizon()).To(Equal("Next"))
		Expect(w.entry(ctx, nil, goal.GetId()).GetPlacement().GetHorizon()).To(Equal("Next"))
	})

	It("never inherit a parent's placement into a child, nor merge children's ranks into a parent", func(ctx SpecContext) {
		w := newWorld(ctx)
		parent := w.area(ctx, "Parent")
		child := w.area(ctx, "Child", parent.GetId())
		inChild := func(title string) *horizonv1.Record {
			o := outcome(title, "x")
			o.AreaIds = []string{child.GetId()}
			return w.record(ctx, o)
		}
		first, second := inChild("First"), inChild("Second")
		w.place(ctx, first.GetId(), parent.GetId(), "Now")
		Expect(w.entry(ctx, areaScope(child.GetId(), false), first.GetId()).GetSource()).To(Equal(horizonv1.PlacementSource_PLACEMENT_SOURCE_UNSCHEDULED), "the child does not inherit")

		w.place(ctx, second.GetId(), child.GetId(), "Now")
		w.place(ctx, first.GetId(), child.GetId(), "Later")
		view := w.roadmap(ctx, areaScope(parent.GetId(), true))
		Expect(view).To(HaveLen(2), "each subject once")
		Expect(view[0].GetSubject().GetId()).To(Equal(first.GetId()), "the parent's own placement comes first")
		Expect(view[0].GetSource()).To(Equal(horizonv1.PlacementSource_PLACEMENT_SOURCE_EXACT))
		Expect(view[1].GetSource()).To(Equal(horizonv1.PlacementSource_PLACEMENT_SOURCE_UNSCHEDULED), "the child's placement is not merged in")
	})

	It("order pinned first, then the scope's own placements, then fallbacks, then unscheduled, with sequencing links", func(ctx SpecContext) {
		w := newWorld(ctx)
		area := w.area(ctx, "Area")
		in := func(title string, s bool) *horizonv1.Record {
			r := outcome(title, "x")
			if s {
				r = strategy(title)
			}
			r.AreaIds = []string{area.GetId()}
			return w.record(ctx, r)
		}
		fallback, own, pinned, loose, how := in("Fallback", false), in("Own", false), in("Pinned", false), in("Loose", false), in("How", true)
		w.place(ctx, fallback.GetId(), "", "Next")
		w.place(ctx, own.GetId(), area.GetId(), "Now")
		p := w.place(ctx, pinned.GetId(), area.GetId(), "Later")
		w.must(ctx, &horizonv1.Mutation{Operation: &horizonv1.Mutation_SetPlanningPlacement{SetPlanningPlacement: &horizonv1.SetPlanningPlacementMutation{
			SubjectId: pinned.GetId(), Scope: areaPlacement(area.GetId()), Precondition: &horizonv1.SetPlanningPlacementMutation_ExpectedRevision{ExpectedRevision: p.GetMeta().GetRevision()},
			Horizon: ptr("Later"), Pinned: true}}})
		w.must(ctx, createRelation("precedes", recordRef(own.GetId()), recordRef(fallback.GetId())), createRelation("advances", recordRef(how.GetId()), recordRef(own.GetId())))

		var titles []string
		for _, e := range w.roadmap(ctx, areaScope(area.GetId(), false)) {
			titles = append(titles, e.GetSubject().GetTitle())
		}
		Expect(titles).To(Equal([]string{"Pinned", "Own", "Fallback", "Loose", "How"}))
		_ = loose

		res, err := w.svc.GetRoadmap(ctx, &horizonv1.GetRoadmapRequest{Scope: areaScope(area.GetId(), false)})
		Expect(err).NotTo(HaveOccurred())
		var kinds []horizonv1.RelationKind
		for _, l := range res.GetSequencing() {
			kinds = append(kinds, l.GetRelation())
		}
		Expect(kinds).To(ConsistOf(horizonv1.RelationKind_RELATION_KIND_PRECEDES, horizonv1.RelationKind_RELATION_KIND_ADVANCES))
		Expect(w.roadmap(ctx, areaScope(area.GetId(), false))[0].GetSubject().GetOutcome().GetDesiredCondition()).To(Equal("x"), "subjects carry their content")

		_, err = w.svc.GetRoadmap(ctx, &horizonv1.GetRoadmapRequest{Scope: &horizonv1.Scope{Scope: &horizonv1.Scope_Unassigned{Unassigned: &horizonv1.Unit{}}}})
		Expect(detail(err).GetFieldPath()).To(Equal("scope.unassigned"))
	})
})

var _ = Describe("Placement validity", Label(testsupport.DBLabel), func() {
	It("refuses removing a membership an area placement depends on unless the same ChangeSet removes or rehomes it, listing the placements", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b := w.area(ctx, "A"), w.area(ctx, "B")
		o := outcome("Goal", "x")
		o.AreaIds = []string{a.GetId()}
		goal := w.record(ctx, o)
		pl := w.place(ctx, goal.GetId(), a.GetId(), "Now")

		_, err := w.apply(ctx, setAreas(goal.GetId(), 1, b.GetId()))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_PLACEMENT))
		Expect(detail(err).GetAffected()).To(ConsistOf(HaveField("Id", pl.GetId())))
		Expect(detail(err).GetMutationIndex()).To(Equal(int32(0)))

		By("rehoming the placement in the same ChangeSet")
		res := w.must(ctx, setAreas(goal.GetId(), 1, b.GetId()), unplace(pl),
			&horizonv1.Mutation{Operation: &horizonv1.Mutation_SetPlanningPlacement{SetPlanningPlacement: &horizonv1.SetPlanningPlacementMutation{
				SubjectId: goal.GetId(), Scope: areaPlacement(b.GetId()), Precondition: &horizonv1.SetPlanningPlacementMutation_CreateIfAbsent{CreateIfAbsent: &horizonv1.Unit{}}, Horizon: ptr("Now")}}})
		Expect(res.GetChanged()).To(BeTrue())
		Expect(w.entry(ctx, areaScope(b.GetId(), false), goal.GetId()).GetSource()).To(Equal(horizonv1.PlacementSource_PLACEMENT_SOURCE_EXACT))
	})

	It("refuses an area move that strands a placement, and a placement outside its subject's areas", func(ctx SpecContext) {
		w := newWorld(ctx)
		parent, other := w.area(ctx, "Parent"), w.area(ctx, "Other")
		child := w.area(ctx, "Child", parent.GetId())
		o := outcome("Goal", "x")
		o.AreaIds = []string{child.GetId()}
		goal := w.record(ctx, o)
		pl := w.place(ctx, goal.GetId(), parent.GetId(), "Now")

		_, err := w.apply(ctx, moveArea(&horizonv1.MoveAreaMutation{AreaId: child.GetId(), ExpectedRevision: 1, Destination: under(other.GetId())}))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_PLACEMENT))
		Expect(detail(err).GetAffected()[0].GetId()).To(Equal(pl.GetId()))

		_, err = w.apply(ctx, placeIn(goal.GetId(), other.GetId(), "Now"))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_PLACEMENT))
		_, err = w.apply(ctx, placeIn(w.record(ctx, interest("Not plannable")).GetId(), "", "Now"))
		Expect(detail(err).GetFieldPath()).To(Equal("subject_id"))
	})
})

var _ = Describe("Placement writes", Label(testsupport.DBLabel), func() {
	It("need an expected revision or create_if_absent, refuse a second placement in a scope, and never take a rank", func(ctx SpecContext) {
		w := newWorld(ctx)
		goal := w.record(ctx, outcome("Goal", "x"))
		_, err := w.apply(ctx, &horizonv1.Mutation{Operation: &horizonv1.Mutation_SetPlanningPlacement{SetPlanningPlacement: &horizonv1.SetPlanningPlacementMutation{
			SubjectId: goal.GetId(), Scope: globalPlacement()}}})
		Expect(detail(err).GetFieldPath()).To(Equal("precondition"))
		first := w.place(ctx, goal.GetId(), "", "Now")
		_, err = w.apply(ctx, placeIn(goal.GetId(), "", "Next"))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_DUPLICATE_PLACEMENT))
		Expect(detail(err).GetResource().GetId()).To(Equal(first.GetId()))

		Expect((&horizonv1.SetPlanningPlacementMutation{}).ProtoReflect().Descriptor().Fields().ByName("rank")).To(BeNil(), "callers can never supply a rank")
	})

	It("reorder, and the order persists for another client", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b, c := w.record(ctx, outcome("A", "x")), w.record(ctx, outcome("B", "x")), w.record(ctx, outcome("C", "x"))
		pa := w.place(ctx, a.GetId(), "", "Now")
		w.place(ctx, b.GetId(), "", "Now")
		pc := w.place(ctx, c.GetId(), "", "Now")
		w.must(ctx, &horizonv1.Mutation{Operation: &horizonv1.Mutation_SetPlanningPlacement{SetPlanningPlacement: &horizonv1.SetPlanningPlacementMutation{
			SubjectId: c.GetId(), Scope: globalPlacement(), Precondition: &horizonv1.SetPlanningPlacementMutation_ExpectedRevision{ExpectedRevision: pc.GetMeta().GetRevision()},
			Horizon: ptr("Now"), Position: before(pa.GetId())}}})

		other := domain.New(w.store, "0.0.0-spec")
		res, err := other.GetRoadmap(ctx, &horizonv1.GetRoadmapRequest{})
		Expect(err).NotTo(HaveOccurred())
		var titles []string
		for _, e := range res.GetEntries() {
			titles = append(titles, e.GetSubject().GetTitle())
		}
		Expect(titles).To(Equal([]string{"C", "A", "B"}))
	})

	It("create no commitment and change no record, state, or date", func(ctx SpecContext) {
		w := newWorld(ctx)
		o := inState(outcome("Goal", "x"), "pursuing")
		o.GetOutcome().TargetDate = ptr("2027-06-01")
		goal := w.record(ctx, o)
		p := w.place(ctx, goal.GetId(), "", "Now")
		w.must(ctx, unplace(p))
		got := w.getRecord(ctx, goal.GetId())
		Expect(got.GetMeta().GetRevision()).To(Equal(int64(1)))
		Expect(state(got)).To(Equal("pursuing"))
		Expect(got.GetOutcome().GetTargetDate()).To(Equal("2027-06-01"))
		Expect(w.titles(ctx, &horizonv1.ListRecordsRequest{Kinds: []horizonv1.RecordKind{horizonv1.RecordKind_RECORD_KIND_COMMITMENT}})).To(BeEmpty())
	})
})

// place creates a placement of subject in area, or globally for "".
func (w world) place(ctx context.Context, subject, area, horizon string) *horizonv1.PlanningPlacement {
	GinkgoHelper()
	return w.must(ctx, placeIn(subject, area, horizon)).GetResources()[0].GetResource().GetPlacement()
}

func (w world) roadmap(ctx context.Context, scope *horizonv1.Scope) []*horizonv1.RoadmapEntry {
	GinkgoHelper()
	res, err := w.svc.GetRoadmap(ctx, &horizonv1.GetRoadmapRequest{Scope: scope})
	Expect(err).NotTo(HaveOccurred())
	return res.GetEntries()
}

// entry is subject's entry on a scope's roadmap.
func (w world) entry(ctx context.Context, scope *horizonv1.Scope, subject string) *horizonv1.RoadmapEntry {
	GinkgoHelper()
	for _, e := range w.roadmap(ctx, scope) {
		if e.GetSubject().GetId() == subject {
			return e
		}
	}
	Fail("subject " + subject + " is not on the roadmap")
	return nil
}

func globalPlacement() *horizonv1.PlacementScope {
	return &horizonv1.PlacementScope{Scope: &horizonv1.PlacementScope_Global{Global: &horizonv1.Unit{}}}
}

func areaPlacement(id string) *horizonv1.PlacementScope {
	return &horizonv1.PlacementScope{Scope: &horizonv1.PlacementScope_AreaId{AreaId: id}}
}

func placeIn(subject, area, horizon string) *horizonv1.Mutation {
	scope := globalPlacement()
	if area != "" {
		scope = areaPlacement(area)
	}
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_SetPlanningPlacement{SetPlanningPlacement: &horizonv1.SetPlanningPlacementMutation{
		SubjectId: subject, Scope: scope, Precondition: &horizonv1.SetPlanningPlacementMutation_CreateIfAbsent{CreateIfAbsent: &horizonv1.Unit{}}, Horizon: &horizon}}}
}

// unplace removes a placement at its revision as read.
func unplace(pl *horizonv1.PlanningPlacement) *horizonv1.Mutation {
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_RemovePlanningPlacement{RemovePlanningPlacement: &horizonv1.RemovePlanningPlacementMutation{PlacementId: pl.GetId(), ExpectedRevision: pl.GetMeta().GetRevision()}}}
}

var _ = Describe("Roadmap review cases", Label(testsupport.DBLabel), func() {
	It("blame a stranded placement on the mutation that stranded it, not an unrelated one", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b := w.area(ctx, "A"), w.area(ctx, "B")
		o := outcome("Goal", "x")
		o.AreaIds = []string{a.GetId()}
		goal := w.record(ctx, o)
		w.place(ctx, goal.GetId(), a.GetId(), "Now")
		_, err := w.apply(ctx, setAreas(goal.GetId(), 1, b.GetId()), createArea(&horizonv1.CreateAreaMutation{Name: "Unrelated"}))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_PLACEMENT))
		Expect(detail(err).GetMutationIndex()).To(Equal(int32(0)))
	})

	It("place a subject created in the same ChangeSet, in its area, and remove and re-place in one ChangeSet", func(ctx SpecContext) {
		w := newWorld(ctx)
		area := w.area(ctx, "Area")
		o := outcome("Fresh", "x")
		o.AreaIds = []string{area.GetId()}
		w.must(ctx, placeIn("fresh", area.GetId(), "Now"),
			&horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRecord{CreateRecord: &horizonv1.CreateRecordMutation{Alias: "fresh", Record: o}}})
		e := w.roadmap(ctx, areaScope(area.GetId(), false))[0]
		Expect(e.GetSource()).To(Equal(horizonv1.PlacementSource_PLACEMENT_SOURCE_EXACT))
		w.must(ctx, unplace(e.GetPlacement()), placeIn(e.GetSubject().GetId(), area.GetId(), "Next"))
		again := w.roadmap(ctx, areaScope(area.GetId(), false))[0]
		Expect(again.GetPlacement().GetHorizon()).To(Equal("Next"))
		Expect(again.GetPlacement().GetId()).NotTo(Equal(e.GetPlacement().GetId()))
	})

	It("filter by kind and archive status, and page at one snapshot", func(ctx SpecContext) {
		w := newWorld(ctx)
		o1, o2, s := w.record(ctx, outcome("O1", "x")), w.record(ctx, outcome("O2", "x")), w.record(ctx, strategy("S"))
		w.place(ctx, o1.GetId(), "", "Now")
		w.must(ctx, &horizonv1.Mutation{Operation: &horizonv1.Mutation_ArchiveRecord{ArchiveRecord: &horizonv1.ArchiveRecordMutation{RecordId: o2.GetId(), ExpectedRevision: 1}}})
		titles := func(req *horizonv1.GetRoadmapRequest) []string {
			res, err := w.svc.GetRoadmap(ctx, req)
			Expect(err).NotTo(HaveOccurred())
			out := []string{}
			for _, e := range res.GetEntries() {
				out = append(out, e.GetSubject().GetTitle())
			}
			return out
		}
		Expect(titles(&horizonv1.GetRoadmapRequest{})).To(Equal([]string{"O1", "S"}))
		Expect(titles(&horizonv1.GetRoadmapRequest{Kinds: []horizonv1.RecordKind{horizonv1.RecordKind_RECORD_KIND_STRATEGY}})).To(Equal([]string{"S"}))
		Expect(titles(&horizonv1.GetRoadmapRequest{Archive: horizonv1.ArchiveFilter_ARCHIVE_FILTER_INCLUDE})).To(Equal([]string{"O1", "O2", "S"}))
		_ = s

		first, err := w.svc.GetRoadmap(ctx, &horizonv1.GetRoadmapRequest{PageSize: 1})
		Expect(err).NotTo(HaveOccurred())
		w.record(ctx, outcome("Later arrival", "x"))
		second, err := w.svc.GetRoadmap(ctx, &horizonv1.GetRoadmapRequest{PageSize: 1, PageToken: first.GetNextPageToken()})
		Expect(err).NotTo(HaveOccurred())
		Expect(second.GetEntries()[0].GetSubject().GetTitle()).To(Equal("S"))
		Expect(second.GetNextPageToken()).To(BeEmpty(), "the later arrival is past the first page's snapshot")
	})

	It("change no record when a placement is reordered or relabelled", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b := w.record(ctx, outcome("A", "x")), w.record(ctx, outcome("B", "x"))
		pa := w.place(ctx, a.GetId(), "", "Now")
		pb := w.place(ctx, b.GetId(), "", "Now")
		w.must(ctx, &horizonv1.Mutation{Operation: &horizonv1.Mutation_SetPlanningPlacement{SetPlanningPlacement: &horizonv1.SetPlanningPlacementMutation{
			SubjectId: b.GetId(), Scope: globalPlacement(), Precondition: &horizonv1.SetPlanningPlacementMutation_ExpectedRevision{ExpectedRevision: pb.GetMeta().GetRevision()},
			Horizon: ptr("Later"), Position: before(pa.GetId())}}})
		for _, r := range []*horizonv1.Record{a, b} {
			Expect(w.getRecord(ctx, r.GetId()).GetMeta().GetRevision()).To(Equal(int64(1)))
		}
	})
})
