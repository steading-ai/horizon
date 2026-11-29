package domain_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/testsupport"
)

// lifecycle is docs/domain-model.md §5, written out independently of the
// implementation: from each state, the states a transition may reach.
var lifecycle = map[string]map[string][]string{
	"interest": {
		"active": {"dormant", "retired"}, "dormant": {"active", "retired"}, "retired": {"active", "dormant"},
	},
	"inquiry": {
		"open": {"paused", "answered", "closed"}, "paused": {"open", "answered", "closed"},
		"answered": {"open"}, "closed": {"open"},
	},
	"possibility": {
		"open": {"set_aside", "adopted", "rejected"}, "set_aside": {"open", "adopted", "rejected"},
		"adopted": {"open"}, "rejected": {"open"},
	},
	"outcome": {
		"proposed": {"pursuing", "paused", "achieved", "retired"}, "pursuing": {"proposed", "paused", "achieved", "retired"},
		"paused":   {"proposed", "pursuing", "achieved", "retired"},
		"achieved": {"proposed", "pursuing", "paused"}, "retired": {"proposed", "pursuing", "paused"},
	},
	"strategy": {
		"proposed": {"selected", "superseded", "retired"}, "selected": {"proposed", "superseded", "retired"},
		"superseded": {"proposed"}, "retired": {"proposed"},
	},
	"commitment": {
		"proposed": {"active", "withdrawn"}, "active": {"paused", "fulfilled", "withdrawn"},
		"paused": {"active", "fulfilled", "withdrawn"}, "fulfilled": {}, "withdrawn": {},
	},
}

var _ = Describe("Creating a record with only its minimum content", Label(testsupport.DBLabel), func() {
	It("works for every kind, with the effective state and mode stated on the wire and every other default its zero value", func(ctx SpecContext) {
		w := newWorld(ctx)
		target := w.record(ctx, outcome("Target", "A target exists"))
		for _, c := range []struct {
			record       *horizonv1.Record
			kind, state  string
			requiredPath string
		}{
			{&horizonv1.Record{Title: "Curious", Payload: &horizonv1.Record_Interest{Interest: &horizonv1.Interest{}}}, "interest", "active", ""},
			{&horizonv1.Record{Title: "Why", Payload: &horizonv1.Record_Inquiry{Inquiry: &horizonv1.Inquiry{Question: "Why?"}}}, "inquiry", "open", "record.inquiry.question"},
			{&horizonv1.Record{Title: "Maybe", Payload: &horizonv1.Record_Possibility{Possibility: &horizonv1.Possibility{}}}, "possibility", "open", ""},
			{&horizonv1.Record{Title: "Bring about", Payload: &horizonv1.Record_Outcome{Outcome: &horizonv1.Outcome{DesiredCondition: "It is so"}}}, "outcome", "proposed", "record.outcome.desired_condition"},
			{&horizonv1.Record{Title: "How", Payload: &horizonv1.Record_Strategy{Strategy: &horizonv1.Strategy{Approach: "Like this"}}}, "strategy", "proposed", "record.strategy.approach"},
			{&horizonv1.Record{Title: "Invest", Payload: &horizonv1.Record_Commitment{Commitment: &horizonv1.Commitment{TargetId: target.GetId(), Scope: "A week"}}}, "commitment", "proposed", "record.commitment.scope"},
		} {
			By(c.kind)
			res := w.must(ctx, createRecord(c.record))
			Expect(res.GetChanged()).To(BeTrue())
			r := res.GetResources()[0].GetResource().GetRecord()
			Expect(codec.EnumName(r.GetKind())).To(Equal(c.kind))
			Expect(state(r)).To(Equal(c.state))
			Expect(r.GetBody()).To(BeEmpty())
			Expect(r.GetAreaIds()).To(BeEmpty())
			Expect(r.GetTags()).To(BeEmpty())
			Expect(r.GetArchived()).To(BeFalse())
			Expect(r.GetMeta().GetRevision()).To(Equal(int64(1)))
			Expect(r.GetProvenance()).To(BeNil(), "missing provenance stays unknown; the writer does not imply a direct statement")

			wire, err := codec.Marshal(r)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(wire)).NotTo(ContainSubstring(`"archived":true`))
			Expect(string(wire)).NotTo(ContainSubstring(`"body"`), "an empty body is proto3's zero value, absent from JSON (docs/api.md §4)")
			Expect(string(wire)).To(ContainSubstring(fmt.Sprintf(`"state":"%s"`, c.state)), "the effective state is on the wire")
			if c.kind == "outcome" {
				Expect(r.GetOutcome().GetMode()).To(Equal(horizonv1.OutcomeMode_OUTCOME_MODE_ACHIEVE))
				Expect(string(wire)).To(ContainSubstring(`"mode":"achieve"`), "the effective mode is on the wire")
			}

			if c.requiredPath != "" {
				By(c.kind + " without its minimum content")
				bare := proto.Clone(c.record).(*horizonv1.Record)
				m := payload(bare)
				name := c.requiredPath[strings.LastIndex(c.requiredPath, ".")+1:]
				m.Clear(m.Descriptor().Fields().ByName(protoreflect.Name(name)))
				_, err := w.apply(ctx, createRecord(bare))
				Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_FIELD))
				Expect(detail(err).GetFieldPath()).To(Equal(c.requiredPath))
			}
		}
		_, err := w.apply(ctx, createRecord(&horizonv1.Record{Payload: &horizonv1.Record_Interest{Interest: &horizonv1.Interest{}}}))
		Expect(detail(err).GetFieldPath()).To(Equal("record.title"))
		_, err = w.apply(ctx, createRecord(&horizonv1.Record{Title: "No kind"}))
		Expect(detail(err).GetFieldPath()).To(Equal("record.payload"))
	})

	It("keeps a target date as the calendar date it was given", func(ctx SpecContext) {
		w := newWorld(ctx)
		o := outcome("Dated", "By then")
		o.GetOutcome().TargetDate = ptr("2027-03-01")
		r := w.record(ctx, o)
		Expect(r.GetOutcome().GetTargetDate()).To(Equal("2027-03-01"))
		Expect(w.getRecord(ctx, r.GetId()).GetOutcome().GetTargetDate()).To(Equal("2027-03-01"))

		bad := outcome("Bad date", "Never")
		bad.GetOutcome().TargetDate = ptr("2027-02-30")
		_, err := w.apply(ctx, createRecord(bad))
		Expect(detail(err).GetFieldPath()).To(Equal("record.outcome.target_date"))
	})

	It("accepts another initial state only when its guards hold", func(ctx SpecContext) {
		w := newWorld(ctx)
		r := w.record(ctx, inState(outcome("Already", "Done"), "achieved"))
		Expect(state(r)).To(Equal("achieved"))

		maintain := inState(outcome("Keep", "Kept"), "achieved")
		maintain.GetOutcome().Mode = horizonv1.OutcomeMode_OUTCOME_MODE_MAINTAIN
		_, err := w.apply(ctx, createRecord(maintain))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_TRANSITION))

		_, err = w.apply(ctx, createRecord(inState(possibility("Taken"), "adopted")))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_MISSING_ADOPTION_TARGET))
	})

	It("gives unnamed criteria fresh local IDs and refuses a repeated one", func(ctx SpecContext) {
		w := newWorld(ctx)
		o := outcome("Measured", "Measured well")
		o.GetOutcome().Criteria = []*horizonv1.Criterion{{Description: "first"}, {Id: "named", Description: "second"}}
		r := w.record(ctx, o)
		Expect(r.GetOutcome().GetCriteria()[0].GetId()).To(MatchRegexp(`^[a-z0-9]{26}$`))
		Expect(r.GetOutcome().GetCriteria()[1].GetId()).To(Equal("named"))

		o.GetOutcome().Criteria = []*horizonv1.Criterion{{Id: "same"}, {Id: "same"}}
		_, err := w.apply(ctx, createRecord(o))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_LOCAL_ID_REUSED))
		Expect(detail(err).GetFieldPath()).To(Equal("record.outcome.criteria[1].id"))
	})
})

