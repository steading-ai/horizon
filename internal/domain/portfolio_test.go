package domain_test

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("Activating a commitment", Label(testsupport.DBLabel), func() {
	It("fails without an authority basis, and succeeds with a direct decision recorded in the same ChangeSet", func(ctx SpecContext) {
		w := newWorld(ctx)
		goal := w.record(ctx, outcome("Goal", "x"))
		c := w.record(ctx, commitment("Invest", goal.GetId()))

		_, err := w.apply(ctx, transition(c.GetId(), 1, "commitment", "active"))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_MISSING_AUTHORITY_BASIS))
		Expect(detail(err).GetFieldPath()).To(Equal("commitment.authority_basis"))

		for _, incomplete := range []*horizonv1.AuthorityBasis{
			{Explanation: "Because", DecisionIds: []string{"d"}},
			{Kind: horizonv1.AuthorityKind_AUTHORITY_KIND_DIRECT_DECISION, DecisionIds: []string{"d"}},
			{Kind: horizonv1.AuthorityKind_AUTHORITY_KIND_DIRECT_DECISION, Explanation: "Because"},
		} {
			t := transition(c.GetId(), 1, "commitment", "active")
			t.GetTransitionRecord().AuthorityBasis = incomplete
			t.GetTransitionRecord().DecisionMaker = &horizonv1.Actor{Name: "Avery Example"}
			_, err := w.apply(ctx, decisionFor("d", c.GetId()), t)
			Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_MISSING_AUTHORITY_BASIS), "%v", incomplete)
		}

		t := transition(c.GetId(), 1, "commitment", "active")
		t.GetTransitionRecord().AuthorityBasis = &horizonv1.AuthorityBasis{Kind: horizonv1.AuthorityKind_AUTHORITY_KIND_DIRECT_DECISION, Explanation: "Decided today", DecisionIds: []string{"d"}}
		_, err = w.apply(ctx, decisionFor("d", c.GetId()), t)
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_MISSING_AUTHORITY_BASIS), "a decision-maker is named")
		Expect(detail(err).GetFieldPath()).To(Equal("commitment.decision_maker"))

		t.GetTransitionRecord().DecisionMaker = &horizonv1.Actor{Name: "Avery Example"}
		res := w.must(ctx, decisionFor("d", c.GetId()), t)
		var active *horizonv1.Record
		for _, r := range res.GetResources() {
			if r.GetResource().GetRecord() != nil {
				active = r.GetResource().GetRecord()
			}
		}
		Expect(state(active)).To(Equal("active"))
		Expect(active.GetCommitment().GetAuthorityBasis().GetDecisionIds()).To(HaveLen(1))

		By("pausing and resuming rely on the basis it holds")
		w.must(ctx, transition(c.GetId(), 2, "commitment", "paused"))
		w.must(ctx, transition(c.GetId(), 3, "commitment", "active"))
	})

	It("refuses creating a commitment already active without a basis", func(ctx SpecContext) {
		w := newWorld(ctx)
		goal := w.record(ctx, outcome("Goal", "x"))
		_, err := w.apply(ctx, createRecord(inState(commitment("Invest", goal.GetId()), "active")))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_MISSING_AUTHORITY_BASIS))
	})
})

