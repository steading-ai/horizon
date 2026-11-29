package domain_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/testsupport"
)

// endpointTable is docs/domain-model.md §8, written out independently of
// the implementation, over the endpoints that exist so far: the six record
// kinds and references. "record" allows any kind.
var endpointTable = map[string][2][]string{
	"relates_to": {{"record"}, {"record"}},
	"informs":    {{"inquiry", "contribution", "assessment", "reference"}, {"record"}},
	"inspires":   {{"record", "contribution", "reference"}, {"inquiry", "possibility", "outcome", "strategy"}},
	"supports":   {{"contribution", "assessment", "reference"}, {"record", "contribution"}},
	"challenges": {{"contribution", "assessment", "reference"}, {"record", "contribution"}},
	"advances":   {{"outcome", "strategy"}, {"outcome"}},
	"supersedes": {{"record"}, {"record"}},
	"precedes":   {{"outcome"}, {"outcome"}},
}

func fits(allowed []string, endpoint string) bool {
	return slices.Contains(allowed, endpoint) || endpoint != "reference" && slices.Contains(allowed, "record")
}

var _ = Describe("Relation endpoints", Label(testsupport.DBLabel), func() {
	It("allow exactly the §8 table, refusing every other combination as invalid_endpoint naming the allowed types", func(ctx SpecContext) {
		w := newWorld(ctx)
		adoptable := w.record(ctx, outcome("Adoptable", "x")).GetId()
		endpoints := map[string][2]*horizonv1.ResourceRef{}
		for _, kind := range []string{"interest", "inquiry", "possibility", "outcome", "strategy", "commitment"} {
			endpoints[kind] = [2]*horizonv1.ResourceRef{
				recordRef(w.record(ctx, recordOf(kind, adoptable)).GetId()),
				recordRef(w.record(ctx, recordOf(kind, adoptable)).GetId()),
			}
		}
		endpoints["reference"] = [2]*horizonv1.ResourceRef{referenceRef(w.reference(ctx, "https://example.invalid/a").GetId()), referenceRef(w.reference(ctx, "https://example.invalid/b").GetId())}

		for kind, table := range endpointTable {
			for from, fromRefs := range endpoints {
				for to, toRefs := range endpoints {
					want := fits(table[0], from) && fits(table[1], to) && (kind != "supersedes" || from == to)
					res, err := w.apply(ctx, createRelation(kind, fromRefs[0], toRefs[1]))
					if want {
						Expect(err).NotTo(HaveOccurred(), "%s %s → %s", kind, from, to)
						rel := res.GetResources()[0].GetResource().GetRelation()
						w.must(ctx, removeRelation(rel.GetId(), 1))
						continue
					}
					Expect(err).To(HaveOccurred(), "%s %s → %s", kind, from, to)
					d := detail(err)
					Expect(d.GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_ENDPOINT), "%s %s → %s", kind, from, to)
					switch {
					case !fits(table[0], from):
						Expect(d.GetAllowed()).To(ConsistOf(table[0]), "%s %s → %s", kind, from, to)
					case !fits(table[1], to):
						Expect(d.GetAllowed()).To(ConsistOf(table[1]), "%s %s → %s", kind, from, to)
					default:
						Expect(d.GetAllowed()).To(Equal([]string{from}), "supersedes keeps one kind")
					}
				}
			}
		}
	})

	It("refuse a self-link, a missing endpoint, and a resource no relation connects, such as an area", func(ctx SpecContext) {
		w := newWorld(ctx)
		a := recordRef(w.record(ctx, interest("A")).GetId())
		_, err := w.apply(ctx, createRelation("relates_to", a, a))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_ENDPOINT))

		o := recordRef(w.record(ctx, outcome("O", "x")).GetId())
		_, err = w.apply(ctx, createRelation("precedes", o, recordRef("01ARZ3NDEKTSV4RRFFQ69G5FAV")))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_NOT_FOUND))
		Expect(detail(err).GetFieldPath()).To(Equal("relation.target.id"))

		area := &horizonv1.ResourceRef{Type: horizonv1.ResourceType_RESOURCE_TYPE_AREA, Id: w.area(ctx, "Area").GetId()}
		_, err = w.apply(ctx, createRelation("relates_to", area, a))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_ENDPOINT))
	})

	It("may be created by alias in the same ChangeSet", func(ctx SpecContext) {
		w := newWorld(ctx)
		res := w.must(ctx,
			&horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRecord{CreateRecord: &horizonv1.CreateRecordMutation{Alias: "a", Record: interest("A")}}},
			&horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRecord{CreateRecord: &horizonv1.CreateRecordMutation{Alias: "b", Record: interest("B")}}},
			createRelation("relates_to", recordRef("a"), recordRef("b")),
		)
		Expect(res.GetResources()).To(HaveLen(3))
	})
})