var _ = Describe("Record transitions", Label(testsupport.DBLabel), func() {
	It("permit exactly the docs/domain-model.md §5 table, naming the allowed states on refusal", func(ctx SpecContext) {
		w := newWorld(ctx)
		target := w.record(ctx, outcome("Adoption target", "Adopted into"))
		basis := w.reference(ctx, "https://example.invalid/delegation")
		for kind, table := range lifecycle {
			for from, allowed := range table {
				if kind == "strategy" && from == "superseded" {
					continue // reaching superseded needs a supersedes relation, from horizon#9
				}
				for to := range table {
					if to == from {
						continue
					}
					if kind == "strategy" && to == "superseded" {
						continue // covered below: it needs a replacement link
					}
					rec := recordOf(kind, target.GetId())
					if kind == "commitment" {
						// Investing states need a complete authority basis
						// (horizon#11); the table is about transitions.
						rec.GetCommitment().AuthorityBasis = &horizonv1.AuthorityBasis{Kind: horizonv1.AuthorityKind_AUTHORITY_KIND_EXISTING_DELEGATION, Explanation: "Delegated", ReferenceIds: []string{basis.GetId()}}
						rec.GetCommitment().DecisionMaker = &horizonv1.Actor{Name: "Avery Example"}
					}
					r := w.record(ctx, inState(rec, from))
					_, err := w.apply(ctx, transition(r.GetId(), 1, kind, to))
					if slices.Contains(allowed, to) {
						Expect(err).NotTo(HaveOccurred(), "%s %s → %s", kind, from, to)
						Expect(state(w.getRecord(ctx, r.GetId()))).To(Equal(to))
						continue
					}
					Expect(err).To(HaveOccurred(), "%s %s → %s", kind, from, to)
					d := detail(err)
					Expect(d.GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_TRANSITION), "%s %s → %s", kind, from, to)
					Expect(d.GetAllowed()).To(ConsistOf(allowed), "%s %s → %s", kind, from, to)
					Expect(d.GetMutationIndex()).To(Equal(int32(0)))
				}
			}
		}
	})

	It("refuse superseding a strategy with no replacement linked to it", func(ctx SpecContext) {
		w := newWorld(ctx)
		r := w.record(ctx, strategy("Old way"))
		_, err := w.apply(ctx, transition(r.GetId(), 1, "strategy", "superseded"))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_MISSING_REPLACEMENT))
	})

	It("refuse a state of another kind as invalid_argument", func(ctx SpecContext) {
		w := newWorld(ctx)
		r := w.record(ctx, interest("Curious"))
		_, err := w.apply(ctx, transition(r.GetId(), 1, "outcome", "pursuing"))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_FIELD))
		Expect(detail(err).GetFieldPath()).To(Equal("to.outcome"))
	})

	It("record their reason on the revision, and cascade to nothing", func(ctx SpecContext) {
		w := newWorld(ctx)
		o := w.record(ctx, outcome("Goal", "Reached"))
		c := w.record(ctx, commitment("Invest", o.GetId()))
		t := transition(o.GetId(), 1, "outcome", "pursuing")
		t.GetTransitionRecord().Reason = "We started"
		res := w.must(ctx, t)
		cs, err := w.svc.GetChangeSet(ctx, &horizonv1.GetChangeSetRequest{Id: res.GetChangesetId()})
		Expect(err).NotTo(HaveOccurred())
		Expect(cs.GetChangeset().GetEntries()).To(HaveLen(1))
		Expect(cs.GetChangeset().GetEntries()[0].GetReason()).To(Equal("We started"))
		Expect(w.getRecord(ctx, c.GetId()).GetMeta().GetRevision()).To(Equal(int64(1)), "the commitment is untouched")
	})

	It("make no revision for a transition to the current state", func(ctx SpecContext) {
		w := newWorld(ctx)
		r := w.record(ctx, interest("Steady"))
		Expect(w.must(ctx, transition(r.GetId(), 1, "interest", "active")).GetChanged()).To(BeFalse())
	})
})