var _ = Describe("Revising an active commitment", Label(testsupport.DBLabel), func() {
	It("keeps its ID and history when retargeted, and needs its basis supplied again", func(ctx SpecContext) {
		w := newWorld(ctx)
		first, second := w.record(ctx, outcome("First", "x")), w.record(ctx, outcome("Second", "x"))
		c := w.activeCommitment(ctx, first.GetId())
		retarget := func(basis bool) *horizonv1.Mutation {
			m := &horizonv1.UpdateRecordMutation{RecordId: c.GetId(), ExpectedRevision: 1,
				Patch:      &horizonv1.RecordPatch{Payload: &horizonv1.RecordPatch_Commitment{Commitment: &horizonv1.CommitmentPatch{TargetId: second.GetId(), AuthorityBasis: c.GetCommitment().GetAuthorityBasis()}}},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"commitment.target_id"}}}
			if basis {
				m.UpdateMask.Paths = append(m.UpdateMask.Paths, "commitment.authority_basis")
			}
			return updateRecord(m)
		}
		_, err := w.apply(ctx, retarget(false))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_MISSING_AUTHORITY_BASIS))

		got := w.must(ctx, retarget(true)).GetResources()[0].GetResource().GetRecord()
		Expect(got.GetId()).To(Equal(c.GetId()))
		Expect(got.GetCommitment().GetTargetId()).To(Equal(second.GetId()))
		history, err := w.svc.GetResourceHistory(ctx, &horizonv1.GetResourceHistoryRequest{Ref: recordRef(c.GetId())})
		Expect(err).NotTo(HaveOccurred())
		Expect(history.GetEntries()).To(HaveLen(2))

		By("a proposed commitment is edited freely, and a fulfilled one not at all")
		p := w.record(ctx, commitment("Maybe", first.GetId()))
		w.must(ctx, updateRecord(&horizonv1.UpdateRecordMutation{RecordId: p.GetId(), ExpectedRevision: 1,
			Patch:      &horizonv1.RecordPatch{Payload: &horizonv1.RecordPatch_Commitment{Commitment: &horizonv1.CommitmentPatch{TargetId: second.GetId()}}},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"commitment.target_id"}}}))
		w.must(ctx, transition(c.GetId(), 2, "commitment", "fulfilled"))
		_, err = w.apply(ctx, updateRecord(&horizonv1.UpdateRecordMutation{RecordId: c.GetId(), ExpectedRevision: 3,
			Patch:      &horizonv1.RecordPatch{Payload: &horizonv1.RecordPatch_Commitment{Commitment: &horizonv1.CommitmentPatch{Scope: "More"}}},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"commitment.scope"}}}))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVARIANT_VIOLATED))
	})
})

var _ = Describe("Fulfilling a commitment does not achieve its outcome", Label(testsupport.DBLabel), func() {
	It("leaves the outcome pursuing", func(ctx SpecContext) {
		w := newWorld(ctx)
		By("given an active commitment targeting a pursuing outcome")
		goal := w.record(ctx, inState(outcome("Goal", "x"), "pursuing"))
		c := w.activeCommitment(ctx, goal.GetId())

		By("when the commitment is fulfilled")
		w.must(ctx, transition(c.GetId(), 1, "commitment", "fulfilled"))

		By("then the outcome is still pursuing")
		Expect(state(w.getRecord(ctx, goal.GetId()))).To(Equal("pursuing"))
		Expect(w.getRecord(ctx, goal.GetId()).GetMeta().GetRevision()).To(Equal(int64(1)))
	})
})