var _ = Describe("A symmetric link is one relation", Label(testsupport.DBLabel), func() {
	It("refuses B relates_to A after A relates_to B, naming the first relation", func(ctx SpecContext) {
		w := newWorld(ctx)
		By("given records A and B")
		a, b := recordRef(w.record(ctx, interest("A")).GetId()), recordRef(w.record(ctx, interest("B")).GetId())

		By(`when "A relates_to B" is created and then "B relates_to A" is attempted`)
		first := w.must(ctx, createRelation("relates_to", a, b)).GetResources()[0].GetResource().GetRelation()
		_, err := w.apply(ctx, createRelation("relates_to", b, a))

		By("then the second fails with already_exists naming the first relation")
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_DUPLICATE_RELATION))
		Expect(detail(err).GetResource().GetId()).To(Equal(first.GetId()))
	})

	It("is stored as its canonical unordered pair", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b := recordRef(w.record(ctx, interest("A")).GetId()), recordRef(w.record(ctx, interest("B")).GetId())
		lo, hi := a, b
		if hi.GetId() < lo.GetId() {
			lo, hi = hi, lo
		}
		rel := w.must(ctx, createRelation("relates_to", hi, lo)).GetResources()[0].GetResource().GetRelation()
		Expect(rel.GetSource().GetId()).To(Equal(lo.GetId()))
		Expect(rel.GetTarget().GetId()).To(Equal(hi.GetId()))
	})

	It("refuses a duplicate of any active directed relation, and two in one ChangeSet", func(ctx SpecContext) {
		w := newWorld(ctx)
		o1, o2 := recordRef(w.record(ctx, outcome("O1", "x")).GetId()), recordRef(w.record(ctx, outcome("O2", "x")).GetId())
		_, err := w.apply(ctx, createRelation("advances", o1, o2), createRelation("advances", o1, o2))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_DUPLICATE_RELATION))
		w.must(ctx, createRelation("advances", o1, o2))
		w.must(ctx, createRelation("advances", o2, o1), createRelation("precedes", o1, o2))
	})
})

var _ = Describe("Retracting a relation and adding the link again", Label(testsupport.DBLabel), func() {
	It("makes a new relation, and both stay readable by ID with their history", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b := recordRef(w.record(ctx, interest("A")).GetId()), recordRef(w.record(ctx, interest("B")).GetId())
		first := w.must(ctx, createRelation("relates_to", a, b)).GetResources()[0].GetResource().GetRelation()
		rm := removeRelation(first.GetId(), 1)
		rm.GetRemoveRelation().Reason = "Not related after all"
		removed := w.must(ctx, rm).GetResources()[0].GetResource().GetRelation()
		Expect(removed.GetRemoved()).To(BeTrue())
		Expect(removed.GetMeta().GetRevision()).To(Equal(int64(2)))

		again := w.must(ctx, createRelation("relates_to", a, b)).GetResources()[0].GetResource().GetRelation()
		Expect(again.GetId()).NotTo(Equal(first.GetId()))

		old := w.getRelation(ctx, first.GetId())
		Expect(old.GetRemoved()).To(BeTrue())
		history, err := w.svc.GetResourceHistory(ctx, &horizonv1.GetResourceHistoryRequest{Ref: relationRef(first.GetId())})
		Expect(err).NotTo(HaveOccurred())
		Expect(history.GetEntries()).To(HaveLen(2))
		Expect(w.getRelation(ctx, again.GetId()).GetRemoved()).To(BeFalse())

		By("a removed relation is history: removing it again changes nothing, and it cannot be edited")
		Expect(w.must(ctx, removeRelation(first.GetId(), 2)).GetChanged()).To(BeFalse())
		_, err = w.apply(ctx, updateRelation(first.GetId(), 2, "Why not", "rationale"))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVARIANT_VIOLATED))
	})

	It("edits rationale and provenance, but no endpoint or kind", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b := recordRef(w.record(ctx, interest("A")).GetId()), recordRef(w.record(ctx, interest("B")).GetId())
		rel := w.must(ctx, createRelation("relates_to", a, b)).GetResources()[0].GetResource().GetRelation()
		got := w.must(ctx, updateRelation(rel.GetId(), 1, "Both about gardens", "rationale")).GetResources()[0].GetResource().GetRelation()
		Expect(got.GetRationale()).To(Equal("Both about gardens"))
		_, err := w.apply(ctx, updateRelation(rel.GetId(), 2, "x", "kind"))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_MASK))
	})

	It("cascades nowhere: archiving an endpoint keeps its relations", func(ctx SpecContext) {
		w := newWorld(ctx)
		ra := w.record(ctx, interest("A"))
		a, b := recordRef(ra.GetId()), recordRef(w.record(ctx, interest("B")).GetId())
		rel := w.must(ctx, createRelation("relates_to", a, b)).GetResources()[0].GetResource().GetRelation()
		w.must(ctx, &horizonv1.Mutation{Operation: &horizonv1.Mutation_ArchiveRecord{ArchiveRecord: &horizonv1.ArchiveRecordMutation{RecordId: ra.GetId(), ExpectedRevision: 1}}})
		Expect(w.getRelation(ctx, rel.GetId()).GetRemoved()).To(BeFalse())
		Expect(w.relations(ctx, &horizonv1.ListRelationsRequest{Endpoint: b})).To(HaveLen(1))
	})
})