var _ = Describe("A maintain-mode outcome", Label(testsupport.DBLabel), func() {
	It("cannot become achieved", func(ctx SpecContext) {
		w := newWorld(ctx)
		o := outcome("Keep it running", "It runs")
		o.GetOutcome().Mode = horizonv1.OutcomeMode_OUTCOME_MODE_MAINTAIN
		r := w.record(ctx, inState(o, "pursuing"))
		_, err := w.apply(ctx, transition(r.GetId(), 1, "outcome", "achieved"))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_TRANSITION))
		Expect(detail(err).GetAllowed()).NotTo(ContainElement("achieved"))
	})

	It("can be switched to from achieved only with a compatible state in the same ChangeSet", func(ctx SpecContext) {
		w := newWorld(ctx)
		r := w.record(ctx, inState(outcome("Done once", "Done"), "achieved"))
		toMaintain := updateRecord(&horizonv1.UpdateRecordMutation{
			RecordId: r.GetId(), ExpectedRevision: 1,
			Patch:      &horizonv1.RecordPatch{Payload: &horizonv1.RecordPatch_Outcome{Outcome: &horizonv1.OutcomePatch{Mode: horizonv1.OutcomeMode_OUTCOME_MODE_MAINTAIN}}},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"outcome.mode"}},
		})
		_, err := w.apply(ctx, toMaintain)
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_TRANSITION))
		Expect(w.getRecord(ctx, r.GetId()).GetMeta().GetRevision()).To(Equal(int64(1)))

		res := w.must(ctx, toMaintain, transition(r.GetId(), 1, "outcome", "pursuing"))
		got := res.GetResources()[0].GetResource().GetRecord()
		Expect(got.GetOutcome().GetMode()).To(Equal(horizonv1.OutcomeMode_OUTCOME_MODE_MAINTAIN))
		Expect(state(got)).To(Equal("pursuing"))
		Expect(got.GetMeta().GetRevision()).To(Equal(int64(2)), "one revision for both mutations")
	})
})

var _ = Describe("Updating a record", Label(testsupport.DBLabel), func() {
	var w world
	var r *horizonv1.Record
	BeforeEach(func(ctx SpecContext) {
		w = newWorld(ctx)
		i := interest("Original")
		i.Body = "Original body"
		i.GetInterest().Focus = ptr("A focus")
		r = w.record(ctx, i)
	})
	update := func(patch *horizonv1.RecordPatch, set, clear []string) *horizonv1.Mutation {
		m := &horizonv1.UpdateRecordMutation{RecordId: r.GetId(), ExpectedRevision: 1, Patch: patch, UpdateMask: &fieldmaskpb.FieldMask{Paths: set}}
		if clear != nil {
			m.ClearMask = &fieldmaskpb.FieldMask{Paths: clear}
		}
		return updateRecord(m)
	}

	It("leaves an omitted field unchanged and assigns a masked one, even to empty", func(ctx SpecContext) {
		res := w.must(ctx, update(&horizonv1.RecordPatch{Title: "Ignored", Body: ""}, []string{"body"}, nil))
		got := res.GetResources()[0].GetResource().GetRecord()
		Expect(got.GetTitle()).To(Equal("Original"))
		Expect(got.GetBody()).To(BeEmpty())
		Expect(got.GetInterest().GetFocus()).To(Equal("A focus"))
	})

	It("clears an optional field named in clear_mask", func(ctx SpecContext) {
		res := w.must(ctx, update(&horizonv1.RecordPatch{}, nil, []string{"interest.focus"}))
		Expect(res.GetResources()[0].GetResource().GetRecord().GetInterest().Focus).To(BeNil())
	})

	It("refuses clearing a required field", func(ctx SpecContext) {
		_, err := w.apply(ctx, update(&horizonv1.RecordPatch{}, nil, []string{"title"}))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_MASK))
		Expect(w.getRecord(ctx, r.GetId()).GetTitle()).To(Equal("Original"))
	})

	It("refuses a field named in both masks", func(ctx SpecContext) {
		_, err := w.apply(ctx, update(&horizonv1.RecordPatch{Body: "x"}, []string{"body"}, []string{"body"}))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_MASK))
	})

	It("refuses another kind's payload, since kind never changes", func(ctx SpecContext) {
		_, err := w.apply(ctx, update(&horizonv1.RecordPatch{Payload: &horizonv1.RecordPatch_Outcome{Outcome: &horizonv1.OutcomePatch{DesiredCondition: "x"}}}, []string{"outcome.desired_condition"}, nil))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_FIELD))
	})

	It("replaces a repeated field whole", func(ctx SpecContext) {
		w.must(ctx, update(&horizonv1.RecordPatch{Tags: []string{"a", "b"}}, []string{"tags"}, nil))
		res := w.must(ctx, updateRecord(&horizonv1.UpdateRecordMutation{RecordId: r.GetId(), ExpectedRevision: 2, Patch: &horizonv1.RecordPatch{Tags: []string{"c"}}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"tags"}}}))
		Expect(res.GetResources()[0].GetResource().GetRecord().GetTags()).To(Equal([]string{"c"}))
	})

	It("refuses a stale expected revision", func(ctx SpecContext) {
		w.must(ctx, update(&horizonv1.RecordPatch{Body: "first"}, []string{"body"}, nil))
		_, err := w.apply(ctx, update(&horizonv1.RecordPatch{Body: "second"}, []string{"body"}, nil))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_REVISION_CONFLICT))
		Expect(detail(err).GetCurrentRevision()).To(Equal(int64(2)))
	})

	It("refuses reusing a criterion ID for a different measure", func(ctx SpecContext) {
		o := outcome("Users", "People use it")
		o.GetOutcome().Criteria = []*horizonv1.Criterion{{Id: "criterion-users", Description: "users", Unit: "users", Target: &horizonv1.NumericTarget{Operator: horizonv1.ComparisonOperator_COMPARISON_OPERATOR_GTE, DecimalValue: "2"}}}
		rec := w.record(ctx, o)
		changed := &horizonv1.Criterion{Id: "criterion-users", Description: "deployments", Unit: "deployments", Target: &horizonv1.NumericTarget{Operator: horizonv1.ComparisonOperator_COMPARISON_OPERATOR_GTE, DecimalValue: "2"}}
		_, err := w.apply(ctx, updateRecord(&horizonv1.UpdateRecordMutation{RecordId: rec.GetId(), ExpectedRevision: 1,
			Patch:      &horizonv1.RecordPatch{Payload: &horizonv1.RecordPatch_Outcome{Outcome: &horizonv1.OutcomePatch{Criteria: []*horizonv1.Criterion{changed}}}},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"outcome.criteria"}}}))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_LOCAL_ID_REUSED))

		changed.Id = "criterion-deployments"
		res := w.must(ctx, updateRecord(&horizonv1.UpdateRecordMutation{RecordId: rec.GetId(), ExpectedRevision: 1,
			Patch:      &horizonv1.RecordPatch{Payload: &horizonv1.RecordPatch_Outcome{Outcome: &horizonv1.OutcomePatch{Criteria: []*horizonv1.Criterion{changed}}}},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"outcome.criteria"}}}))
		Expect(res.GetChanged()).To(BeTrue())
		old, err := w.svc.GetResource(ctx, &horizonv1.GetResourceRequest{Selector: &horizonv1.GetResourceRequest_Ref{Ref: recordRef(rec.GetId())}, Revision: ptr(int64(1))})
		Expect(err).NotTo(HaveOccurred())
		Expect(old.GetResource().GetRecord().GetOutcome().GetCriteria()[0].GetId()).To(Equal("criterion-users"), "the earlier revision keeps its criterion")
	})
})