var _ = Describe("Allocations", Label(testsupport.DBLabel), func() {
	It("keep their decimal precision end to end", func(ctx SpecContext) {
		w := newWorld(ctx)
		goal := w.record(ctx, outcome("Goal", "x"))
		c := w.activeCommitment(ctx, goal.GetId(), alloc("compute", "0.10", "tokens", "limit", nil), alloc("compute", "0.20", "tokens", "limit", nil))
		Expect(c.GetCommitment().GetAllocations()[0].GetAmount()).To(Equal("0.10"))
		Expect(w.getRecord(ctx, c.GetId()).GetCommitment().GetAllocations()[0].GetAmount()).To(Equal("0.10"))
		totals := w.portfolio(ctx, &horizonv1.GetPortfolioRequest{}).GetTotals()
		Expect(totals).To(HaveLen(1))
		Expect(totals[0].GetAmount()).To(Equal("0.30"))
		wire, err := codec.Marshal(w.getRecord(ctx, c.GetId()))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(wire)).To(ContainSubstring(`"amount":"0.10"`))
	})

	It("refuse what is not a finite, nonnegative decimal, and need a resource, unit, and intent", func(ctx SpecContext) {
		w := newWorld(ctx)
		goal := w.record(ctx, outcome("Goal", "x"))
		for field, a := range map[string]*horizonv1.Allocation{
			"amount":   alloc("compute", "-1", "tokens", "limit", nil),
			"amount ":  alloc("compute", "NaN", "tokens", "limit", nil),
			"amount  ": alloc("compute", "1e5", "tokens", "limit", nil),
			"resource": alloc("", "1", "tokens", "limit", nil),
			"unit":     alloc("compute", "1", "", "limit", nil),
			"intent":   alloc("compute", "1", "tokens", "unspecified", nil),
			"period":   alloc("compute", "1", "tokens", "limit", &horizonv1.Period{Start: ts("2027-02-01T00:00:00Z"), End: ts("2027-01-01T00:00:00Z")}),
		} {
			c := commitment("Invest", goal.GetId())
			c.GetCommitment().Allocations = []*horizonv1.Allocation{a}
			_, err := w.apply(ctx, createRecord(c))
			Expect(detail(err).GetFieldPath()).To(Equal("record.commitment.allocations[0]."+trim(field)), field)
		}
	})

	It("keep their IDs and keys when revised, take periods with offsets, and are found by key with their commitment", func(ctx SpecContext) {
		w := newWorld(ctx)
		goal := w.record(ctx, outcome("Goal", "x"))
		withOffset := &horizonv1.Period{Start: timestamppb.New(time.Date(2027, 1, 1, 9, 0, 0, 0, time.FixedZone("plus2", 2*3600)))}
		a := alloc("compute", "100", "tokens", "limit", withOffset)
		a.ExternalKeys = []*horizonv1.ExternalKey{{Namespace: "spec", Key: "compute"}}
		c := w.record(ctx, commitmentWith("Invest", goal.GetId(), a))
		got := c.GetCommitment().GetAllocations()[0]
		Expect(got.GetId()).NotTo(BeEmpty())
		Expect(got.GetCommitmentId()).To(Equal(c.GetId()))
		Expect(got.GetPeriod().GetStart().AsTime()).To(Equal(time.Date(2027, 1, 1, 7, 0, 0, 0, time.UTC)))

		revised := alloc("compute", "200", "tokens", "limit", nil)
		revised.Id = got.GetId()
		res := w.must(ctx, setAllocations(c.GetId(), 1, revised, alloc("attention", "0", "hours", "target", nil)))
		after := res.GetResources()[0].GetResource().GetRecord().GetCommitment().GetAllocations()
		Expect(after).To(HaveLen(2))
		Expect(after[0].GetId()).To(Equal(got.GetId()))
		Expect(after[0].GetAmount()).To(Equal("200"))
		Expect(after[0].GetExternalKeys()).To(HaveLen(1), "keys stay attached when an update omits them")
		Expect(after[1].GetAmount()).To(Equal("0"), "explicit zero is kept")

		found, err := w.svc.LookupExternalKey(ctx, &horizonv1.LookupExternalKeyRequest{Type: horizonv1.ResourceType_RESOURCE_TYPE_ALLOCATION, Namespace: "spec", Key: "compute"})
		Expect(err).NotTo(HaveOccurred())
		Expect(found.GetResource().GetAllocation().GetAmount()).To(Equal("200"))
		Expect(found.GetOwner().GetId()).To(Equal(c.GetId()))

		stranger := alloc("compute", "1", "tokens", "limit", nil)
		stranger.Id = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
		_, err = w.apply(ctx, setAllocations(c.GetId(), 2, stranger))
		Expect(detail(err).GetFieldPath()).To(Equal("patch.commitment.allocations[0].id"))
	})
})