var _ = Describe("Precedence and supersession", Label(testsupport.DBLabel), func() {
	It("refuse a cycle closed within one ChangeSet, at the edge that closed it", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b, c := recordRef(w.record(ctx, outcome("A", "x")).GetId()), recordRef(w.record(ctx, outcome("B", "x")).GetId()), recordRef(w.record(ctx, outcome("C", "x")).GetId())
		_, err := w.apply(ctx, createRelation("precedes", a, b), createRelation("precedes", b, c), createRelation("precedes", c, a))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_CYCLE))
		Expect(detail(err).GetMutationIndex()).To(Equal(int32(2)))

		w.must(ctx, createRelation("precedes", a, b), createRelation("precedes", b, c))
		_, err = w.apply(ctx, createRelation("precedes", c, a))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_CYCLE))
		Expect(detail(err).GetAffected()).To(HaveLen(3))

		By("other kinds may cycle")
		w.must(ctx, createRelation("advances", c, a))
	})

	It("let one of two racing ChangeSets that would jointly close a precedes cycle commit, and refuse the other as a cycle", func(ctx SpecContext) {
		w := newWorld(ctx)
		for range 5 {
			a, b := recordRef(w.record(ctx, outcome("A", "x")).GetId()), recordRef(w.record(ctx, outcome("B", "x")).GetId())
			var wg sync.WaitGroup
			errs := make([]error, 2)
			for i, m := range []*horizonv1.Mutation{createRelation("precedes", a, b), createRelation("precedes", b, a)} {
				wg.Go(func() {
					_, errs[i] = w.apply(ctx, m)
				})
			}
			wg.Wait()
			var failed []error
			for _, err := range errs {
				if err != nil {
					failed = append(failed, err)
				}
			}
			Expect(failed).To(HaveLen(1))
			Expect(detail(failed[0]).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_CYCLE))
		}
	})

	It("refuse a supersession cycle too", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b := recordRef(w.record(ctx, strategy("A")).GetId()), recordRef(w.record(ctx, strategy("B")).GetId())
		w.must(ctx, createRelation("supersedes", a, b))
		_, err := w.apply(ctx, createRelation("supersedes", b, a))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_CYCLE))
	})
})

var _ = Describe("A strategy entering superseded", Label(testsupport.DBLabel), func() {
	It("needs a replacement strategy linked to it by supersedes, already or in the same ChangeSet", func(ctx SpecContext) {
		w := newWorld(ctx)
		old := w.record(ctx, strategy("Old way"))
		_, err := w.apply(ctx, transition(old.GetId(), 1, "strategy", "superseded"))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_MISSING_REPLACEMENT))

		By("in the same ChangeSet")
		res := w.must(ctx,
			&horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRecord{CreateRecord: &horizonv1.CreateRecordMutation{Alias: "new", Record: strategy("New way")}}},
			createRelation("supersedes", recordRef("new"), recordRef(old.GetId())),
			transition(old.GetId(), 1, "strategy", "superseded"),
		)
		Expect(res.GetChanged()).To(BeTrue())
		Expect(state(w.getRecord(ctx, old.GetId()))).To(Equal("superseded"))

		By("already linked")
		other := w.record(ctx, strategy("Other old way"))
		w.must(ctx, createRelation("supersedes", recordRef(w.record(ctx, strategy("Its successor")).GetId()), recordRef(other.GetId())))
		w.must(ctx, transition(other.GetId(), 1, "strategy", "superseded"))

		By("and keeps it: removing the only replacement link of a superseded strategy is refused")
		links := w.relations(ctx, &horizonv1.ListRelationsRequest{Endpoint: recordRef(other.GetId()), Direction: horizonv1.Direction_DIRECTION_INCOMING})
		Expect(links).To(HaveLen(1))
		_, err = w.apply(ctx, removeRelation(links[0].GetId(), 1))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_MISSING_REPLACEMENT))
		w.must(ctx, removeRelation(links[0].GetId(), 1), transition(other.GetId(), 2, "strategy", "proposed"))
	})

	It("is not satisfied by a replacement that is not a strategy", func(ctx SpecContext) {
		w := newWorld(ctx)
		old := w.record(ctx, strategy("Old way"))
		_, err := w.apply(ctx, createRelation("supersedes", recordRef(w.record(ctx, outcome("Not a strategy", "x")).GetId()), recordRef(old.GetId())))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_ENDPOINT))
	})
})