var _ = Describe("Area membership", Label(testsupport.DBLabel), func() {
	It("is a revision of the record, and an area query with descendants returns a record in two of them once", func(ctx SpecContext) {
		w := newWorld(ctx)
		parent := w.area(ctx, "Parent")
		left, right := w.area(ctx, "Left", parent.GetId()), w.area(ctx, "Right", parent.GetId())
		deep := w.area(ctx, "Deep", left.GetId())
		both := w.record(ctx, interest("In both"))
		loose := w.record(ctx, interest("Unassigned"))
		direct := w.record(ctx, interest("Direct"))

		res := w.must(ctx, setAreas(both.GetId(), 1, right.GetId(), deep.GetId(), right.GetId()))
		got := res.GetResources()[0].GetResource().GetRecord()
		Expect(got.GetMeta().GetRevision()).To(Equal(int64(2)))
		Expect(got.GetAreaIds()).To(ConsistOf(right.GetId(), deep.GetId()))
		w.must(ctx, setAreas(direct.GetId(), 1, parent.GetId()))

		Expect(w.titles(ctx, &horizonv1.ListRecordsRequest{Scope: areaScope(parent.GetId(), true)})).To(ConsistOf("In both", "Direct"))
		Expect(w.titles(ctx, &horizonv1.ListRecordsRequest{Scope: areaScope(parent.GetId(), false)})).To(ConsistOf("Direct"))
		Expect(w.titles(ctx, &horizonv1.ListRecordsRequest{Scope: areaScope(left.GetId(), true)})).To(ConsistOf("In both"))
		Expect(w.titles(ctx, &horizonv1.ListRecordsRequest{Scope: &horizonv1.Scope{Scope: &horizonv1.Scope_Unassigned{Unassigned: &horizonv1.Unit{}}}})).To(ConsistOf("Unassigned"))
		Expect(w.titles(ctx, &horizonv1.ListRecordsRequest{})).To(HaveLen(3))
		_ = loose

		_, err := w.apply(ctx, setAreas(both.GetId(), 2, "01ARZ3NDEKTSV4RRFFQ69G5FAV"))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_NOT_FOUND))
		_, err = w.svc.ListRecords(ctx, &horizonv1.ListRecordsRequest{Scope: areaScope("01ARZ3NDEKTSV4RRFFQ69G5FAV", true)})
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_NOT_FOUND))
	})
})