var _ = Describe("The portfolio", Label(testsupport.DBLabel), func() {
	It("buckets an allocation by its own period, else its commitment's, else as unspecified", func(ctx SpecContext) {
		w := newWorld(ctx)
		goal := w.record(ctx, outcome("Goal", "x"))
		q1 := &horizonv1.Period{Start: ts("2027-01-01T00:00:00Z"), End: ts("2027-04-01T00:00:00Z")}
		q2 := &horizonv1.Period{Start: ts("2027-04-01T00:00:00Z"), End: ts("2027-07-01T00:00:00Z")}
		inQ2 := w.activeCommitment(ctx, goal.GetId(), alloc("compute", "1", "tokens", "limit", q1), alloc("compute", "2", "tokens", "limit", nil))
		_ = inQ2
		w.must(ctx, updateRecord(&horizonv1.UpdateRecordMutation{RecordId: inQ2.GetId(), ExpectedRevision: 1,
			Patch:      &horizonv1.RecordPatch{Payload: &horizonv1.RecordPatch_Commitment{Commitment: &horizonv1.CommitmentPatch{Period: q2, AuthorityBasis: inQ2.GetCommitment().GetAuthorityBasis()}}},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"commitment.period", "commitment.authority_basis"}}}))
		w.activeCommitment(ctx, goal.GetId(), alloc("compute", "4", "tokens", "limit", nil), alloc("compute", nil2(), "tokens", "limit", nil))

		byPeriod := map[string]*horizonv1.AllocationTotal{}
		for _, t := range w.portfolio(ctx, &horizonv1.GetPortfolioRequest{}).GetTotals() {
			key := "unspecified"
			if t.GetEffectivePeriod() != nil {
				key = t.GetEffectivePeriod().GetStart().AsTime().Format(time.DateOnly)
			}
			byPeriod[key] = t
		}
		Expect(byPeriod).To(HaveLen(3))
		Expect(byPeriod["2027-01-01"].GetAmount()).To(Equal("1"), "its own period")
		Expect(byPeriod["2027-04-01"].GetAmount()).To(Equal("2"), "its commitment's period")
		Expect(byPeriod["unspecified"].GetAmount()).To(Equal("4"), "neither")
		Expect(byPeriod["unspecified"].GetUnspecifiedCount()).To(Equal(int32(1)), "an absent amount adds nothing and is counted")
	})

	It("counts a commitment in two areas once, globally and in a parent area including both", func(ctx SpecContext) {
		w := newWorld(ctx)
		parent := w.area(ctx, "Parent")
		left, right := w.area(ctx, "Left", parent.GetId()), w.area(ctx, "Right", parent.GetId())
		goal := w.record(ctx, outcome("Goal", "x"))
		c := w.activeCommitment(ctx, goal.GetId(), alloc("compute", "5", "tokens", "limit", nil))
		w.must(ctx, setAreas(c.GetId(), 1, left.GetId(), right.GetId()))
		for _, req := range []*horizonv1.GetPortfolioRequest{{}, {Scope: areaScope(parent.GetId(), true)}} {
			p := w.portfolio(ctx, req)
			Expect(p.GetCommitments()).To(HaveLen(1))
			Expect(p.GetTotals()).To(HaveLen(1))
			Expect(p.GetTotals()[0].GetAmount()).To(Equal("5"))
			Expect(p.GetTotals()[0].GetCommitmentIds()).To(Equal([]string{c.GetId()}))
		}
		Expect(w.portfolio(ctx, &horizonv1.GetPortfolioRequest{Scope: areaScope(parent.GetId(), false)}).GetCommitments()).To(BeEmpty())
	})

	It("keeps an archived active commitment in the active totals, flagged", func(ctx SpecContext) {
		w := newWorld(ctx)
		goal := w.record(ctx, outcome("Goal", "x"))
		c := w.activeCommitment(ctx, goal.GetId(), alloc("compute", "7", "tokens", "limit", nil))
		before := w.portfolio(ctx, &horizonv1.GetPortfolioRequest{}).GetTotals()
		w.must(ctx, &horizonv1.Mutation{Operation: &horizonv1.Mutation_ArchiveRecord{ArchiveRecord: &horizonv1.ArchiveRecordMutation{RecordId: c.GetId(), ExpectedRevision: 1}}})
		after := w.portfolio(ctx, &horizonv1.GetPortfolioRequest{})
		Expect(after.GetTotals()).To(HaveLen(len(before)))
		Expect(after.GetTotals()[0].GetAmount()).To(Equal(before[0].GetAmount()))
		Expect(after.GetCommitments()[0].GetCommitment().GetArchived()).To(BeTrue(), "its row is flagged")
		Expect(state(after.GetCommitments()[0].GetCommitment())).To(Equal("active"))
	})

	It("never adds unlike quantities", func(ctx SpecContext) {
		w := newWorld(ctx)
		By("given active allocations of 30 USD and 2000000 tokens")
		goal := w.record(ctx, outcome("Goal", "x"))
		w.activeCommitment(ctx, goal.GetId(), alloc("hosting", "30", "USD", "limit", nil), alloc("compute", "2000000", "tokens", "limit", nil))

		By("when the portfolio is read")
		totals := w.portfolio(ctx, &horizonv1.GetPortfolioRequest{}).GetTotals()

		By("then they appear as two separate totals")
		Expect(totals).To(HaveLen(2))
		amounts := map[string]string{}
		for _, t := range totals {
			amounts[t.GetUnit()] = t.GetAmount()
		}
		Expect(amounts).To(Equal(map[string]string{"USD": "30", "tokens": "2000000"}))
	})

	It("separates proposed, active, and paused investments, and lists history only when asked", func(ctx SpecContext) {
		w := newWorld(ctx)
		goal := w.record(ctx, outcome("Goal", "x"))
		w.record(ctx, commitmentWith("Proposed", goal.GetId(), alloc("compute", "1", "tokens", "limit", nil)))
		active := w.activeCommitment(ctx, goal.GetId(), alloc("compute", "2", "tokens", "limit", nil))
		paused := w.activeCommitment(ctx, goal.GetId(), alloc("compute", "4", "tokens", "limit", nil))
		w.must(ctx, transition(paused.GetId(), 1, "commitment", "paused"))
		done := w.activeCommitment(ctx, goal.GetId(), alloc("compute", "8", "tokens", "limit", nil))
		w.must(ctx, transition(done.GetId(), 1, "commitment", "fulfilled"))

		byState := map[string]string{}
		p := w.portfolio(ctx, &horizonv1.GetPortfolioRequest{})
		for _, t := range p.GetTotals() {
			byState[codec.EnumName(t.GetState())] = t.GetAmount()
		}
		Expect(byState).To(Equal(map[string]string{"proposed": "1", "active": "2", "paused": "4"}), "several commitments to one target stay separate investments")
		Expect(p.GetCommitments()).To(HaveLen(3))
		history := w.portfolio(ctx, &horizonv1.GetPortfolioRequest{States: []horizonv1.CommitmentState{horizonv1.CommitmentState_COMMITMENT_STATE_FULFILLED}})
		Expect(history.GetCommitments()).To(HaveLen(1))
		Expect(history.GetCommitments()[0].GetCommitment().GetId()).To(Equal(done.GetId()))
		Expect(history.GetCommitments()[0].GetTarget().GetId()).To(Equal(goal.GetId()))
		_ = active

		By("pages cover every commitment once, and every page repeats the totals")
		first := w.portfolio(ctx, &horizonv1.GetPortfolioRequest{PageSize: 2})
		Expect(first.GetCommitments()).To(HaveLen(2))
		Expect(first.GetTotals()).To(HaveLen(3))
		second := w.portfolio(ctx, &horizonv1.GetPortfolioRequest{PageSize: 2, PageToken: first.GetNextPageToken()})
		Expect(second.GetCommitments()).To(HaveLen(1))
		Expect(second.GetTotals()).To(HaveLen(3))
	})
})

