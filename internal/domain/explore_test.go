package domain_test

import (
	"time"
	"unicode/utf8"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("Search", Label(testsupport.DBLabel), func() {
	It("names the matched field and carries an excerpt within the asked bound", func(ctx SpecContext) {
		w := newWorld(ctx)
		o := outcome("Grow food", "A vegetable garden feeds the household through the summer and autumn with little waste")
		o.GetOutcome().Criteria = []*horizonv1.Criterion{{Id: "criterion-harvest", Description: "a weekly harvest", Unit: "kilograms"}}
		o.Tags = []string{"allotment"}
		rec := w.record(ctx, o)
		res, err := w.svc.Search(ctx, &horizonv1.SearchRequest{Query: "garden", ExcerptChars: 30})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.GetHits()).To(HaveLen(1))
		hit := res.GetHits()[0]
		Expect(hit.GetResource().GetId()).To(Equal(rec.GetId()))
		Expect(hit.GetTitle()).To(Equal("Grow food"))
		Expect(hit.GetKind()).To(Equal(horizonv1.RecordKind_RECORD_KIND_OUTCOME))
		Expect(hit.GetMatches()).To(HaveLen(1))
		Expect(hit.GetMatches()[0].GetField()).To(Equal("outcome.desired_condition"))
		Expect(utf8.RuneCountInString(hit.GetMatches()[0].GetExcerpt())).To(BeNumerically("<=", 30))
		Expect(hit.GetMatches()[0].GetExcerpt()).To(ContainSubstring("garden"))

		By("other written fields match by name, and IDs and units do not")
		fields := func(q string) []string {
			res, err := w.svc.Search(ctx, &horizonv1.SearchRequest{Query: q})
			Expect(err).NotTo(HaveOccurred())
			var out []string
			for _, h := range res.GetHits() {
				for _, m := range h.GetMatches() {
					out = append(out, m.GetField())
				}
			}
			return out
		}
		Expect(fields("harvest")).To(Equal([]string{"outcome.criteria[0].description"}))
		Expect(fields("allotment")).To(Equal([]string{"tags"}))
		Expect(fields("food")).To(Equal([]string{"title"}))
		Expect(fields("kilograms")).To(BeEmpty(), "a unit is not written text")
		Expect(fields("criterion-harvest")).To(BeEmpty(), "a local ID is not written text")
		Expect(fields("achieve")).To(BeEmpty(), "an enum value is not written text")
	})

	It("covers contributions, decisions, assessments, and references, filters by type, scope, and archive, and finds a reference by its URI", func(ctx SpecContext) {
		w := newWorld(ctx)
		area := w.area(ctx, "Area")
		o := outcome("Kiln", "Pottery fired at home")
		o.AreaIds = []string{area.GetId()}
		rec := w.record(ctx, o)
		ref := w.must(ctx, createReference(&horizonv1.Reference{Uri: "https://example.invalid/kiln-notes", Label: "Kiln notes", Excerpt: "Glaze tests"})).GetResources()[0].GetResource().GetReference()
		c := addContribution(rec.GetId(), "finding", "The pottery glaze cracked")
		c.GetAddContribution().GetContribution().Provenance = &horizonv1.Provenance{Sources: []*horizonv1.SourceAssociation{{ReferenceId: ref.GetId()}}}
		w.must(ctx, c)
		w.must(ctx, recordDecision("Buy a pottery kiln", "Someone", rec.GetId()))
		a := recordAssessment(rec.GetId(), nil, "partly_met")
		a.GetRecordAssessment().GetAssessment().Observations = []*horizonv1.Observation{{Text: "Pottery came out uneven"}}
		w.must(ctx, a)
		w.record(ctx, outcome("Elsewhere", "More pottery, elsewhere"))

		types := func(req *horizonv1.SearchRequest) []string {
			res, err := w.svc.Search(ctx, req)
			Expect(err).NotTo(HaveOccurred())
			var out []string
			for _, h := range res.GetHits() {
				out = append(out, typeOf(h.GetResource()))
			}
			return out
		}
		Expect(types(&horizonv1.SearchRequest{Query: "pottery"})).To(ConsistOf("record", "record", "contribution", "decision", "assessment"))
		Expect(types(&horizonv1.SearchRequest{Query: "pottery", Scope: areaScope(area.GetId(), false)})).To(ConsistOf("record", "contribution", "decision", "assessment"))
		Expect(types(&horizonv1.SearchRequest{Query: "pottery", Types: []horizonv1.ResourceType{horizonv1.ResourceType_RESOURCE_TYPE_DECISION}})).To(Equal([]string{"decision"}))
		Expect(types(&horizonv1.SearchRequest{Query: "glaze", Scope: areaScope(area.GetId(), false)})).To(ConsistOf("contribution", "reference"), "a reference cited in the scope")

		uri, err := w.svc.Search(ctx, &horizonv1.SearchRequest{Query: "https://example.invalid/kiln-notes"})
		Expect(err).NotTo(HaveOccurred())
		Expect(uri.GetHits()).NotTo(BeEmpty())
		Expect(uri.GetHits()[0].GetResource().GetId()).To(Equal(ref.GetId()))
		Expect(uri.GetHits()[0].GetMatches()[0].GetField()).To(Equal("uri"))

		w.must(ctx, &horizonv1.Mutation{Operation: &horizonv1.Mutation_ArchiveRecord{ArchiveRecord: &horizonv1.ArchiveRecordMutation{RecordId: rec.GetId(), ExpectedRevision: 1}}})
		hidden, err := w.svc.Search(ctx, &horizonv1.SearchRequest{Query: "kiln", Types: []horizonv1.ResourceType{horizonv1.ResourceType_RESOURCE_TYPE_RECORD}})
		Expect(err).NotTo(HaveOccurred())
		Expect(hidden.GetHits()).To(BeEmpty())
		Expect(hidden.GetArchivedExcluded()).To(BeTrue())
	})

	It("pages at one snapshot", func(ctx SpecContext) {
		w := newWorld(ctx)
		for range 3 {
			w.record(ctx, interest("Weaving"))
		}
		first, err := w.svc.Search(ctx, &horizonv1.SearchRequest{Query: "weaving", PageSize: 2})
		Expect(err).NotTo(HaveOccurred())
		Expect(first.GetHits()).To(HaveLen(2))
		w.record(ctx, interest("Weaving again"))
		second, err := w.svc.Search(ctx, &horizonv1.SearchRequest{Query: "weaving", PageSize: 2, PageToken: first.GetNextPageToken()})
		Expect(err).NotTo(HaveOccurred())
		Expect(second.GetHits()).To(HaveLen(1))
		Expect(second.GetNextPageToken()).To(BeEmpty())
	})
})