var _ = Describe("Listing records", Label(testsupport.DBLabel), func() {
	It("reads three pages at the snapshot of the first while another client edits", func(ctx SpecContext) {
		w := newWorld(ctx)
		var ids []string
		for i := range 8 {
			ids = append(ids, w.record(ctx, interest(fmt.Sprintf("R%d", i))).GetId())
		}
		req := &horizonv1.ListRecordsRequest{PageSize: 3}
		first, err := w.svc.ListRecords(ctx, req)
		Expect(err).NotTo(HaveOccurred())
		Expect(titlesOf(first)).To(Equal([]string{"R7", "R6", "R5"}), "most recently updated first")

		By("another client renames a record on a later page, which moves it to the front of the current order, and adds one")
		w.must(ctx, updateRecord(&horizonv1.UpdateRecordMutation{RecordId: ids[1], ExpectedRevision: 1, Patch: &horizonv1.RecordPatch{Title: "Renamed"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}}}))
		w.record(ctx, interest("Newcomer"))
		Expect(w.titles(ctx, &horizonv1.ListRecordsRequest{})[:2]).To(Equal([]string{"Newcomer", "Renamed"}))

		second, err := w.svc.ListRecords(ctx, &horizonv1.ListRecordsRequest{PageSize: 3, PageToken: first.GetNextPageToken()})
		Expect(err).NotTo(HaveOccurred())
		third, err := w.svc.ListRecords(ctx, &horizonv1.ListRecordsRequest{PageSize: 3, PageToken: second.GetNextPageToken()})
		Expect(err).NotTo(HaveOccurred())
		Expect(titlesOf(second)).To(Equal([]string{"R4", "R3", "R2"}))
		Expect(titlesOf(third)).To(Equal([]string{"R1", "R0"}))
		Expect(third.GetNextPageToken()).To(BeEmpty())
		Expect(third.GetRecords()[0].GetMeta().GetRevision()).To(Equal(int64(1)), "the version current when the first page was read")
		Expect(second.GetSnapshot().GetWatermark()).To(Equal(first.GetSnapshot().GetWatermark()))
		Expect(third.GetSnapshot().GetWatermark()).To(Equal(first.GetSnapshot().GetWatermark()))

		By("a token continues only its own query")
		_, err = w.svc.ListRecords(ctx, &horizonv1.ListRecordsRequest{PageSize: 3, PageToken: first.GetNextPageToken(), Sort: horizonv1.RecordSort_RECORD_SORT_TITLE_ASC})
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_PAGE_TOKEN))
	})

	It("sorts stably with the ID as tie-breaker, in every order", func(ctx SpecContext) {
		w := newWorld(ctx)
		var same []string
		for range 3 {
			same = append(same, w.record(ctx, interest("Same")).GetId())
		}
		w.record(ctx, interest("Alpha"))
		slices.Sort(same)
		res, err := w.svc.ListRecords(ctx, &horizonv1.ListRecordsRequest{Sort: horizonv1.RecordSort_RECORD_SORT_TITLE_ASC})
		Expect(err).NotTo(HaveOccurred())
		Expect(titlesOf(res)).To(Equal([]string{"Alpha", "Same", "Same", "Same"}))
		Expect(idsOf(res)[1:]).To(Equal(same))

		for _, sort := range []horizonv1.RecordSort{horizonv1.RecordSort_RECORD_SORT_TITLE_ASC, horizonv1.RecordSort_RECORD_SORT_CREATED_ASC, horizonv1.RecordSort_RECORD_SORT_UPDATED_DESC} {
			all, err := w.svc.ListRecords(ctx, &horizonv1.ListRecordsRequest{Sort: sort})
			Expect(err).NotTo(HaveOccurred())
			var paged []string
			token := ""
			for {
				page, err := w.svc.ListRecords(ctx, &horizonv1.ListRecordsRequest{Sort: sort, PageSize: 1, PageToken: token})
				Expect(err).NotTo(HaveOccurred())
				paged = append(paged, idsOf(page)...)
				if token = page.GetNextPageToken(); token == "" {
					break
				}
			}
			Expect(paged).To(Equal(idsOf(all)), sort.String())
		}
		created, err := w.svc.ListRecords(ctx, &horizonv1.ListRecordsRequest{Sort: horizonv1.RecordSort_RECORD_SORT_CREATED_ASC})
		Expect(err).NotTo(HaveOccurred())
		Expect(titlesOf(created)[3]).To(Equal("Alpha"))
	})

	It("filters by kind, typed state, tags, update range, and external key, and refuses a state its kinds exclude", func(ctx SpecContext) {
		w := newWorld(ctx)
		tagged := interest("Tagged")
		tagged.Tags = []string{"mode:explore", "x"}
		w.record(ctx, tagged)
		dormant := w.record(ctx, inState(interest("Dormant"), "dormant"))
		w.record(ctx, outcome("Goal", "Done"))
		keyed := w.must(ctx, &horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRecord{CreateRecord: &horizonv1.CreateRecordMutation{Record: &horizonv1.Record{
			Title: "Keyed", Payload: &horizonv1.Record_Possibility{Possibility: &horizonv1.Possibility{}},
			ExternalKeys: []*horizonv1.ExternalKey{{Namespace: "spec", Key: "k1"}},
		}}}}).GetResources()[0].GetResource().GetRecord()

		Expect(w.titles(ctx, &horizonv1.ListRecordsRequest{Kinds: []horizonv1.RecordKind{horizonv1.RecordKind_RECORD_KIND_INTEREST}})).To(ConsistOf("Tagged", "Dormant"))
		Expect(w.titles(ctx, &horizonv1.ListRecordsRequest{States: []*horizonv1.RecordState{stateOf("interest", "dormant"), stateOf("outcome", "proposed")}})).To(ConsistOf("Dormant", "Goal"))
		Expect(w.titles(ctx, &horizonv1.ListRecordsRequest{Tags: []string{"mode:explore"}})).To(ConsistOf("Tagged"))
		Expect(w.titles(ctx, &horizonv1.ListRecordsRequest{Tags: []string{"mode:explore", "absent"}})).To(BeEmpty())
		Expect(w.titles(ctx, &horizonv1.ListRecordsRequest{ExternalKey: &horizonv1.ExternalKey{Namespace: "spec", Key: "k1"}})).To(ConsistOf("Keyed"))
		Expect(w.titles(ctx, &horizonv1.ListRecordsRequest{ExternalKey: &horizonv1.ExternalKey{Namespace: "spec", Key: "nobody"}})).To(BeEmpty())

		at := keyed.GetMeta().GetUpdatedAt()
		Expect(w.titles(ctx, &horizonv1.ListRecordsRequest{UpdatedAfter: at})).To(ConsistOf("Keyed"))
		Expect(w.titles(ctx, &horizonv1.ListRecordsRequest{UpdatedBefore: dormant.GetMeta().GetUpdatedAt()})).To(ConsistOf("Tagged"))

		_, err := w.svc.ListRecords(ctx, &horizonv1.ListRecordsRequest{Kinds: []horizonv1.RecordKind{horizonv1.RecordKind_RECORD_KIND_OUTCOME}, States: []*horizonv1.RecordState{stateOf("interest", "active")}})
		Expect(detail(err).GetFieldPath()).To(Equal("states[0]"))
		_, err = w.svc.ListRecords(ctx, &horizonv1.ListRecordsRequest{UpdatedAfter: at, UpdatedBefore: at})
		Expect(detail(err).GetFieldPath()).To(Equal("updated_before"))
	})

	It("returns a summary view without the body or long typed fields", func(ctx SpecContext) {
		w := newWorld(ctx)
		o := outcome("Summarized", "A long desired condition")
		o.Body = "A long body"
		o.GetOutcome().TargetDate = ptr("2027-01-01")
		w.record(ctx, o)
		res, err := w.svc.ListRecords(ctx, &horizonv1.ListRecordsRequest{View: horizonv1.RecordView_RECORD_VIEW_SUMMARY})
		Expect(err).NotTo(HaveOccurred())
		got := res.GetRecords()[0]
		Expect(got.GetTitle()).To(Equal("Summarized"))
		Expect(got.GetBody()).To(BeEmpty())
		Expect(got.GetOutcome().GetDesiredCondition()).To(BeEmpty())
		Expect(got.GetOutcome().GetTargetDate()).To(Equal("2027-01-01"))
		Expect(state(got)).To(Equal("proposed"))
	})
})

var _ = Describe("Adoption preserves the possibility", Label(testsupport.DBLabel), func() {
	It("keeps the possibility's ID, kind, and history, and lists the outcome as its adoption target", func(ctx SpecContext) {
		w := newWorld(ctx)
		By("given an open possibility")
		p := w.record(ctx, possibility("Could do this"))

		By("when it is adopted by creating an outcome in the same ChangeSet")
		res := w.must(ctx,
			&horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRecord{CreateRecord: &horizonv1.CreateRecordMutation{Alias: "goal", Record: outcome("Do this", "Done")}}},
			&horizonv1.Mutation{Operation: &horizonv1.Mutation_AdoptPossibility{AdoptPossibility: &horizonv1.AdoptPossibilityMutation{PossibilityId: p.GetId(), ExpectedRevision: 1, TargetIds: []string{"goal"}, Reason: "Worth doing"}}},
		)
		Expect(res.GetAliases()).To(HaveLen(1))
		goal := res.GetAliases()[0].GetResource().GetId()

		By("then the possibility keeps its ID, kind, and history, and lists the outcome as its adoption target")
		got := w.getRecord(ctx, p.GetId())
		Expect(got.GetId()).To(Equal(p.GetId()))
		Expect(got.GetKind()).To(Equal(horizonv1.RecordKind_RECORD_KIND_POSSIBILITY))
		Expect(state(got)).To(Equal("adopted"))
		Expect(got.GetPossibility().GetAdoptionTargetIds()).To(Equal([]string{goal}))
		history, err := w.svc.GetResourceHistory(ctx, &horizonv1.GetResourceHistoryRequest{Ref: recordRef(p.GetId())})
		Expect(err).NotTo(HaveOccurred())
		Expect(history.GetEntries()).To(HaveLen(2))

		By("reconsidering it keeps the historical target link")
		w.must(ctx, transition(p.GetId(), 2, "possibility", "open"))
		Expect(w.getRecord(ctx, p.GetId()).GetPossibility().GetAdoptionTargetIds()).To(Equal([]string{goal}))
	})

	It("refuses adopting without a target, or as a kind a possibility does not become", func(ctx SpecContext) {
		w := newWorld(ctx)
		p := w.record(ctx, possibility("Could"))
		_, err := w.apply(ctx, adopt(p.GetId(), 1))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_MISSING_ADOPTION_TARGET))
		other := w.record(ctx, interest("Not a target kind"))
		_, err = w.apply(ctx, adopt(p.GetId(), 1, other.GetId()))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_FIELD))
		_, err = w.apply(ctx, transition(p.GetId(), 1, "possibility", "adopted"))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_MISSING_ADOPTION_TARGET))
	})
})