// activeCommitment creates an active commitment to target, with a direct
// decision recorded in the same ChangeSet as its basis.
func (w world) activeCommitment(ctx context.Context, target string, allocations ...*horizonv1.Allocation) *horizonv1.Record {
	GinkgoHelper()
	c := inState(commitmentWith("Invest", target, allocations...), "active")
	c.GetCommitment().AuthorityBasis = &horizonv1.AuthorityBasis{Kind: horizonv1.AuthorityKind_AUTHORITY_KIND_DIRECT_DECISION, Explanation: "Decided", DecisionIds: []string{"why"}}
	c.GetCommitment().DecisionMaker = &horizonv1.Actor{Name: "Avery Example"}
	res := w.must(ctx,
		&horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRecord{CreateRecord: &horizonv1.CreateRecordMutation{Alias: "it", Record: c}}},
		decisionFor("why", "it"),
	)
	for _, r := range res.GetResources() {
		if rec := r.GetResource().GetRecord(); rec != nil {
			return rec
		}
	}
	Fail("no commitment")
	return nil
}

func (w world) portfolio(ctx context.Context, req *horizonv1.GetPortfolioRequest) *horizonv1.GetPortfolioResponse {
	GinkgoHelper()
	res, err := w.svc.GetPortfolio(ctx, req)
	Expect(err).NotTo(HaveOccurred())
	return res
}