var _ = Describe("Bounds", Label(testsupport.DBLabel), func() {
	It("refuse a request beyond an advertised bound as limit_exceeded, naming the limit", func(ctx SpecContext) {
		w := newWorld(ctx)
		caps, err := w.svc.Capabilities(ctx)
		Expect(err).NotTo(HaveOccurred())
		start := []*horizonv1.ResourceRef{recordRef(w.record(ctx, interest("I")).GetId())}
		for name, call := range map[string]func() error{
			"max_traverse_depth": func() error {
				_, err := w.svc.Traverse(ctx, &horizonv1.TraverseRequest{Start: start, MaxDepth: caps.GetLimits().GetMaxTraverseDepth() + 1})
				return err
			},
			"max_traverse_nodes": func() error {
				_, err := w.svc.Traverse(ctx, &horizonv1.TraverseRequest{Start: start, MaxNodes: caps.GetLimits().GetMaxTraverseNodes() + 1})
				return err
			},
			"max_traverse_links": func() error {
				_, err := w.svc.Traverse(ctx, &horizonv1.TraverseRequest{Start: start, MaxLinks: caps.GetLimits().GetMaxTraverseLinks() + 1})
				return err
			},
			"max_excerpt_chars": func() error {
				_, err := w.svc.Search(ctx, &horizonv1.SearchRequest{Query: "x", ExcerptChars: caps.GetLimits().GetMaxExcerptChars() + 1})
				return err
			},
			"max_context_chars": func() error {
				_, err := w.svc.GetContext(ctx, &horizonv1.GetContextRequest{Budget: &horizonv1.ContextBudget{MaxTotalChars: caps.GetLimits().GetMaxContextChars() + 1}})
				return err
			},
			"max_page_size": func() error {
				_, err := w.svc.Search(ctx, &horizonv1.SearchRequest{Query: "x", PageSize: caps.GetLimits().GetMaxPageSize() + 1})
				return err
			},
		} {
			d := detail(call())
			Expect(d.GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_LIMIT_EXCEEDED), name)
			Expect(d.GetLimitName()).To(Equal(name))
		}
	})
})