var _ = Describe("Listing relations", Label(testsupport.DBLabel), func() {
	It("lists by endpoint, kind, and direction, and returns structural links only when asked", func(ctx SpecContext) {
		w := newWorld(ctx)
		area := w.area(ctx, "Home")
		child := w.area(ctx, "Child", area.GetId())
		src := w.reference(ctx, "https://example.invalid/source")
		goal := w.record(ctx, outcome("Goal", "x"))
		withSource := outcome("Sourced", "x")
		withSource.AreaIds = []string{area.GetId()}
		withSource.Provenance = &horizonv1.Provenance{Sources: []*horizonv1.SourceAssociation{{ReferenceId: src.GetId(), Locator: "line 3"}}}
		sourced := w.record(ctx, withSource)
		c := w.record(ctx, commitment("Invest", goal.GetId()))
		g, s := recordRef(goal.GetId()), recordRef(sourced.GetId())
		adv := w.must(ctx, createRelation("advances", s, g)).GetResources()[0].GetResource().GetRelation()
		pre := w.must(ctx, createRelation("precedes", g, s)).GetResources()[0].GetResource().GetRelation()
		rel := w.must(ctx, createRelation("relates_to", g, s)).GetResources()[0].GetResource().GetRelation()

		ids := func(rs []*horizonv1.Relation) []string {
			out := []string{}
			for _, r := range rs {
				out = append(out, r.GetId())
			}
			return out
		}
		Expect(ids(w.relations(ctx, &horizonv1.ListRelationsRequest{Endpoint: g}))).To(Equal([]string{adv.GetId(), pre.GetId(), rel.GetId()}))
		Expect(ids(w.relations(ctx, &horizonv1.ListRelationsRequest{Endpoint: g, Direction: horizonv1.Direction_DIRECTION_OUTGOING}))).To(Equal([]string{pre.GetId(), rel.GetId()}), "relates_to has no direction")
		Expect(ids(w.relations(ctx, &horizonv1.ListRelationsRequest{Endpoint: g, Direction: horizonv1.Direction_DIRECTION_INCOMING}))).To(Equal([]string{adv.GetId(), rel.GetId()}))
		Expect(ids(w.relations(ctx, &horizonv1.ListRelationsRequest{Endpoint: g, Kinds: []horizonv1.RelationKind{horizonv1.RelationKind_RELATION_KIND_PRECEDES}}))).To(Equal([]string{pre.GetId()}))

		plain, err := w.svc.ListRelations(ctx, &horizonv1.ListRelationsRequest{Endpoint: g})
		Expect(err).NotTo(HaveOccurred())
		Expect(plain.GetStructural()).To(BeEmpty())

		structural := func(end *horizonv1.ResourceRef) []string {
			res, err := w.svc.ListRelations(ctx, &horizonv1.ListRelationsRequest{Endpoint: end, IncludeStructural: true})
			Expect(err).NotTo(HaveOccurred())
			out := []string{}
			for _, l := range res.GetStructural() {
				out = append(out, codec.EnumName(l.GetStructural())+" "+l.GetFrom().GetId()+" "+l.GetTo().GetId())
			}
			return out
		}
		Expect(structural(g)).To(ConsistOf("commitment_target " + c.GetId() + " " + goal.GetId()))
		Expect(structural(s)).To(ConsistOf("area_membership "+sourced.GetId()+" "+area.GetId(), "source "+sourced.GetId()+" "+src.GetId()))
		Expect(structural(referenceRef(src.GetId()))).To(ConsistOf("source " + sourced.GetId() + " " + src.GetId()))
		areaRef := &horizonv1.ResourceRef{Type: horizonv1.ResourceType_RESOURCE_TYPE_AREA, Id: area.GetId()}
		Expect(structural(areaRef)).To(ConsistOf("area_parent "+child.GetId()+" "+area.GetId(), "area_membership "+sourced.GetId()+" "+area.GetId()))

		By("removed relations are left out unless asked for")
		w.must(ctx, removeRelation(rel.GetId(), 1))
		res, err := w.svc.ListRelations(ctx, &horizonv1.ListRelationsRequest{Endpoint: g})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.GetRelations()).To(HaveLen(2))
		Expect(res.GetRemovedExcluded()).To(BeTrue())
		Expect(w.relations(ctx, &horizonv1.ListRelationsRequest{Endpoint: g, IncludeRemoved: true})).To(HaveLen(3))

		By("pages hold their snapshot")
		first, err := w.svc.ListRelations(ctx, &horizonv1.ListRelationsRequest{Endpoint: g, PageSize: 1, IncludeStructural: true})
		Expect(err).NotTo(HaveOccurred())
		w.must(ctx, removeRelation(pre.GetId(), 1))
		Expect(first.GetStructural()).To(HaveLen(1), "structural links come whole on the first page")
		seen := len(first.GetRelations())
		token := first.GetNextPageToken()
		for token != "" {
			page, err := w.svc.ListRelations(ctx, &horizonv1.ListRelationsRequest{Endpoint: g, PageSize: 1, IncludeStructural: true, PageToken: token})
			Expect(err).NotTo(HaveOccurred())
			Expect(page.GetStructural()).To(BeEmpty(), "and only there")
			seen += len(page.GetRelations())
			token = page.GetNextPageToken()
		}
		Expect(seen).To(Equal(2), "both relations at the first page's snapshot, though one was removed since")
	})

	It("cannot create a structural link", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b := recordRef(w.record(ctx, interest("A")).GetId()), recordRef(w.record(ctx, interest("B")).GetId())
		_, err := w.apply(ctx, &horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRelation{CreateRelation: &horizonv1.CreateRelationMutation{Relation: &horizonv1.Relation{Source: a, Target: b}}}})
		Expect(detail(err).GetFieldPath()).To(Equal("relation.kind"))
		_, err = w.apply(ctx, &horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRelation{CreateRelation: &horizonv1.CreateRelationMutation{Relation: &horizonv1.Relation{Kind: horizonv1.RelationKind(99), Source: a, Target: b}}}})
		Expect(detail(err).GetFieldPath()).To(Equal("relation.kind"))
	})
})

