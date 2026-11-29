package domain_test

import (
	"context"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("Contributions", Label(testsupport.DBLabel), func() {
	It("commit alongside a concurrent edit of the record's body, needing no record revision", func(ctx SpecContext) {
		w := newWorld(ctx)
		inq := w.record(ctx, recordOf("inquiry", ""))
		var wg sync.WaitGroup
		errs := make([]error, 3)
		for i := range 2 {
			wg.Go(func() {
				_, errs[i] = w.apply(ctx, addContribution(inq.GetId(), "finding", "Found something"))
			})
		}
		wg.Go(func() {
			_, errs[2] = w.apply(ctx, updateRecord(&horizonv1.UpdateRecordMutation{RecordId: inq.GetId(), ExpectedRevision: 1,
				Patch: &horizonv1.RecordPatch{Body: "The current account"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"body"}}}))
		})
		wg.Wait()
		Expect(errs).To(HaveEach(Succeed()))
		Expect(w.contributions(ctx, &horizonv1.ListContributionsRequest{RecordId: inq.GetId()})).To(HaveLen(2))
		Expect(w.getRecord(ctx, inq.GetId()).GetMeta().GetRevision()).To(Equal(int64(2)), "only the body edit revised the record")

		By("a caller that asks for the record's revision gets it checked")
		m := addContribution(inq.GetId(), "observation", "Seen")
		m.GetAddContribution().ExpectedRecordRevision = ptr(int64(1))
		_, err := w.apply(ctx, m)
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_REVISION_CONFLICT))
	})

	It("refuse a missing record, kind, or body", func(ctx SpecContext) {
		w := newWorld(ctx)
		_, err := w.apply(ctx, addContribution("01ARZ3NDEKTSV4RRFFQ69G5FAV", "finding", "x"))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_NOT_FOUND))
		r := w.record(ctx, interest("I"))
		_, err = w.apply(ctx, addContribution(r.GetId(), "unspecified", "x"))
		Expect(detail(err).GetFieldPath()).To(Equal("contribution.kind"))
		_, err = w.apply(ctx, addContribution(r.GetId(), "finding", "  "))
		Expect(detail(err).GetFieldPath()).To(Equal("contribution.body"))
	})

	It("are corrected by a replacement, which leaves the original readable and admits only one", func(ctx SpecContext) {
		w := newWorld(ctx)
		r := w.record(ctx, interest("I"))
		orig := w.must(ctx, addContribution(r.GetId(), "finding", "Two users")).GetResources()[0].GetResource().GetContribution()
		rep := w.must(ctx, supersedeContribution(orig.GetId(), "finding", "Two users, both internal")).GetResources()[0].GetResource().GetContribution()
		Expect(rep.GetSupersedesId()).To(Equal(orig.GetId()))
		Expect(rep.GetRecordId()).To(Equal(r.GetId()), "a replacement keeps the primary record")

		read := w.getContribution(ctx, orig.GetId())
		Expect(read.GetBody()).To(Equal("Two users"))
		Expect(read.GetSupersededById()).To(Equal(rep.GetId()))

		def, err := w.svc.ListContributions(ctx, &horizonv1.ListContributionsRequest{RecordId: r.GetId()})
		Expect(err).NotTo(HaveOccurred())
		Expect(def.GetContributions()).To(HaveLen(1))
		Expect(def.GetContributions()[0].GetId()).To(Equal(rep.GetId()))
		Expect(def.GetSupersededExcluded()).To(BeTrue())
		all := w.contributions(ctx, &horizonv1.ListContributionsRequest{RecordId: r.GetId(), IncludeSuperseded: true})
		Expect(all).To(HaveLen(2))
		Expect(all[0].GetSupersededById()).To(Equal(rep.GetId()), "marked superseded where superseded items are included")

		_, err = w.apply(ctx, supersedeContribution(orig.GetId(), "finding", "Another correction"))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_ALREADY_SUPERSEDED))
		Expect(detail(err).GetResource().GetId()).To(Equal(orig.GetId()))

		By("two replacements of one original in one ChangeSet are refused too")
		other := w.must(ctx, addContribution(r.GetId(), "question", "Why?")).GetResources()[0].GetResource().GetContribution()
		_, err = w.apply(ctx, supersedeContribution(other.GetId(), "question", "Why, really?"), supersedeContribution(other.GetId(), "question", "How?"))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_ALREADY_SUPERSEDED))
		Expect(detail(err).GetMutationIndex()).To(Equal(int32(1)))

		By("the replacement itself may be corrected, and something created in the same ChangeSet may not")
		w.must(ctx, supersedeContribution(rep.GetId(), "finding", "Two internal users, confirmed"))
		m := addContribution(r.GetId(), "finding", "Fresh")
		m.GetAddContribution().Alias = "fresh"
		_, err = w.apply(ctx, m, supersedeContribution("fresh", "finding", "Fresher"))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_FIELD))

		By("the supersession shows as a structural link both ways")
		links, err := w.svc.ListRelations(ctx, &horizonv1.ListRelationsRequest{Endpoint: contributionRef(orig.GetId()), IncludeStructural: true})
		Expect(err).NotTo(HaveOccurred())
		Expect(linkNames(links.GetStructural())).To(ContainElements("supersedes "+rep.GetId()+" "+orig.GetId(), "contribution_record "+orig.GetId()+" "+r.GetId()))
	})

	It("filter by tags across areas and within one, and keep a source time apart from when they were recorded", func(ctx SpecContext) {
		w := newWorld(ctx)
		home, work := w.area(ctx, "Home"), w.area(ctx, "Work")
		inHome, inWork := interest("Home thought"), interest("Work thought")
		inHome.AreaIds, inWork.AreaIds = []string{home.GetId()}, []string{work.GetId()}
		h, k := w.record(ctx, inHome), w.record(ctx, inWork)
		src := w.reference(ctx, "https://example.invalid/conversation")
		said := time.Date(2026, 3, 4, 10, 30, 0, 0, time.UTC)
		explore := func(record string, body string, at time.Time) *horizonv1.Mutation {
			m := addContribution(record, "observation", body)
			m.GetAddContribution().GetContribution().Tags = []string{"mode:explore"}
			m.GetAddContribution().GetContribution().Provenance = &horizonv1.Provenance{Sources: []*horizonv1.SourceAssociation{{ReferenceId: src.GetId(), Locator: "turn 12", SourceTime: timestamppb.New(at)}}}
			return m
		}
		first := w.must(ctx, explore(h.GetId(), "At home", said)).GetResources()[0].GetResource().GetContribution()
		w.must(ctx, explore(k.GetId(), "At work", said.Add(48*time.Hour)))
		decide := addContribution(k.GetId(), "reflection", "Decided")
		decide.GetAddContribution().GetContribution().Tags = []string{"mode:decide"}
		w.must(ctx, decide)

		bodies := func(req *horizonv1.ListContributionsRequest) []string {
			out := []string{}
			for _, c := range w.contributions(ctx, req) {
				out = append(out, c.GetBody())
			}
			return out
		}
		Expect(bodies(&horizonv1.ListContributionsRequest{Tags: []string{"mode:explore"}})).To(Equal([]string{"At home", "At work"}))
		Expect(bodies(&horizonv1.ListContributionsRequest{Tags: []string{"mode:explore"}, Scope: areaScope(work.GetId(), true)})).To(Equal([]string{"At work"}))
		Expect(bodies(&horizonv1.ListContributionsRequest{Tags: []string{"mode:decide"}})).To(Equal([]string{"Decided"}))

		Expect(first.GetProvenance().GetSources()[0].GetSourceTime().AsTime()).To(Equal(said))
		Expect(first.GetMeta().GetCreatedAt().AsTime()).NotTo(Equal(said), "recorded now, said then")
		Expect(bodies(&horizonv1.ListContributionsRequest{SourceAfter: timestamppb.New(said.Add(time.Hour))})).To(Equal([]string{"At work"}))
		Expect(bodies(&horizonv1.ListContributionsRequest{SourceBefore: timestamppb.New(said.Add(time.Hour))})).To(Equal([]string{"At home"}))
	})

	It("date a citation that gives no time by its reference's own, and a citation's own time first", func(ctx SpecContext) {
		w := newWorld(ctx)
		r := w.record(ctx, interest("I"))
		dated := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
		ref := w.must(ctx, createReference(&horizonv1.Reference{Uri: "https://example.invalid/dated", SourceTime: timestamppb.New(dated)})).GetResources()[0].GetResource().GetReference()
		cite := func(body string, at *timestamppb.Timestamp) {
			m := addContribution(r.GetId(), "finding", body)
			m.GetAddContribution().GetContribution().Provenance = &horizonv1.Provenance{Sources: []*horizonv1.SourceAssociation{{ReferenceId: ref.GetId(), SourceTime: at}}}
			w.must(ctx, m)
		}
		cite("By the reference", nil)
		cite("By the citation", timestamppb.New(dated.AddDate(0, -6, 0)))
		bodies := func(req *horizonv1.ListContributionsRequest) []string {
			out := []string{}
			for _, c := range w.contributions(ctx, req) {
				out = append(out, c.GetBody())
			}
			return out
		}
		november := &horizonv1.ListContributionsRequest{SourceAfter: timestamppb.New(dated.AddDate(0, 0, -19)), SourceBefore: timestamppb.New(dated.AddDate(0, 0, 11))}
		Expect(bodies(november)).To(Equal([]string{"By the reference"}), "the citation's own time wins over the reference's")
		Expect(bodies(&horizonv1.ListContributionsRequest{SourceBefore: timestamppb.New(dated.AddDate(0, -1, 0))})).To(Equal([]string{"By the citation"}))

		By("and a reference corrected later still dates what cited it by the revision cited")
		w.must(ctx, updateReference(ref.GetId(), 1, &horizonv1.ReferencePatch{SourceTime: timestamppb.New(dated.AddDate(0, 1, 0))}, "source_time"))
		Expect(bodies(november)).To(Equal([]string{"By the reference"}))
	})

	It("can be a relation's source, now that they exist", func(ctx SpecContext) {
		w := newWorld(ctx)
		r := w.record(ctx, interest("I"))
		c := w.must(ctx, addContribution(r.GetId(), "finding", "x")).GetResources()[0].GetResource().GetContribution()
		w.must(ctx, createRelation("informs", contributionRef(c.GetId()), recordRef(r.GetId())))
	})
})