var _ = Describe("Traverse", Label(testsupport.DBLabel), func() {
	It("terminates on a cycle, keeps to its depth, node, and link limits, and says how to continue", func(ctx SpecContext) {
		w := newWorld(ctx)
		var refs []*horizonv1.ResourceRef
		for _, t := range []string{"A", "B", "C", "D"} {
			refs = append(refs, recordRef(w.record(ctx, interest(t)).GetId()))
		}
		a, b, c, d := refs[0], refs[1], refs[2], refs[3]
		w.must(ctx, createRelation("relates_to", a, b), createRelation("relates_to", b, c), createRelation("relates_to", c, a), createRelation("relates_to", c, d))

		whole, err := w.svc.Traverse(ctx, &horizonv1.TraverseRequest{Start: []*horizonv1.ResourceRef{a}, MaxDepth: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(whole.GetNodes()).To(HaveLen(4), "each resource once, though the graph cycles")
		Expect(whole.GetLinks()).To(HaveLen(4))
		Expect(whole.GetTruncation().GetTruncated()).To(BeFalse())

		shallow, err := w.svc.Traverse(ctx, &horizonv1.TraverseRequest{Start: []*horizonv1.ResourceRef{a}, MaxDepth: 1})
		Expect(err).NotTo(HaveOccurred())
		Expect(ids(shallow)).To(ConsistOf(a.GetId(), b.GetId(), c.GetId()))
		Expect(shallow.GetTruncation().GetLimitsReached()).To(ContainElement("max_depth"))
		Expect(frontierIDs(shallow)).To(ContainElement(c.GetId()), "D lies beyond C")
		for _, n := range shallow.GetNodes() {
			Expect(n.GetDepth()).To(BeNumerically("<=", 1))
		}

		narrow, err := w.svc.Traverse(ctx, &horizonv1.TraverseRequest{Start: []*horizonv1.ResourceRef{a}, MaxDepth: 8, MaxNodes: 2})
		Expect(err).NotTo(HaveOccurred())
		Expect(narrow.GetNodes()).To(HaveLen(2))
		Expect(narrow.GetTruncation().GetTruncated()).To(BeTrue())
		Expect(narrow.GetTruncation().GetLimitsReached()).To(ContainElement("max_nodes"))
		Expect(narrow.GetTruncation().GetExcludedNeighbors()).To(BeNumerically(">", 0))
		Expect(narrow.GetTruncation().GetFrontier()).NotTo(BeEmpty())

		By("continuing from the frontier reaches the rest")
		more, err := w.svc.Traverse(ctx, &horizonv1.TraverseRequest{Start: narrow.GetTruncation().GetFrontier(), MaxDepth: 8})
		Expect(err).NotTo(HaveOccurred())
		reached := append(ids(narrow), ids(more)...)
		Expect(reached).To(ContainElements(a.GetId(), b.GetId(), c.GetId(), d.GetId()))

		few, err := w.svc.Traverse(ctx, &horizonv1.TraverseRequest{Start: []*horizonv1.ResourceRef{a}, MaxDepth: 8, MaxLinks: 1})
		Expect(err).NotTo(HaveOccurred())
		Expect(few.GetLinks()).To(HaveLen(1))
		Expect(few.GetTruncation().GetLimitsReached()).To(ContainElement("max_links"))
		Expect(few.GetTruncation().GetFrontier()).NotTo(BeEmpty())
	})

	It("follows only the kinds and direction asked, and structural links when named", func(ctx SpecContext) {
		w := newWorld(ctx)
		area := w.area(ctx, "Area")
		o := outcome("Goal", "x")
		o.AreaIds = []string{area.GetId()}
		goal := w.record(ctx, o)
		s := w.record(ctx, strategy("Way"))
		w.must(ctx, createRelation("advances", recordRef(s.GetId()), recordRef(goal.GetId())))
		out, err := w.svc.Traverse(ctx, &horizonv1.TraverseRequest{Start: []*horizonv1.ResourceRef{recordRef(goal.GetId())}, Direction: horizonv1.Direction_DIRECTION_OUTGOING})
		Expect(err).NotTo(HaveOccurred())
		Expect(out.GetNodes()).To(HaveLen(1), "advances points into the goal")
		in, err := w.svc.Traverse(ctx, &horizonv1.TraverseRequest{Start: []*horizonv1.ResourceRef{recordRef(goal.GetId())}, Direction: horizonv1.Direction_DIRECTION_INCOMING})
		Expect(err).NotTo(HaveOccurred())
		Expect(ids(in)).To(ContainElement(s.GetId()))
		structural, err := w.svc.Traverse(ctx, &horizonv1.TraverseRequest{Start: []*horizonv1.ResourceRef{recordRef(goal.GetId())},
			StructuralKinds: []horizonv1.StructuralKind{horizonv1.StructuralKind_STRUCTURAL_KIND_AREA_MEMBERSHIP}})
		Expect(err).NotTo(HaveOccurred())
		Expect(ids(structural)).To(ConsistOf(goal.GetId(), area.GetId()), "only structural links, as asked")
	})
})

var _ = Describe("An area boundary is disclosed", Label(testsupport.DBLabel), func() {
	It("excludes the neighbor outside the area and says the boundary excluded it", func(ctx SpecContext) {
		w := newWorld(ctx)
		areaA, areaB := w.area(ctx, "A"), w.area(ctx, "B")
		By("given a relation from a record in area A to a record in area B")
		inA, inB := interest("In A"), interest("In B")
		inA.AreaIds, inB.AreaIds = []string{areaA.GetId()}, []string{areaB.GetId()}
		first, second := w.record(ctx, inA), w.record(ctx, inB)
		w.must(ctx, createRelation("relates_to", recordRef(first.GetId()), recordRef(second.GetId())))

		By("when a traversal from the first is bounded to area A")
		res, err := w.svc.Traverse(ctx, &horizonv1.TraverseRequest{Start: []*horizonv1.ResourceRef{recordRef(first.GetId())}, AreaBoundary: areaScope(areaA.GetId(), true)})
		Expect(err).NotTo(HaveOccurred())

		By("then the second record is excluded, and the response says the boundary excluded a neighbor")
		Expect(ids(res)).To(Equal([]string{first.GetId()}))
		Expect(res.GetTruncation().GetBoundaryExcluded()).To(Equal(int32(1)))
		Expect(res.GetTruncation().GetTruncated()).To(BeTrue())
	})
})

var _ = Describe("Context", Label(testsupport.DBLabel), func() {
	It("is identical across calls at the same snapshot, but for when it was answered", func(ctx SpecContext) {
		w := newWorld(ctx)
		w.record(ctx, outcome("Goal", "x"))
		w.record(ctx, recordOf("inquiry", ""))
		first, err := w.svc.GetContext(ctx, &horizonv1.GetContextRequest{})
		Expect(err).NotTo(HaveOccurred())
		second, err := w.svc.GetContext(ctx, &horizonv1.GetContextRequest{})
		Expect(err).NotTo(HaveOccurred())
		first.GetSnapshot().ObservedAt, second.GetSnapshot().ObservedAt = nil, nil
		Expect(proto.Equal(first, second)).To(BeTrue())
	})

	It("counts what a budget leaves out of a section, and clips long text it names", func(ctx SpecContext) {
		w := newWorld(ctx)
		for range 5 {
			w.record(ctx, recordOf("inquiry", ""))
		}
		long := interest("Long")
		long.Body = string(make([]byte, 0)) + "word "
		for range 200 {
			long.Body += "word "
		}
		w.record(ctx, long)
		res, err := w.svc.GetContext(ctx, &horizonv1.GetContextRequest{
			Sections: []horizonv1.ContextSection{horizonv1.ContextSection_CONTEXT_SECTION_INQUIRIES, horizonv1.ContextSection_CONTEXT_SECTION_INTERESTS},
			Budget:   &horizonv1.ContextBudget{MaxItemsPerSection: 2, MaxCharsPerItem: 50}})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.GetSections()[0].GetItems()).To(HaveLen(2))
		Expect(res.GetSections()[0].GetOmitted()).To(Equal(int32(3)))
		Expect(res.GetSections()[1].GetItems()[0].GetClipped()).To(ContainElement("record.body"))
		Expect(utf8.RuneCountInString(res.GetSections()[1].GetItems()[0].GetResource().GetRecord().GetBody())).To(BeNumerically("<=", 50))
		Expect(res.GetTruncation().GetLimitsReached()).To(ContainElements("max_items_per_section", "max_chars_per_item"))

		tight, err := w.svc.GetContext(ctx, &horizonv1.GetContextRequest{
			Sections: []horizonv1.ContextSection{horizonv1.ContextSection_CONTEXT_SECTION_INQUIRIES},
			Budget:   &horizonv1.ContextBudget{MaxTotalChars: 150}})
		Expect(err).NotTo(HaveOccurred())
		sec := tight.GetSections()[0]
		Expect(int(sec.GetOmitted()) + len(sec.GetItems())).To(Equal(5))
		Expect(sec.GetOmitted()).To(BeNumerically(">", 0))
		Expect(tight.GetTruncation().GetLimitsReached()).To(ContainElement("max_total_chars"))
	})
})

var _ = Describe("Returning to a paused inquiry", Label(testsupport.DBLabel), func() {
	It("brings back the question, open questions, attributed synthesis, and what changed since", func(ctx SpecContext) {
		w := newWorld(ctx)
		area, elsewhere := w.area(ctx, "Craft"), w.area(ctx, "Elsewhere")
		src := w.reference(ctx, "https://example.invalid/conversation")
		inq := &horizonv1.Record{Title: "Which clay?", AreaIds: []string{area.GetId()}, Payload: &horizonv1.Record_Inquiry{Inquiry: &horizonv1.Inquiry{
			Question: "Which clay suits a small kiln?", OpenQuestions: []*horizonv1.OpenQuestion{{Question: "Does stoneware need more heat?"}}}}}
		rec := w.record(ctx, inq)
		syn := addContribution(rec.GetId(), "synthesis", "Earthenware first; stoneware later")
		syn.GetAddContribution().GetContribution().Provenance = &horizonv1.Provenance{
			AttributedTo: &horizonv1.Actor{Name: "Avery Example"},
			Sources:      []*horizonv1.SourceAssociation{{ReferenceId: src.GetId(), SourceTime: timestamppb.New(time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC))}},
		}
		w.must(ctx, syn)

		By("given an inquiry paused with a synthesis contribution, and later edits elsewhere")
		paused := w.must(ctx, transition(rec.GetId(), 1, "inquiry", "paused"))
		other := interest("Unrelated")
		other.AreaIds = []string{elsewhere.GetId()}
		o := w.record(ctx, other)
		w.must(ctx, updateRecord(&horizonv1.UpdateRecordMutation{RecordId: o.GetId(), ExpectedRevision: 1, Patch: &horizonv1.RecordPatch{Body: "Edited"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"body"}}}))

		By("when context is requested for its area since the pause")
		res, err := w.svc.GetContext(ctx, &horizonv1.GetContextRequest{Scope: areaScope(area.GetId(), true), SinceCursor: ptr(paused.GetCursor())})
		Expect(err).NotTo(HaveOccurred())

		By("then the response includes the question, the open questions, the synthesis with its author and source, and the intervening changes")
		section := func(sec horizonv1.ContextSection) *horizonv1.ContextSectionResult {
			for _, s := range res.GetSections() {
				if s.GetSection() == sec {
					return s
				}
			}
			Fail("no section " + sec.String())
			return nil
		}
		inquiry := section(horizonv1.ContextSection_CONTEXT_SECTION_INQUIRIES).GetItems()[0].GetResource().GetRecord()
		Expect(inquiry.GetInquiry().GetQuestion()).To(Equal("Which clay suits a small kiln?"))
		Expect(inquiry.GetInquiry().GetOpenQuestions()[0].GetQuestion()).To(Equal("Does stoneware need more heat?"))
		synthesis := section(horizonv1.ContextSection_CONTEXT_SECTION_SYNTHESES).GetItems()[0].GetResource().GetContribution()
		Expect(synthesis.GetBody()).To(Equal("Earthenware first; stoneware later"))
		Expect(synthesis.GetProvenance().GetAttributedTo().GetName()).To(Equal("Avery Example"))
		Expect(synthesis.GetProvenance().GetSources()[0].GetReferenceId()).To(Equal(src.GetId()))
		Expect(synthesis.GetMeta().GetCreatedAt()).NotTo(BeNil(), "its date")
		Expect(section(horizonv1.ContextSection_CONTEXT_SECTION_REFERENCES).GetItems()[0].GetResource().GetReference().GetId()).To(Equal(src.GetId()))
		Expect(res.GetChanges()).To(HaveLen(2), "the two edits elsewhere after the pause")
		Expect(section(horizonv1.ContextSection_CONTEXT_SECTION_CHANGES).GetOmitted()).To(BeZero())
		Expect(section(horizonv1.ContextSection_CONTEXT_SECTION_INTERESTS).GetItems()).To(BeEmpty(), "the scope is the inquiry's area")
	})
})