var _ = Describe("A reference to something gone stays readable", Label(testsupport.DBLabel), func() {
	It("returns the reference, its label, and its excerpt with the record it supports, and fetches nothing", func(ctx SpecContext) {
		var hits atomic.Int64
		target := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			rw.WriteHeader(http.StatusGone)
		}))
		DeferCleanup(target.Close)
		w := newWorld(ctx)

		By(`given a reference to "https://example.invalid/gone"`)
		for _, uri := range []string{"https://example.invalid/gone", target.URL + "/gone"} {
			ref := w.must(ctx, createReference(&horizonv1.Reference{Uri: uri, Label: "A vanished page", Excerpt: "It said something once."})).GetResources()[0].GetResource().GetReference()
			r := outcome("Supported", "x")
			r.Provenance = &horizonv1.Provenance{Sources: []*horizonv1.SourceAssociation{{ReferenceId: ref.GetId(), Locator: "para 2"}}}
			rec := w.record(ctx, r)

			By("when the record it supports is read")
			got, err := w.svc.GetResource(ctx, &horizonv1.GetResourceRequest{Selector: &horizonv1.GetResourceRequest_Ref{Ref: recordRef(rec.GetId())}})
			Expect(err).NotTo(HaveOccurred())
			src := got.GetResource().GetRecord().GetProvenance().GetSources()
			Expect(src).To(HaveLen(1))
			Expect(src[0].GetReferenceRevision()).To(Equal(int64(1)))
			Expect(src[0].GetLocator()).To(Equal("para 2"))

			By("then the reference, its label, and its excerpt are returned and nothing is fetched")
			back := w.getReference(ctx, src[0].GetReferenceId())
			Expect(back.GetUri()).To(Equal(uri))
			Expect(back.GetLabel()).To(Equal("A vanished page"))
			Expect(back.GetExcerpt()).To(Equal("It said something once."))
			listed, err := w.svc.ListReferences(ctx, &horizonv1.ListReferencesRequest{Uri: uri})
			Expect(err).NotTo(HaveOccurred())
			Expect(listed.GetReferences()).To(HaveLen(1))
		}
		Expect(hits.Load()).To(BeZero(), "the server never dereferenced a reference URI")
	})
})