var _ = Describe("Decisions", Label(testsupport.DBLabel), func() {
	It("change none of the records they affect, and list by affected record and decision-maker", func(ctx SpecContext) {
		w := newWorld(ctx)
		a, b := w.record(ctx, outcome("A", "x")), w.record(ctx, strategy("B"))
		d := w.must(ctx, recordDecision("Pursue A by B", "Avery Example", a.GetId(), b.GetId())).GetResources()
		Expect(d).To(HaveLen(1), "only the decision was written")
		Expect(w.getRecord(ctx, a.GetId()).GetMeta().GetRevision()).To(Equal(int64(1)))
		Expect(state(w.getRecord(ctx, b.GetId()))).To(Equal("proposed"))
		dec := d[0].GetResource().GetDecision()
		Expect(dec.GetAffectedRecordIds()).To(ConsistOf(a.GetId(), b.GetId()))

		w.must(ctx, recordDecision("Something else", "Someone", b.GetId()))
		Expect(w.decisions(ctx, &horizonv1.ListDecisionsRequest{AffectedRecordId: a.GetId()})).To(HaveLen(1))
		Expect(w.decisions(ctx, &horizonv1.ListDecisionsRequest{DecisionMakerName: "Someone"})).To(HaveLen(1))
		Expect(w.decisions(ctx, &horizonv1.ListDecisionsRequest{})[0].GetChoice()).To(Equal("Something else"), "newest first")

		By("a decision needs a choice and at least one existing record")
		_, err := w.apply(ctx, recordDecision("", "x", a.GetId()))
		Expect(detail(err).GetFieldPath()).To(Equal("decision.choice"))
		_, err = w.apply(ctx, recordDecision("Nothing", "x"))
		Expect(detail(err).GetFieldPath()).To(Equal("decision.affected_record_ids"))
		_, err = w.apply(ctx, recordDecision("Ghost", "x", "01ARZ3NDEKTSV4RRFFQ69G5FAV"))
		Expect(detail(err).GetFieldPath()).To(Equal("decision.affected_record_ids[0]"))

		By("superseding one keeps it, and its replacement says so")
		rep := w.must(ctx, &horizonv1.Mutation{Operation: &horizonv1.Mutation_SupersedeDecision{SupersedeDecision: &horizonv1.SupersedeDecisionMutation{
			DecisionId: dec.GetId(), Replacement: &horizonv1.DecisionDraft{Choice: "Pursue A another way", AffectedRecordIds: []string{a.GetId()}}}}}).GetResources()[0].GetResource().GetDecision()
		Expect(rep.GetSupersedesId()).To(Equal(dec.GetId()))
		Expect(w.decisions(ctx, &horizonv1.ListDecisionsRequest{AffectedRecordId: a.GetId()})).To(HaveLen(1))
		Expect(w.decisions(ctx, &horizonv1.ListDecisionsRequest{AffectedRecordId: a.GetId(), IncludeSuperseded: true})).To(HaveLen(2))
	})

	It("and a commitment may cite each other in one ChangeSet", func(ctx SpecContext) {
		w := newWorld(ctx)
		goal := w.record(ctx, outcome("Goal", "x"))
		c := commitment("Invest", goal.GetId())
		c.GetCommitment().AuthorityBasis = &horizonv1.AuthorityBasis{Explanation: "Decided", DecisionIds: []string{"why"}}
		dm := recordDecision("Invest in the goal", "Someone", "invest")
		dm.GetRecordDecision().Alias = "why"
		res := w.must(ctx,
			&horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRecord{CreateRecord: &horizonv1.CreateRecordMutation{Alias: "invest", Record: c}}},
			dm,
		)
		Expect(res.GetResources()).To(HaveLen(2))
	})
})