var _ = Describe("Archive is not a state change", Label(testsupport.DBLabel), func() {
	It("leaves a pursuing outcome pursuing, out of default lists, and in lists that include archived records", func(ctx SpecContext) {
		w := newWorld(ctx)
		By("given a pursuing outcome")
		r := w.record(ctx, inState(outcome("Underway", "Done"), "pursuing"))

		By("when it is archived")
		w.must(ctx, &horizonv1.Mutation{Operation: &horizonv1.Mutation_ArchiveRecord{ArchiveRecord: &horizonv1.ArchiveRecordMutation{RecordId: r.GetId(), ExpectedRevision: 1}}})

		By("then it is still pursuing, is left out of default lists, and is returned when archived records are included")
		got := w.getRecord(ctx, r.GetId())
		Expect(got.GetArchived()).To(BeTrue())
		Expect(state(got)).To(Equal("pursuing"))
		def, err := w.svc.ListRecords(ctx, &horizonv1.ListRecordsRequest{})
		Expect(err).NotTo(HaveOccurred())
		Expect(def.GetRecords()).To(BeEmpty())
		Expect(def.GetArchivedExcluded()).To(BeTrue())
		Expect(w.titles(ctx, &horizonv1.ListRecordsRequest{Archive: horizonv1.ArchiveFilter_ARCHIVE_FILTER_INCLUDE})).To(ConsistOf("Underway"))
		Expect(w.titles(ctx, &horizonv1.ListRecordsRequest{Archive: horizonv1.ArchiveFilter_ARCHIVE_FILTER_ONLY})).To(ConsistOf("Underway"))

		By("restoring it brings it back")
		w.must(ctx, &horizonv1.Mutation{Operation: &horizonv1.Mutation_RestoreRecord{RestoreRecord: &horizonv1.RestoreRecordMutation{RecordId: r.GetId(), ExpectedRevision: 2}}})
		again, err := w.svc.ListRecords(ctx, &horizonv1.ListRecordsRequest{})
		Expect(err).NotTo(HaveOccurred())
		Expect(titlesOf(again)).To(ConsistOf("Underway"))
		Expect(again.GetArchivedExcluded()).To(BeFalse())
	})
})

// record creates a record and returns it.
func (w world) record(ctx context.Context, r *horizonv1.Record) *horizonv1.Record {
	GinkgoHelper()
	return w.must(ctx, createRecord(r)).GetResources()[0].GetResource().GetRecord()
}

// getRecord is a record's current state.
func (w world) getRecord(ctx context.Context, id string) *horizonv1.Record {
	GinkgoHelper()
	res, err := w.svc.GetResource(ctx, &horizonv1.GetResourceRequest{Selector: &horizonv1.GetResourceRequest_Ref{Ref: recordRef(id)}})
	Expect(err).NotTo(HaveOccurred())
	return res.GetResource().GetRecord()
}

// titles are the listed records' titles, in order, across every page.
func (w world) titles(ctx context.Context, req *horizonv1.ListRecordsRequest) []string {
	GinkgoHelper()
	res, err := w.svc.ListRecords(ctx, req)
	Expect(err).NotTo(HaveOccurred())
	Expect(res.GetNextPageToken()).To(BeEmpty())
	return titlesOf(res)
}

func titlesOf(res *horizonv1.ListRecordsResponse) []string {
	out := []string{}
	for _, r := range res.GetRecords() {
		out = append(out, r.GetTitle())
	}
	return out
}

func idsOf(res *horizonv1.ListRecordsResponse) []string {
	out := []string{}
	for _, r := range res.GetRecords() {
		out = append(out, r.GetId())
	}
	return out
}

func recordRef(id string) *horizonv1.ResourceRef {
	return &horizonv1.ResourceRef{Type: horizonv1.ResourceType_RESOURCE_TYPE_RECORD, Id: id}
}

func areaScope(id string, descendants bool) *horizonv1.Scope {
	return &horizonv1.Scope{Scope: &horizonv1.Scope_Area{Area: &horizonv1.AreaScope{AreaId: id, IncludeDescendants: descendants}}}
}

func interest(title string) *horizonv1.Record {
	return &horizonv1.Record{Title: title, Payload: &horizonv1.Record_Interest{Interest: &horizonv1.Interest{}}}
}

func possibility(title string) *horizonv1.Record {
	return &horizonv1.Record{Title: title, Payload: &horizonv1.Record_Possibility{Possibility: &horizonv1.Possibility{}}}
}

func outcome(title, condition string) *horizonv1.Record {
	return &horizonv1.Record{Title: title, Payload: &horizonv1.Record_Outcome{Outcome: &horizonv1.Outcome{DesiredCondition: condition}}}
}

func strategy(title string) *horizonv1.Record {
	return &horizonv1.Record{Title: title, Payload: &horizonv1.Record_Strategy{Strategy: &horizonv1.Strategy{Approach: "An approach"}}}
}

func commitment(title, target string) *horizonv1.Record {
	return &horizonv1.Record{Title: title, Payload: &horizonv1.Record_Commitment{Commitment: &horizonv1.Commitment{TargetId: target, Scope: "A scope"}}}
}