var _ = Describe("References", Label(testsupport.DBLabel), func() {
	It("edit descriptive fields only, since the URI and locator never change", func(ctx SpecContext) {
		w := newWorld(ctx)
		ref := w.must(ctx, createReference(&horizonv1.Reference{Uri: "https://example.invalid/doc", Locator: "§2", Label: "Doc"})).GetResources()[0].GetResource().GetReference()
		got := w.must(ctx, updateReference(ref.GetId(), 1, &horizonv1.ReferencePatch{Label: "The doc", PinnedVersion: "abc123"}, "label", "pinned_version")).GetResources()[0].GetResource().GetReference()
		Expect(got.GetLabel()).To(Equal("The doc"))
		Expect(got.GetPinnedVersion()).To(Equal("abc123"))
		Expect(got.GetUri()).To(Equal("https://example.invalid/doc"))
		Expect(got.GetLocator()).To(Equal("§2"))
		for _, path := range []string{"uri", "locator"} {
			_, err := w.apply(ctx, updateReference(ref.GetId(), 2, &horizonv1.ReferencePatch{}, path))
			Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_MASK), path)
		}
	})

	It("refuse an empty URI and an excerpt past the advertised bound", func(ctx SpecContext) {
		w := newWorld(ctx)
		_, err := w.apply(ctx, createReference(&horizonv1.Reference{Label: "No URI"}))
		Expect(detail(err).GetFieldPath()).To(Equal("reference.uri"))
		long := make([]rune, 1001)
		for i := range long {
			long[i] = 'é'
		}
		_, err = w.apply(ctx, createReference(&horizonv1.Reference{Uri: "https://example.invalid/long", Excerpt: string(long)}))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_LIMIT_EXCEEDED))
		Expect(detail(err).GetFieldPath()).To(Equal("reference.excerpt"))
	})

	It("list by exact URI, URI prefix, locator, type hint, and archive status, and are found by external key", func(ctx SpecContext) {
		w := newWorld(ctx)
		for _, r := range []*horizonv1.Reference{
			{Uri: "https://example.invalid/conv/1", Locator: "turn 4", TypeHint: "conversation", ExternalKeys: []*horizonv1.ExternalKey{{Namespace: "import", Key: "conv-1-turn-4"}}},
			{Uri: "https://example.invalid/conv/1", Locator: "turn 9", TypeHint: "conversation"},
			{Uri: "https://example.invalid/conv/2", TypeHint: "conversation"},
			{Uri: "skift:horizon#7", TypeHint: "skift-node"},
		} {
			w.must(ctx, createReference(r))
		}
		uris := func(req *horizonv1.ListReferencesRequest) []string {
			res, err := w.svc.ListReferences(ctx, req)
			Expect(err).NotTo(HaveOccurred())
			out := []string{}
			for _, r := range res.GetReferences() {
				out = append(out, r.GetUri()+" "+r.GetLocator())
			}
			return out
		}
		Expect(uris(&horizonv1.ListReferencesRequest{Uri: "https://example.invalid/conv/1"})).To(Equal([]string{"https://example.invalid/conv/1 turn 4", "https://example.invalid/conv/1 turn 9"}))
		Expect(uris(&horizonv1.ListReferencesRequest{UriPrefix: "https://example.invalid/conv/"})).To(HaveLen(3))
		Expect(uris(&horizonv1.ListReferencesRequest{UriPrefix: "https://example.invalid/conv/%"})).To(BeEmpty(), "a prefix is literal, not a pattern")
		Expect(uris(&horizonv1.ListReferencesRequest{Locator: "turn 9"})).To(Equal([]string{"https://example.invalid/conv/1 turn 9"}))
		Expect(uris(&horizonv1.ListReferencesRequest{TypeHint: "skift-node"})).To(Equal([]string{"skift:horizon#7 "}))

		found, err := w.svc.LookupExternalKey(ctx, &horizonv1.LookupExternalKeyRequest{Type: horizonv1.ResourceType_RESOURCE_TYPE_REFERENCE, Namespace: "import", Key: "conv-1-turn-4"})
		Expect(err).NotTo(HaveOccurred())
		Expect(found.GetResource().GetReference().GetLocator()).To(Equal("turn 4"))

		all, err := w.svc.ListReferences(ctx, &horizonv1.ListReferencesRequest{TypeHint: "skift-node"})
		Expect(err).NotTo(HaveOccurred())
		id := all.GetReferences()[0].GetId()
		w.must(ctx, &horizonv1.Mutation{Operation: &horizonv1.Mutation_ArchiveReference{ArchiveReference: &horizonv1.ArchiveReferenceMutation{ReferenceId: id, ExpectedRevision: 1}}})
		res, err := w.svc.ListReferences(ctx, &horizonv1.ListReferencesRequest{TypeHint: "skift-node"})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.GetReferences()).To(BeEmpty())
		Expect(res.GetArchivedExcluded()).To(BeTrue())
		Expect(uris(&horizonv1.ListReferencesRequest{TypeHint: "skift-node", Archive: horizonv1.ArchiveFilter_ARCHIVE_FILTER_ONLY})).To(HaveLen(1))
		w.must(ctx, &horizonv1.Mutation{Operation: &horizonv1.Mutation_RestoreReference{RestoreReference: &horizonv1.RestoreReferenceMutation{ReferenceId: id, ExpectedRevision: 2}}})

		By("pages continue in order")
		var paged []string
		token := ""
		for {
			page, err := w.svc.ListReferences(ctx, &horizonv1.ListReferencesRequest{PageSize: 1, PageToken: token})
			Expect(err).NotTo(HaveOccurred())
			for _, r := range page.GetReferences() {
				paged = append(paged, r.GetUri()+" "+r.GetLocator())
			}
			if token = page.GetNextPageToken(); token == "" {
				break
			}
		}
		Expect(paged).To(Equal(uris(&horizonv1.ListReferencesRequest{})))
	})

	It("find a relation by its external key too", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b := recordRef(w.record(ctx, interest("A")).GetId()), recordRef(w.record(ctx, interest("B")).GetId())
		m := createRelation("relates_to", a, b)
		m.GetCreateRelation().GetRelation().ExternalKeys = []*horizonv1.ExternalKey{{Namespace: "import", Key: "a-b"}}
		rel := w.must(ctx, m).GetResources()[0].GetResource().GetRelation()
		found, err := w.svc.LookupExternalKey(ctx, &horizonv1.LookupExternalKeyRequest{Type: horizonv1.ResourceType_RESOURCE_TYPE_RELATION, Namespace: "import", Key: "a-b"})
		Expect(err).NotTo(HaveOccurred())
		Expect(found.GetResource().GetRelation().GetId()).To(Equal(rel.GetId()))
	})
})