var _ = Describe("Assessments", Label(testsupport.DBLabel), func() {
	It("of an earlier outcome revision resolve their criteria against it, and refuse a criterion it lacks", func(ctx SpecContext) {
		w := newWorld(ctx)
		o := outcome("Users", "People use it")
		o.GetOutcome().Criteria = []*horizonv1.Criterion{{Id: "criterion-users", Description: "users"}}
		rec := w.record(ctx, o)
		w.must(ctx, updateRecord(&horizonv1.UpdateRecordMutation{RecordId: rec.GetId(), ExpectedRevision: 1,
			Patch:      &horizonv1.RecordPatch{Payload: &horizonv1.RecordPatch_Outcome{Outcome: &horizonv1.OutcomePatch{Criteria: []*horizonv1.Criterion{{Id: "criterion-deployments"}}}}},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"outcome.criteria"}}}))

		a := w.must(ctx, recordAssessment(rec.GetId(), ptr(int64(1)), "partly_met", "criterion-users")).GetResources()[0].GetResource().GetAssessment()
		Expect(a.GetOutcomeRevision()).To(Equal(int64(1)))

		_, err := w.apply(ctx, recordAssessment(rec.GetId(), ptr(int64(1)), "met", "criterion-deployments"))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_FIELD))
		Expect(detail(err).GetFieldPath()).To(Equal("assessment.observations[0].criterion_id"))
		_, err = w.apply(ctx, recordAssessment(rec.GetId(), ptr(int64(3)), "met"))
		Expect(detail(err).GetFieldPath()).To(Equal("assessment.outcome_revision"))

		current := w.must(ctx, recordAssessment(rec.GetId(), nil, "unknown", "criterion-deployments")).GetResources()[0].GetResource().GetAssessment()
		Expect(current.GetOutcomeRevision()).To(Equal(int64(2)), "the current revision when none is named")
	})

	It("change no outcome state, even when met", func(ctx SpecContext) {
		w := newWorld(ctx)
		rec := w.record(ctx, inState(outcome("Goal", "x"), "pursuing"))
		w.must(ctx, recordAssessment(rec.GetId(), nil, "met"))
		got := w.getRecord(ctx, rec.GetId())
		Expect(state(got)).To(Equal("pursuing"))
		Expect(got.GetMeta().GetRevision()).To(Equal(int64(1)))
	})

	It("assess only outcomes, need an explicit judgment and time, and may assess an outcome created in the same ChangeSet", func(ctx SpecContext) {
		w := newWorld(ctx)
		_, err := w.apply(ctx, recordAssessment(w.record(ctx, strategy("S")).GetId(), nil, "met"))
		Expect(detail(err).GetFieldPath()).To(Equal("outcome_id"))
		o := w.record(ctx, outcome("O", "x"))
		_, err = w.apply(ctx, recordAssessment(o.GetId(), nil, "unspecified"))
		Expect(detail(err).GetFieldPath()).To(Equal("assessment.judgment"))
		m := recordAssessment(o.GetId(), nil, "met")
		m.GetRecordAssessment().GetAssessment().AsOf = nil
		_, err = w.apply(ctx, m)
		Expect(detail(err).GetFieldPath()).To(Equal("assessment.as_of"))

		res := w.must(ctx,
			recordAssessment("fresh", nil, "unknown"),
			&horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRecord{CreateRecord: &horizonv1.CreateRecordMutation{Alias: "fresh", Record: outcome("Fresh", "x")}}},
		)
		Expect(res.GetResources()).To(HaveLen(2))
	})

	It("are corrected by a replacement of the same outcome", func(ctx SpecContext) {
		w := newWorld(ctx)
		o := w.record(ctx, outcome("O", "x"))
		a := w.must(ctx, recordAssessment(o.GetId(), nil, "not_met")).GetResources()[0].GetResource().GetAssessment()
		rep := w.must(ctx, &horizonv1.Mutation{Operation: &horizonv1.Mutation_SupersedeAssessment{SupersedeAssessment: &horizonv1.SupersedeAssessmentMutation{
			AssessmentId: a.GetId(), Replacement: &horizonv1.AssessmentDraft{AsOf: timestamppb.Now(), Judgment: horizonv1.AssessmentJudgment_ASSESSMENT_JUDGMENT_PARTLY_MET}}}}).GetResources()[0].GetResource().GetAssessment()
		Expect(rep.GetOutcomeId()).To(Equal(o.GetId()))
		Expect(rep.GetSupersedesId()).To(Equal(a.GetId()))
		Expect(w.assessments(ctx, &horizonv1.ListAssessmentsRequest{OutcomeId: o.GetId()})).To(HaveLen(1))
	})
})