// recordOf is a minimal record of a kind; a possibility names target as
// its adoption target, so it may enter adopted.
func recordOf(kind, target string) *horizonv1.Record {
	switch kind {
	case "interest":
		return interest("An interest")
	case "inquiry":
		return &horizonv1.Record{Title: "An inquiry", Payload: &horizonv1.Record_Inquiry{Inquiry: &horizonv1.Inquiry{Question: "Why?"}}}
	case "possibility":
		p := possibility("A possibility")
		p.GetPossibility().AdoptionTargetIds = []string{target}
		return p
	case "outcome":
		return outcome("An outcome", "So")
	case "strategy":
		return strategy("A strategy")
	case "commitment":
		return commitment("A commitment", target)
	}
	panic(kind)
}

// payload is a record's typed payload.
func payload(r *horizonv1.Record) protoreflect.Message {
	m := r.ProtoReflect()
	return m.Mutable(m.WhichOneof(m.Descriptor().Oneofs().ByName("payload"))).Message()
}

// inState sets a record's state by its short name.
func inState(r *horizonv1.Record, name string) *horizonv1.Record {
	p := payload(r)
	f := p.Descriptor().Fields().ByName("state")
	v, ok := codec.Value(f.Enum(), name)
	Expect(ok).To(BeTrue(), name)
	p.Set(f, protoreflect.ValueOfEnum(v.Number()))
	return r
}

// state is a record's state by its short name.
func state(r *horizonv1.Record) string {
	p := payload(r)
	f := p.Descriptor().Fields().ByName("state")
	return codec.Short(f.Enum(), string(f.Enum().Values().ByNumber(p.Get(f).Enum()).Name()))
}

// stateOf is a RecordState for a kind's state, by short name.
func stateOf(kind, name string) *horizonv1.RecordState {
	s := &horizonv1.RecordState{}
	m := s.ProtoReflect()
	f := m.Descriptor().Fields().ByName(protoreflect.Name(kind))
	v, ok := codec.Value(f.Enum(), name)
	Expect(ok).To(BeTrue(), kind+" "+name)
	m.Set(f, protoreflect.ValueOfEnum(v.Number()))
	return s
}

func createRecord(r *horizonv1.Record) *horizonv1.Mutation {
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRecord{CreateRecord: &horizonv1.CreateRecordMutation{Record: r}}}
}

func updateRecord(m *horizonv1.UpdateRecordMutation) *horizonv1.Mutation {
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_UpdateRecord{UpdateRecord: m}}
}

func transition(id string, rev int64, kind, to string) *horizonv1.Mutation {
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_TransitionRecord{TransitionRecord: &horizonv1.TransitionRecordMutation{RecordId: id, ExpectedRevision: rev, To: stateOf(kind, to)}}}
}

func setAreas(id string, rev int64, areas ...string) *horizonv1.Mutation {
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_SetRecordAreas{SetRecordAreas: &horizonv1.SetRecordAreasMutation{RecordId: id, ExpectedRevision: rev, AreaIds: areas}}}
}

func adopt(id string, rev int64, targets ...string) *horizonv1.Mutation {
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_AdoptPossibility{AdoptPossibility: &horizonv1.AdoptPossibilityMutation{PossibilityId: id, ExpectedRevision: rev, TargetIds: targets}}}
}

var _ = Describe("Creating a record and editing it in the same ChangeSet", Label(testsupport.DBLabel), func() {
	It("conflicts when the edit sets a field the creation set differently", func(ctx SpecContext) {
		w := newWorld(ctx)
		i := interest("Made")
		i.Body = "As made"
		_, err := w.apply(ctx,
			&horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRecord{CreateRecord: &horizonv1.CreateRecordMutation{Alias: "r", Record: i}}},
			updateRecord(&horizonv1.UpdateRecordMutation{RecordId: "r", Patch: &horizonv1.RecordPatch{Body: "Changed"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"body"}}}),
		)
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_CONFLICTING_MUTATIONS))
		Expect(detail(err).GetMutationIndex()).To(Equal(int32(1)))

		By("a state the creation gave explicitly conflicts with a transition to another")
		_, err = w.apply(ctx,
			&horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRecord{CreateRecord: &horizonv1.CreateRecordMutation{Alias: "r", Record: inState(interest("Made active"), "active")}}},
			transition("r", 0, "interest", "dormant"),
		)
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_CONFLICTING_MUTATIONS))

		By("what the creation left to its default can be set later, as when a new possibility is adopted at once")
		res := w.must(ctx,
			&horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRecord{CreateRecord: &horizonv1.CreateRecordMutation{Alias: "goal", Record: outcome("Goal", "Done")}}},
			&horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRecord{CreateRecord: &horizonv1.CreateRecordMutation{Alias: "p", Record: possibility("New and adopted")}}},
			adopt("p", 0, "goal"),
			&horizonv1.Mutation{Operation: &horizonv1.Mutation_UpdateRecord{UpdateRecord: &horizonv1.UpdateRecordMutation{RecordId: "goal", Patch: &horizonv1.RecordPatch{Body: "Filled in"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"body"}}}}},
		)
		Expect(res.GetResources()).To(HaveLen(2))
		for _, r := range res.GetResources() {
			rec := r.GetResource().GetRecord()
			Expect(rec.GetMeta().GetRevision()).To(Equal(int64(1)))
			if rec.GetKind() == horizonv1.RecordKind_RECORD_KIND_POSSIBILITY {
				Expect(state(rec)).To(Equal("adopted"))
			} else {
				Expect(rec.GetBody()).To(Equal("Filled in"))
			}
		}
	})
})

var _ = Describe("Creating a record with input the payload contradicts", Label(testsupport.DBLabel), func() {
	It("refuses a kind other than the payload's, and an archived creation", func(ctx SpecContext) {
		w := newWorld(ctx)
		r := interest("Mislabelled")
		r.Kind = horizonv1.RecordKind_RECORD_KIND_OUTCOME
		_, err := w.apply(ctx, createRecord(r))
		Expect(detail(err).GetFieldPath()).To(Equal("record.kind"))
		r = interest("Hidden at birth")
		r.Archived = true
		_, err = w.apply(ctx, createRecord(r))
		Expect(detail(err).GetFieldPath()).To(Equal("record.archived"))
		r = interest("Matching")
		r.Kind = horizonv1.RecordKind_RECORD_KIND_INTEREST
		Expect(w.record(ctx, r).GetKind()).To(Equal(horizonv1.RecordKind_RECORD_KIND_INTEREST))
	})

	It("leaves the caller's request as it was sent", func(ctx SpecContext) {
		w := newWorld(ctx)
		r := interest("Untouched")
		r.Tags = []string{"b", "b", "a"}
		sent := proto.Clone(r)
		w.record(ctx, r)
		Expect(proto.Equal(r, sent)).To(BeTrue())
	})
})