func decisionFor(alias, affected string) *horizonv1.Mutation {
	m := recordDecision("Invest", "Avery Example", affected)
	m.GetRecordDecision().Alias = alias
	return m
}

func commitmentWith(title, target string, allocations ...*horizonv1.Allocation) *horizonv1.Record {
	c := commitment(title, target)
	c.GetCommitment().Allocations = allocations
	return c
}

func alloc(resource string, amount any, unit, intent string, period *horizonv1.Period) *horizonv1.Allocation {
	v, ok := codec.Value(horizonv1.AllocationIntent(0).Descriptor(), intent)
	Expect(ok).To(BeTrue(), intent)
	a := &horizonv1.Allocation{Resource: resource, Unit: unit, Intent: horizonv1.AllocationIntent(v.Number()), Period: period}
	if s, ok := amount.(string); ok {
		a.Amount = &s
	}
	return a
}

// nil2 is an absent amount, for alloc.
func nil2() any { return nil }

func setAllocations(id string, rev int64, allocations ...*horizonv1.Allocation) *horizonv1.Mutation {
	return updateRecord(&horizonv1.UpdateRecordMutation{RecordId: id, ExpectedRevision: rev,
		Patch:      &horizonv1.RecordPatch{Payload: &horizonv1.RecordPatch_Commitment{Commitment: &horizonv1.CommitmentPatch{Allocations: allocations}}},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"commitment.allocations"}}})
}

func ts(s string) *timestamppb.Timestamp {
	t, err := time.Parse(time.RFC3339, s)
	Expect(err).NotTo(HaveOccurred())
	return timestamppb.New(t)
}

func trim(s string) string {
	for len(s) > 0 && s[len(s)-1] == ' ' {
		s = s[:len(s)-1]
	}
	return s
}