var _ = Describe("Evidence stays bound to the measure it assessed", Label(testsupport.DBLabel), func() {
	It("keeps reporting the revision and criterion it assessed after the criterion is replaced", func(ctx SpecContext) {
		w := newWorld(ctx)
		By(`given an outcome whose criterion "criterion-users" was assessed at revision 1`)
		o := outcome("Adoption", "It is adopted")
		o.GetOutcome().Criteria = []*horizonv1.Criterion{{Id: "criterion-users", Description: "two users"}}
		rec := w.record(ctx, o)
		w.must(ctx, recordAssessment(rec.GetId(), nil, "partly_met", "criterion-users"))

		By(`when revision 2 replaces it with "criterion-deployments"`)
		w.must(ctx, updateRecord(&horizonv1.UpdateRecordMutation{RecordId: rec.GetId(), ExpectedRevision: 1,
			Patch:      &horizonv1.RecordPatch{Payload: &horizonv1.RecordPatch_Outcome{Outcome: &horizonv1.OutcomePatch{Criteria: []*horizonv1.Criterion{{Id: "criterion-deployments", Description: "two deployments"}}}}},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"outcome.criteria"}}}))

		By(`then the assessment still reports revision 1 and "criterion-users"`)
		all := w.assessments(ctx, &horizonv1.ListAssessmentsRequest{OutcomeId: rec.GetId()})
		Expect(all).To(HaveLen(1))
		Expect(all[0].GetOutcomeRevision()).To(Equal(int64(1)))
		Expect(all[0].GetObservations()[0].GetCriterionId()).To(Equal("criterion-users"))

		By("and the current criteria have no assessment")
		current := w.getRecord(ctx, rec.GetId())
		Expect(current.GetMeta().GetRevision()).To(Equal(int64(2)))
		for _, a := range all {
			Expect(a.GetOutcomeRevision()).NotTo(Equal(current.GetMeta().GetRevision()))
			for _, obs := range a.GetObservations() {
				Expect(obs.GetCriterionId()).NotTo(Equal("criterion-deployments"))
			}
		}
	})
})