func (w world) reference(ctx context.Context, uri string) *horizonv1.Reference {
	GinkgoHelper()
	return w.must(ctx, createReference(&horizonv1.Reference{Uri: uri})).GetResources()[0].GetResource().GetReference()
}

func (w world) getReference(ctx context.Context, id string) *horizonv1.Reference {
	GinkgoHelper()
	res, err := w.svc.GetResource(ctx, &horizonv1.GetResourceRequest{Selector: &horizonv1.GetResourceRequest_Ref{Ref: referenceRef(id)}})
	Expect(err).NotTo(HaveOccurred())
	return res.GetResource().GetReference()
}

func (w world) getRelation(ctx context.Context, id string) *horizonv1.Relation {
	GinkgoHelper()
	res, err := w.svc.GetResource(ctx, &horizonv1.GetResourceRequest{Selector: &horizonv1.GetResourceRequest_Ref{Ref: relationRef(id)}})
	Expect(err).NotTo(HaveOccurred())
	return res.GetResource().GetRelation()
}

// relations lists an endpoint's relations, all on one page.
func (w world) relations(ctx context.Context, req *horizonv1.ListRelationsRequest) []*horizonv1.Relation {
	GinkgoHelper()
	res, err := w.svc.ListRelations(ctx, req)
	Expect(err).NotTo(HaveOccurred())
	Expect(res.GetNextPageToken()).To(BeEmpty())
	return res.GetRelations()
}

func referenceRef(id string) *horizonv1.ResourceRef {
	return &horizonv1.ResourceRef{Type: horizonv1.ResourceType_RESOURCE_TYPE_REFERENCE, Id: id}
}

func relationRef(id string) *horizonv1.ResourceRef {
	return &horizonv1.ResourceRef{Type: horizonv1.ResourceType_RESOURCE_TYPE_RELATION, Id: id}
}

func relationKindOf(name string) horizonv1.RelationKind {
	v, ok := codec.Value(horizonv1.RelationKind(0).Descriptor(), name)
	Expect(ok).To(BeTrue(), name)
	return horizonv1.RelationKind(v.Number())
}

func createRelation(kind string, from, to *horizonv1.ResourceRef) *horizonv1.Mutation {
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRelation{CreateRelation: &horizonv1.CreateRelationMutation{Relation: &horizonv1.Relation{Kind: relationKindOf(kind), Source: from, Target: to}}}}
}

func removeRelation(id string, rev int64) *horizonv1.Mutation {
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_RemoveRelation{RemoveRelation: &horizonv1.RemoveRelationMutation{RelationId: id, ExpectedRevision: rev}}}
}

func updateRelation(id string, rev int64, rationale string, paths ...string) *horizonv1.Mutation {
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_UpdateRelation{UpdateRelation: &horizonv1.UpdateRelationMutation{RelationId: id, ExpectedRevision: rev, Patch: &horizonv1.RelationPatch{Rationale: rationale}, UpdateMask: &fieldmaskpb.FieldMask{Paths: paths}}}}
}

func createReference(r *horizonv1.Reference) *horizonv1.Mutation {
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateReference{CreateReference: &horizonv1.CreateReferenceMutation{Reference: r}}}
}

func updateReference(id string, rev int64, patch *horizonv1.ReferencePatch, paths ...string) *horizonv1.Mutation {
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_UpdateReference{UpdateReference: &horizonv1.UpdateReferenceMutation{ReferenceId: id, ExpectedRevision: rev, Patch: patch, UpdateMask: &fieldmaskpb.FieldMask{Paths: paths}}}}
}