func ids(res *horizonv1.TraverseResponse) []string {
	out := []string{}
	for _, n := range res.GetNodes() {
		out = append(out, resourceID(n.GetResource()))
	}
	return out
}

func frontierIDs(res *horizonv1.TraverseResponse) []string {
	out := []string{}
	for _, r := range res.GetTruncation().GetFrontier() {
		out = append(out, r.GetId())
	}
	return out
}

func resourceID(r *horizonv1.Resource) string {
	m := r.ProtoReflect()
	f := m.WhichOneof(m.Descriptor().Oneofs().ByName("resource"))
	inner := m.Get(f).Message()
	return inner.Get(inner.Descriptor().Fields().ByName("id")).String()
}

func typeOf(r *horizonv1.ResourceRef) string {
	return map[horizonv1.ResourceType]string{
		horizonv1.ResourceType_RESOURCE_TYPE_RECORD: "record", horizonv1.ResourceType_RESOURCE_TYPE_CONTRIBUTION: "contribution",
		horizonv1.ResourceType_RESOURCE_TYPE_DECISION: "decision", horizonv1.ResourceType_RESOURCE_TYPE_ASSESSMENT: "assessment",
		horizonv1.ResourceType_RESOURCE_TYPE_REFERENCE: "reference",
	}[r.GetType()]
}