var _ = Describe("An unknown judgment is not a failure", Label(testsupport.DBLabel), func() {
	It("reads unknown as the outcome's latest assessment, not not_met", func(ctx SpecContext) {
		w := newWorld(ctx)
		By("given an outcome with no evidence")
		rec := w.record(ctx, outcome("Unmeasured", "Unclear yet"))
		Expect(w.assessments(ctx, &horizonv1.ListAssessmentsRequest{OutcomeId: rec.GetId()})).To(BeEmpty())

		By("when an assessment with judgment unknown is recorded")
		w.must(ctx, recordAssessment(rec.GetId(), nil, "unknown"))

		By("then the outcome's latest assessment reads unknown, not not_met")
		latest := w.assessments(ctx, &horizonv1.ListAssessmentsRequest{OutcomeId: rec.GetId(), PageSize: 1})[0]
		Expect(latest.GetJudgment()).To(Equal(horizonv1.AssessmentJudgment_ASSESSMENT_JUDGMENT_UNKNOWN))
		wire, err := codec.Marshal(latest)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(wire)).To(ContainSubstring(`"judgment":"unknown"`))
	})
})

func (w world) contributions(ctx context.Context, req *horizonv1.ListContributionsRequest) []*horizonv1.Contribution {
	GinkgoHelper()
	res, err := w.svc.ListContributions(ctx, req)
	Expect(err).NotTo(HaveOccurred())
	return res.GetContributions()
}