var _ = Describe("Commitment review cases", Label(testsupport.DBLabel), func() {
	It("let an unrelated edit of an active commitment through, whatever its allocation keys' case", func(ctx SpecContext) {
		w := newWorld(ctx)
		goal := w.record(ctx, outcome("Goal", "x"))
		a := alloc("compute", "1", "tokens", "limit", nil)
		a.ExternalKeys = []*horizonv1.ExternalKey{{Namespace: "n", Key: "a"}, {Namespace: "n", Key: "B"}}
		c := w.activeCommitment(ctx, goal.GetId(), a)
		res := w.must(ctx, updateRecord(&horizonv1.UpdateRecordMutation{RecordId: c.GetId(), ExpectedRevision: 1,
			Patch: &horizonv1.RecordPatch{Title: "Renamed"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}}}))
		Expect(res.GetChanged()).To(BeTrue())
	})

	It("refuse one allocation key on two commitments in one ChangeSet as a duplicate", func(ctx SpecContext) {
		w := newWorld(ctx)
		goal := w.record(ctx, outcome("Goal", "x"))
		keyed := func() *horizonv1.Allocation {
			a := alloc("compute", "1", "tokens", "limit", nil)
			a.ExternalKeys = []*horizonv1.ExternalKey{{Namespace: "n", Key: "k"}}
			return a
		}
		_, err := w.apply(ctx, createRecord(commitmentWith("One", goal.GetId(), keyed())), createRecord(commitmentWith("Two", goal.GetId(), keyed())))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_DUPLICATE_EXTERNAL_KEY))
		Expect(detail(err).GetMutationIndex()).To(Equal(int32(1)))
	})

	It("reinstate a dropped allocation by its ID, with its keys", func(ctx SpecContext) {
		w := newWorld(ctx)
		goal := w.record(ctx, outcome("Goal", "x"))
		a := alloc("compute", "1", "tokens", "limit", nil)
		a.ExternalKeys = []*horizonv1.ExternalKey{{Namespace: "n", Key: "k"}}
		c := w.record(ctx, commitmentWith("Invest", goal.GetId(), a))
		id := c.GetCommitment().GetAllocations()[0].GetId()
		w.must(ctx, setAllocations(c.GetId(), 1))
		_, err := w.svc.LookupExternalKey(ctx, &horizonv1.LookupExternalKeyRequest{Type: horizonv1.ResourceType_RESOURCE_TYPE_ALLOCATION, Namespace: "n", Key: "k"})
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_NOT_FOUND))

		back := alloc("compute", "2", "tokens", "limit", nil)
		back.Id = id
		got := w.must(ctx, setAllocations(c.GetId(), 2, back)).GetResources()[0].GetResource().GetRecord().GetCommitment().GetAllocations()[0]
		Expect(got.GetId()).To(Equal(id))
		Expect(got.GetExternalKeys()).To(HaveLen(1))
		found, err := w.svc.LookupExternalKey(ctx, &horizonv1.LookupExternalKeyRequest{Type: horizonv1.ResourceType_RESOURCE_TYPE_ALLOCATION, Namespace: "n", Key: "k"})
		Expect(err).NotTo(HaveOccurred())
		Expect(found.GetResource().GetAllocation().GetAmount()).To(Equal("2"))
	})

	It("refuse revising an investment in the ChangeSet that ends it", func(ctx SpecContext) {
		w := newWorld(ctx)
		goal := w.record(ctx, outcome("Goal", "x"))
		c := w.activeCommitment(ctx, goal.GetId(), alloc("compute", "1", "tokens", "limit", nil))
		revise := updateRecord(&horizonv1.UpdateRecordMutation{RecordId: c.GetId(), ExpectedRevision: 1,
			Patch:      &horizonv1.RecordPatch{Payload: &horizonv1.RecordPatch_Commitment{Commitment: &horizonv1.CommitmentPatch{Scope: "More", AuthorityBasis: c.GetCommitment().GetAuthorityBasis()}}},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"commitment.scope", "commitment.authority_basis"}}})
		_, err := w.apply(ctx, revise, transition(c.GetId(), 1, "commitment", "withdrawn"))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVARIANT_VIOLATED))

		By("a proposed commitment may be edited as it is withdrawn")
		p := w.record(ctx, commitment("Maybe", goal.GetId()))
		w.must(ctx, updateRecord(&horizonv1.UpdateRecordMutation{RecordId: p.GetId(), ExpectedRevision: 1,
			Patch:      &horizonv1.RecordPatch{Payload: &horizonv1.RecordPatch_Commitment{Commitment: &horizonv1.CommitmentPatch{Scope: "Less"}}},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"commitment.scope"}}}), transition(p.GetId(), 1, "commitment", "withdrawn"))
	})

	It("leave a bucket's amount empty when none of its allocations gives one", func(ctx SpecContext) {
		w := newWorld(ctx)
		goal := w.record(ctx, outcome("Goal", "x"))
		w.activeCommitment(ctx, goal.GetId(), alloc("attention", nil2(), "hours", "target", nil))
		totals := w.portfolio(ctx, &horizonv1.GetPortfolioRequest{}).GetTotals()
		Expect(totals).To(HaveLen(1))
		Expect(totals[0].GetAmount()).To(BeEmpty())
		Expect(totals[0].GetUnspecifiedCount()).To(Equal(int32(1)))
	})
})