var _ = Describe("Removing a link and adding it again in one ChangeSet", Label(testsupport.DBLabel), func() {
	It("works in either order, and makes a new relation", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b := recordRef(w.record(ctx, interest("A")).GetId()), recordRef(w.record(ctx, interest("B")).GetId())
		for _, addFirst := range []bool{true, false} {
			old := w.relations(ctx, &horizonv1.ListRelationsRequest{Endpoint: a})
			var oldID string
			if len(old) == 0 {
				oldID = w.must(ctx, createRelation("relates_to", a, b)).GetResources()[0].GetResource().GetRelation().GetId()
			} else {
				oldID = old[0].GetId()
			}
			ms := []*horizonv1.Mutation{removeRelation(oldID, 1), createRelation("relates_to", a, b)}
			if addFirst {
				slices.Reverse(ms)
			}
			res, err := w.apply(ctx, ms...)
			Expect(err).NotTo(HaveOccurred(), "add first: %v", addFirst)
			Expect(res.GetResources()).To(HaveLen(2))
			now := w.relations(ctx, &horizonv1.ListRelationsRequest{Endpoint: a})
			Expect(now).To(HaveLen(1))
			Expect(now[0].GetId()).NotTo(Equal(oldID))
		}
	})

	It("ignores a relation the same ChangeSet creates and removes", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b := recordRef(w.record(ctx, outcome("A", "x")).GetId()), recordRef(w.record(ctx, outcome("B", "x")).GetId())
		m := createRelation("precedes", b, a)
		m.GetCreateRelation().Alias = "gone"
		res := w.must(ctx, m, removeRelation("gone", 0), createRelation("precedes", a, b))
		Expect(res.GetChanged()).To(BeTrue())
		Expect(w.relations(ctx, &horizonv1.ListRelationsRequest{Endpoint: a, Direction: horizonv1.Direction_DIRECTION_OUTGOING})).To(HaveLen(1))
	})
})

var _ = Describe("A source created later in the same ChangeSet", Label(testsupport.DBLabel), func() {
	It("can be cited by a record created before it", func(ctx SpecContext) {
		w := newWorld(ctx)
		r := outcome("Cites ahead", "x")
		r.Provenance = &horizonv1.Provenance{Sources: []*horizonv1.SourceAssociation{{ReferenceId: "src"}}}
		res := w.must(ctx,
			createRecord(r),
			&horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateReference{CreateReference: &horizonv1.CreateReferenceMutation{Alias: "src", Reference: &horizonv1.Reference{Uri: "https://example.invalid/ahead"}}}},
		)
		rec := res.GetResources()[0].GetResource().GetRecord()
		Expect(rec.GetProvenance().GetSources()[0].GetReferenceRevision()).To(Equal(int64(1)))
	})
})

var _ = Describe("Relation review cases", Label(testsupport.DBLabel), func() {
	It("refuse an endpoint type the kind does not allow even before any such resource can exist", func(ctx SpecContext) {
		w := newWorld(ctx)
		a := recordRef(w.record(ctx, interest("A")).GetId())
		contribution := &horizonv1.ResourceRef{Type: horizonv1.ResourceType_RESOURCE_TYPE_CONTRIBUTION, Id: "01ARZ3NDEKTSV4RRFFQ69G5FAV"}
		_, err := w.apply(ctx, createRelation("relates_to", contribution, a))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_ENDPOINT))
		Expect(detail(err).GetAllowed()).To(Equal([]string{"record"}))
		_, err = w.apply(ctx, createRelation("informs", contribution, a))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_NOT_FOUND), "an allowed type with no such resource")
	})

	It("blame a cycle on the creation that closed it, not a later edit of an edge", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b, c := recordRef(w.record(ctx, outcome("A", "x")).GetId()), recordRef(w.record(ctx, outcome("B", "x")).GetId()), recordRef(w.record(ctx, outcome("C", "x")).GetId())
		first := createRelation("precedes", a, b)
		first.GetCreateRelation().Alias = "ab"
		_, err := w.apply(ctx, first, createRelation("precedes", b, c), createRelation("precedes", c, a), updateRelation("ab", 0, "edited", "rationale"))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_CYCLE))
		Expect(detail(err).GetMutationIndex()).To(Equal(int32(2)))
	})

	It("name the side the caller wrote, though relates_to is stored as its canonical pair", func(ctx SpecContext) {
		w := newWorld(ctx)
		a := recordRef(w.record(ctx, interest("A")).GetId())
		missing := recordRef("00000000000000000000000000")
		_, err := w.apply(ctx, createRelation("relates_to", a, missing))
		Expect(detail(err).GetFieldPath()).To(Equal("relation.target.id"))
	})
})

var _ = Describe("Reference filters with equal values", Label(testsupport.DBLabel), func() {
	It("apply every filter", func(ctx SpecContext) {
		w := newWorld(ctx)
		w.must(ctx, createReference(&horizonv1.Reference{Uri: "web"}))
		w.must(ctx, createReference(&horizonv1.Reference{Uri: "https://example.invalid/x", TypeHint: "web"}))
		res, err := w.svc.ListReferences(ctx, &horizonv1.ListReferencesRequest{Uri: "web", TypeHint: "web"})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.GetReferences()).To(BeEmpty())
	})
})