var _ = Describe("A commitment", Label(testsupport.DBLabel), func() {
	It("targets an inquiry, possibility, outcome, or strategy that exists", func(ctx SpecContext) {
		w := newWorld(ctx)
		for _, kind := range []string{"inquiry", "possibility", "outcome", "strategy"} {
			t := w.record(ctx, recordOf(kind, w.record(ctx, outcome("Adoptable", "x")).GetId()))
			Expect(w.record(ctx, commitment("On "+kind, t.GetId())).GetCommitment().GetTargetId()).To(Equal(t.GetId()))
		}
		other := w.record(ctx, commitment("A commitment", w.record(ctx, outcome("Goal", "x")).GetId()))
		for _, target := range []string{w.record(ctx, interest("An interest")).GetId(), other.GetId()} {
			_, err := w.apply(ctx, createRecord(commitment("Bad target", target)))
			Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_FIELD))
			Expect(detail(err).GetFieldPath()).To(Equal("commitment.target_id"))
		}
		_, err := w.apply(ctx, createRecord(commitment("Missing target", "01ARZ3NDEKTSV4RRFFQ69G5FAV")))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_NOT_FOUND))
		Expect(detail(err).GetFieldPath()).To(Equal("commitment.target_id"))
	})

	It("refuses a period that ends before it starts", func(ctx SpecContext) {
		w := newWorld(ctx)
		c := commitment("Backwards", w.record(ctx, outcome("Goal", "x")).GetId())
		c.GetCommitment().Period = &horizonv1.Period{Start: timestamppb.New(time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)), End: timestamppb.New(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))}
		_, err := w.apply(ctx, createRecord(c))
		Expect(detail(err).GetFieldPath()).To(Equal("record.commitment.period"))
	})

	It("refuses an authority basis citing a decision or reference that does not exist, at its field", func(ctx SpecContext) {
		w := newWorld(ctx)
		goal := w.record(ctx, outcome("Goal", "x")).GetId()
		missing := "01ARZ3NDEKTSV4RRFFQ69G5FAV"
		for field, basis := range map[string]*horizonv1.AuthorityBasis{
			"commitment.authority_basis.decision_ids[0]":  {DecisionIds: []string{missing, missing}},
			"commitment.authority_basis.reference_ids[0]": {ReferenceIds: []string{missing}},
		} {
			c := commitment("Cited", goal)
			c.GetCommitment().AuthorityBasis = basis
			_, err := w.apply(ctx, createRecord(c))
			Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_NOT_FOUND), field)
			Expect(detail(err).GetFieldPath()).To(Equal(field))
		}
	})

	It("takes an authority basis on a transition as a claim, and refuses one for another kind", func(ctx SpecContext) {
		w := newWorld(ctx)
		c := w.record(ctx, commitment("Invest", w.record(ctx, outcome("Goal", "x")).GetId()))
		t := transition(c.GetId(), 1, "commitment", "active")
		t.GetTransitionRecord().AuthorityBasis = &horizonv1.AuthorityBasis{Explanation: "Decided"}
		_, err := w.apply(ctx, t, updateRecord(&horizonv1.UpdateRecordMutation{RecordId: c.GetId(), ExpectedRevision: 1,
			Patch:      &horizonv1.RecordPatch{Payload: &horizonv1.RecordPatch_Commitment{Commitment: &horizonv1.CommitmentPatch{AuthorityBasis: &horizonv1.AuthorityBasis{Explanation: "Otherwise"}}}},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"commitment.authority_basis"}}}))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_CONFLICTING_MUTATIONS))
		Expect(detail(err).GetMutationIndex()).To(Equal(int32(1)))

		i := w.record(ctx, interest("Curious"))
		t = transition(i.GetId(), 1, "interest", "dormant")
		t.GetTransitionRecord().DecisionMaker = &horizonv1.Actor{}
		_, err = w.apply(ctx, t)
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_FIELD))
	})
})

var _ = Describe("An error about a record's final state", Label(testsupport.DBLabel), func() {
	It("names the mutation at the index it reports", func(ctx SpecContext) {
		w := newWorld(ctx)
		i := w.record(ctx, interest("Not adoptable"))
		_, err := w.apply(ctx,
			&horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRecord{CreateRecord: &horizonv1.CreateRecordMutation{Alias: "p", Record: possibility("New")}}},
			adopt("p", 0, i.GetId()),
		)
		Expect(detail(err).GetMutationIndex()).To(Equal(int32(1)))
		Expect(err.Error()).To(ContainSubstring("mutation 1 (adopt_possibility)"))
	})
})

var _ = Describe("Local IDs", Label(testsupport.DBLabel), func() {
	It("must be short lowercase slugs", func(ctx SpecContext) {
		w := newWorld(ctx)
		s := strategy("Assumed")
		s.GetStrategy().Assumptions = []*horizonv1.Assumption{{Id: "Not OK", Statement: "x"}}
		_, err := w.apply(ctx, createRecord(s))
		Expect(detail(err).GetFieldPath()).To(Equal("record.strategy.assumptions[0].id"))
	})
})

var _ = Describe("Title order", Label(testsupport.DBLabel), func() {
	It("ignores case, then breaks ties by exact title and ID", func(ctx SpecContext) {
		w := newWorld(ctx)
		for _, t := range []string{"Zebra", "apple", "Apple", "banana"} {
			w.record(ctx, interest(t))
		}
		Expect(w.titles(ctx, &horizonv1.ListRecordsRequest{Sort: horizonv1.RecordSort_RECORD_SORT_TITLE_ASC})).To(Equal([]string{"Apple", "apple", "banana", "Zebra"}))
		var paged []string
		token := ""
		for {
			page, err := w.svc.ListRecords(ctx, &horizonv1.ListRecordsRequest{Sort: horizonv1.RecordSort_RECORD_SORT_TITLE_ASC, PageSize: 1, PageToken: token})
			Expect(err).NotTo(HaveOccurred())
			paged = append(paged, titlesOf(page)...)
			if token = page.GetNextPageToken(); token == "" {
				break
			}
		}
		Expect(paged).To(Equal([]string{"Apple", "apple", "banana", "Zebra"}))
	})
})