func (w world) decisions(ctx context.Context, req *horizonv1.ListDecisionsRequest) []*horizonv1.Decision {
	GinkgoHelper()
	res, err := w.svc.ListDecisions(ctx, req)
	Expect(err).NotTo(HaveOccurred())
	return res.GetDecisions()
}

func (w world) assessments(ctx context.Context, req *horizonv1.ListAssessmentsRequest) []*horizonv1.Assessment {
	GinkgoHelper()
	res, err := w.svc.ListAssessments(ctx, req)
	Expect(err).NotTo(HaveOccurred())
	return res.GetAssessments()
}

func (w world) getContribution(ctx context.Context, id string) *horizonv1.Contribution {
	GinkgoHelper()
	res, err := w.svc.GetResource(ctx, &horizonv1.GetResourceRequest{Selector: &horizonv1.GetResourceRequest_Ref{Ref: contributionRef(id)}})
	Expect(err).NotTo(HaveOccurred())
	return res.GetResource().GetContribution()
}

func contributionRef(id string) *horizonv1.ResourceRef {
	return &horizonv1.ResourceRef{Type: horizonv1.ResourceType_RESOURCE_TYPE_CONTRIBUTION, Id: id}
}

func linkNames(links []*horizonv1.Link) []string {
	out := []string{}
	for _, l := range links {
		out = append(out, codec.EnumName(l.GetStructural())+" "+l.GetFrom().GetId()+" "+l.GetTo().GetId())
	}
	return out
}

func contributionKind(name string) horizonv1.ContributionKind {
	v, ok := codec.Value(horizonv1.ContributionKind(0).Descriptor(), name)
	Expect(ok).To(BeTrue(), name)
	return horizonv1.ContributionKind(v.Number())
}

func addContribution(record, kind, body string) *horizonv1.Mutation {
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_AddContribution{AddContribution: &horizonv1.AddContributionMutation{
		RecordId: record, Contribution: &horizonv1.ContributionDraft{Kind: contributionKind(kind), Body: body}}}}
}