var _ = Describe("Explore review cases", Label(testsupport.DBLabel), func() {
	It("name a matched field when a query's terms sit in different fields", func(ctx SpecContext) {
		w := newWorld(ctx)
		w.record(ctx, outcome("Kiln", "A good glaze"))
		res, err := w.svc.Search(ctx, &horizonv1.SearchRequest{Query: "kiln glaze"})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.GetHits()).To(HaveLen(1))
		var fields []string
		for _, m := range res.GetHits()[0].GetMatches() {
			fields = append(fields, m.GetField())
		}
		Expect(fields).To(ConsistOf("title", "outcome.desired_condition"))
	})

	It("refuse a query with nothing to search for, and kinds with other types", func(ctx SpecContext) {
		w := newWorld(ctx)
		w.record(ctx, interest("Anything"))
		for _, q := range []string{"-zzzz", "the and of"} {
			_, err := w.svc.Search(ctx, &horizonv1.SearchRequest{Query: q})
			Expect(detail(err).GetFieldPath()).To(Equal("query"), q)
		}
		_, err := w.svc.Search(ctx, &horizonv1.SearchRequest{Query: "anything", Kinds: []horizonv1.RecordKind{horizonv1.RecordKind_RECORD_KIND_INTEREST},
			Types: []horizonv1.ResourceType{horizonv1.ResourceType_RESOURCE_TYPE_DECISION}})
		Expect(detail(err).GetFieldPath()).To(Equal("types"))
	})

	It("return every link among the reached resources, even from the deepest level", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b, c := recordRef(w.record(ctx, interest("A")).GetId()), recordRef(w.record(ctx, interest("B")).GetId()), recordRef(w.record(ctx, interest("C")).GetId())
		w.must(ctx, createRelation("relates_to", a, b), createRelation("relates_to", a, c), createRelation("relates_to", b, c))
		res, err := w.svc.Traverse(ctx, &horizonv1.TraverseRequest{Start: []*horizonv1.ResourceRef{a}, MaxDepth: 1})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.GetNodes()).To(HaveLen(3))
		Expect(res.GetLinks()).To(HaveLen(3))
		Expect(res.GetTruncation().GetTruncated()).To(BeFalse(), "nothing was left out")
	})

	It("count each excluded neighbor once and name each frontier resource once", func(ctx SpecContext) {
		w := newWorld(ctx)
		areaA, areaB := w.area(ctx, "A"), w.area(ctx, "B")
		in := func(title, area string) *horizonv1.ResourceRef {
			r := interest(title)
			r.AreaIds = []string{area}
			return recordRef(w.record(ctx, r).GetId())
		}
		s1, s2, x := in("S1", areaA.GetId()), in("S2", areaA.GetId()), in("X", areaB.GetId())
		w.must(ctx, createRelation("informs", recordRef(w.record(ctx, recordOf("inquiry", "")).GetId()), x))
		w.must(ctx, createRelation("relates_to", s1, x), createRelation("relates_to", s2, x))
		bounded, err := w.svc.Traverse(ctx, &horizonv1.TraverseRequest{Start: []*horizonv1.ResourceRef{s1, s2}, AreaBoundary: areaScope(areaA.GetId(), true)})
		Expect(err).NotTo(HaveOccurred())
		Expect(bounded.GetTruncation().GetBoundaryExcluded()).To(Equal(int32(1)))

		y, z := in("Y", areaA.GetId()), in("Z", areaA.GetId())
		w.must(ctx, createRelation("relates_to", s1, y), createRelation("relates_to", s1, z))
		few, err := w.svc.Traverse(ctx, &horizonv1.TraverseRequest{Start: []*horizonv1.ResourceRef{s1}, MaxNodes: 2, MaxDepth: 8})
		Expect(err).NotTo(HaveOccurred())
		seen := map[string]int{}
		for _, f := range few.GetTruncation().GetFrontier() {
			seen[f.GetId()]++
		}
		for id, n := range seen {
			Expect(n).To(Equal(1), id)
		}
	})

	It("refuse a snapshot past the head, and too many start resources", func(ctx SpecContext) {
		w := newWorld(ctx)
		r := recordRef(w.record(ctx, interest("I")).GetId())
		_, err := w.svc.Traverse(ctx, &horizonv1.TraverseRequest{Start: []*horizonv1.ResourceRef{r}, Snapshot: ptr(int64(99999))})
		Expect(detail(err).GetFieldPath()).To(Equal("snapshot"))
		_, err = w.svc.GetResource(ctx, &horizonv1.GetResourceRequest{Selector: &horizonv1.GetResourceRequest_Ref{Ref: r}, Snapshot: ptr(int64(99999))})
		Expect(detail(err).GetFieldPath()).To(Equal("snapshot"))
		many := make([]*horizonv1.ResourceRef, 501)
		for i := range many {
			many[i] = r
		}
		_, err = w.svc.Traverse(ctx, &horizonv1.TraverseRequest{Start: many})
		Expect(detail(err).GetLimitName()).To(Equal("max_traverse_nodes"))
	})

	It("clip only prose, so a tight budget keeps every ID and URI whole", func(ctx SpecContext) {
		w := newWorld(ctx)
		src := w.reference(ctx, "https://example.invalid/a-long-enough-uri")
		inq := w.record(ctx, recordOf("inquiry", ""))
		syn := addContribution(inq.GetId(), "synthesis", "A synthesis long enough to clip")
		syn.GetAddContribution().GetContribution().Provenance = &horizonv1.Provenance{Sources: []*horizonv1.SourceAssociation{{ReferenceId: src.GetId()}}}
		w.must(ctx, syn)
		res, err := w.svc.GetContext(ctx, &horizonv1.GetContextRequest{
			Sections: []horizonv1.ContextSection{horizonv1.ContextSection_CONTEXT_SECTION_SYNTHESES, horizonv1.ContextSection_CONTEXT_SECTION_REFERENCES},
			Budget:   &horizonv1.ContextBudget{MaxCharsPerItem: 10}})
		Expect(err).NotTo(HaveOccurred())
		c := res.GetSections()[0].GetItems()[0]
		Expect(c.GetClipped()).To(Equal([]string{"contribution.body"}))
		Expect(c.GetResource().GetContribution().GetId()).To(HaveLen(26))
		Expect(c.GetResource().GetContribution().GetMeta().GetUri()).NotTo(ContainSubstring("…"))
		ref := res.GetSections()[1].GetItems()[0].GetResource().GetReference()
		Expect(ref.GetId()).To(Equal(src.GetId()))
		Expect(ref.GetUri()).To(Equal("https://example.invalid/a-long-enough-uri"))
	})

	It("list selected strategies and investing commitments only", func(ctx SpecContext) {
		w := newWorld(ctx)
		w.record(ctx, strategy("Proposed way"))
		w.record(ctx, inState(strategy("Chosen way"), "selected"))
		w.record(ctx, commitment("Maybe", w.record(ctx, outcome("Goal", "x")).GetId()))
		res, err := w.svc.GetContext(ctx, &horizonv1.GetContextRequest{Sections: []horizonv1.ContextSection{
			horizonv1.ContextSection_CONTEXT_SECTION_STRATEGIES, horizonv1.ContextSection_CONTEXT_SECTION_COMMITMENTS}})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.GetSections()[0].GetItems()).To(HaveLen(1))
		Expect(res.GetSections()[0].GetItems()[0].GetResource().GetRecord().GetTitle()).To(Equal("Chosen way"))
		Expect(res.GetSections()[1].GetItems()).To(BeEmpty(), "a proposed commitment is not an investment")
	})

	It("keep an archived active commitment, which still counts, but no other archived record", func(ctx SpecContext) {
		w := newWorld(ctx)
		goal := w.record(ctx, inState(outcome("Goal", "x"), "pursuing"))
		c := w.activeCommitment(ctx, goal.GetId())
		gone := w.record(ctx, inState(outcome("Shelved", "y"), "pursuing"))
		for _, id := range []string{c.GetId(), gone.GetId()} {
			w.must(ctx, &horizonv1.Mutation{Operation: &horizonv1.Mutation_ArchiveRecord{ArchiveRecord: &horizonv1.ArchiveRecordMutation{RecordId: id, ExpectedRevision: 1}}})
		}
		res, err := w.svc.GetContext(ctx, &horizonv1.GetContextRequest{Sections: []horizonv1.ContextSection{
			horizonv1.ContextSection_CONTEXT_SECTION_OUTCOMES, horizonv1.ContextSection_CONTEXT_SECTION_COMMITMENTS}})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.GetSections()[0].GetItems()).To(HaveLen(1))
		Expect(res.GetSections()[0].GetItems()[0].GetResource().GetRecord().GetTitle()).To(Equal("Goal"))
		Expect(res.GetSections()[1].GetItems()).To(HaveLen(1))
		kept := res.GetSections()[1].GetItems()[0].GetResource().GetRecord()
		Expect(kept.GetId()).To(Equal(c.GetId()))
		Expect(kept.GetArchived()).To(BeTrue(), "shown as archived, not hidden")
	})
})