func supersedeContribution(id, kind, body string) *horizonv1.Mutation {
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_SupersedeContribution{SupersedeContribution: &horizonv1.SupersedeContributionMutation{
		ContributionId: id, Replacement: &horizonv1.ContributionDraft{Kind: contributionKind(kind), Body: body}}}}
}

func recordDecision(choice, maker string, affected ...string) *horizonv1.Mutation {
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_RecordDecision{RecordDecision: &horizonv1.RecordDecisionMutation{Decision: &horizonv1.DecisionDraft{
		Choice: choice, AffectedRecordIds: affected, DecisionMaker: &horizonv1.Actor{Name: maker}}}}}
}

func recordAssessment(outcome string, rev *int64, judgment string, criteria ...string) *horizonv1.Mutation {
	v, ok := codec.Value(horizonv1.AssessmentJudgment(0).Descriptor(), judgment)
	Expect(ok).To(BeTrue(), judgment)
	d := &horizonv1.AssessmentDraft{OutcomeRevision: rev, AsOf: timestamppb.Now(), Judgment: horizonv1.AssessmentJudgment(v.Number())}
	for _, c := range criteria {
		d.Observations = append(d.Observations, &horizonv1.Observation{CriterionId: c, Text: "observed"})
	}
	return &horizonv1.Mutation{Operation: &horizonv1.Mutation_RecordAssessment{RecordAssessment: &horizonv1.RecordAssessmentMutation{OutcomeId: outcome, Assessment: d}}}
}

var _ = Describe("Historical records created against records later in the same ChangeSet", Label(testsupport.DBLabel), func() {
	It("commit, since aliases resolve regardless of order", func(ctx SpecContext) {
		w := newWorld(ctx)
		res := w.must(ctx,
			addContribution("fresh", "finding", "About the new one"),
			recordDecision("Make it", "Someone", "fresh"),
			&horizonv1.Mutation{Operation: &horizonv1.Mutation_CreateRecord{CreateRecord: &horizonv1.CreateRecordMutation{Alias: "fresh", Record: interest("Fresh")}}},
		)
		Expect(res.GetResources()).To(HaveLen(3))
	})
})

var _ = Describe("Correcting an assessment", Label(testsupport.DBLabel), func() {
	It("assesses the revision the original assessed unless it names another", func(ctx SpecContext) {
		w := newWorld(ctx)
		o := outcome("Measured", "x")
		o.GetOutcome().Criteria = []*horizonv1.Criterion{{Id: "old"}}
		rec := w.record(ctx, o)
		a := w.must(ctx, recordAssessment(rec.GetId(), nil, "not_met", "old")).GetResources()[0].GetResource().GetAssessment()
		w.must(ctx, updateRecord(&horizonv1.UpdateRecordMutation{RecordId: rec.GetId(), ExpectedRevision: 1,
			Patch:      &horizonv1.RecordPatch{Payload: &horizonv1.RecordPatch_Outcome{Outcome: &horizonv1.OutcomePatch{Criteria: []*horizonv1.Criterion{{Id: "new"}}}}},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"outcome.criteria"}}}))
		correct := func(rev *int64, criterion string) (*horizonv1.MutationResult, error) {
			return w.apply(ctx, &horizonv1.Mutation{Operation: &horizonv1.Mutation_SupersedeAssessment{SupersedeAssessment: &horizonv1.SupersedeAssessmentMutation{
				AssessmentId: a.GetId(), Replacement: &horizonv1.AssessmentDraft{OutcomeRevision: rev, AsOf: timestamppb.Now(), Judgment: horizonv1.AssessmentJudgment_ASSESSMENT_JUDGMENT_PARTLY_MET,
					Observations: []*horizonv1.Observation{{CriterionId: criterion, Text: "seen"}}}}}})
		}
		_, err := correct(ptr(int64(2)), "old")
		Expect(detail(err).GetFieldPath()).To(Equal("replacement.observations[0].criterion_id"), "naming revision 2 resolves against it")
		res, err := correct(nil, "old")
		Expect(err).NotTo(HaveOccurred())
		Expect(res.GetResources()[0].GetResource().GetAssessment().GetOutcomeRevision()).To(Equal(int64(1)))
	})
})
