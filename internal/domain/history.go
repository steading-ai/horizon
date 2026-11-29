package domain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/store"
)

// Contributions, decisions, and assessments (docs/domain-model.md §6–§7)
// are historical records. None is edited: a correction appends a
// replacement that supersedes the original, which stays readable. Each has
// at most one immediate replacement, of its own type, and a replacement
// keeps its original's primary record or outcome. A replacement replaces
// something already committed, so supersession cannot cycle.

const (
	contributionType = horizonv1.ResourceType_RESOURCE_TYPE_CONTRIBUTION
	decisionType     = horizonv1.ResourceType_RESOURCE_TYPE_DECISION
	assessmentType   = horizonv1.ResourceType_RESOURCE_TYPE_ASSESSMENT
)

type (
	contributionKind struct{}
	decisionKind     struct{}
	assessmentKind   struct{}
)

func init() {
	kinds[contributionType] = contributionKind{}
	kinds[decisionType] = decisionKind{}
	kinds[assessmentType] = assessmentKind{}
	operations["add_contribution"] = operation{creates: contributionType, apply: addContribution}
	operations["supersede_contribution"] = operation{creates: contributionType, apply: supersedeContribution}
	operations["record_decision"] = operation{creates: decisionType, apply: recordDecision}
	operations["supersede_decision"] = operation{creates: decisionType, apply: supersedeDecision}
	operations["record_assessment"] = operation{creates: assessmentType, apply: recordAssessment}
	operations["supersede_assessment"] = operation{creates: assessmentType, apply: supersedeAssessment}
	validators = append(validators, historyValid)
	// A contribution's identity names its record, and an assessment's names
	// its outcome and the revision assessed: rows a record created in the
	// same ChangeSet writes first.
	writtenLast[contributionType] = true
	writtenLast[assessmentType] = true
	incomingLinks = append(incomingLinks, historyLinksInto)
}

// draftPaths are where each operation's content sits in its mutation, for
// errors found once every mutation is staged.
var draftPaths = map[string]string{
	"add_contribution": "contribution", "supersede_contribution": "replacement",
	"record_decision": "decision", "supersede_decision": "replacement",
	"record_assessment": "assessment", "supersede_assessment": "replacement",
}

// replacementQueries find the committed replacement of a historical
// resource as of a snapshot.
var replacementQueries = map[horizonv1.ResourceType]func(ctx context.Context, q *store.Queries, id string, seq int64) (string, error){
	contributionType: func(ctx context.Context, q *store.Queries, id string, seq int64) (string, error) {
		return q.GetContributionReplacementAt(ctx, store.GetContributionReplacementAtParams{ID: id, Seq: seq})
	},
	decisionType: func(ctx context.Context, q *store.Queries, id string, seq int64) (string, error) {
		return q.GetDecisionReplacementAt(ctx, store.GetDecisionReplacementAtParams{ID: id, Seq: seq})
	},
	assessmentType: func(ctx context.Context, q *store.Queries, id string, seq int64) (string, error) {
		return q.GetAssessmentReplacementAt(ctx, store.GetAssessmentReplacementAtParams{ID: id, Seq: seq})
	},
}

// replacementOf is the resource that replaced id as of seq, or empty.
func replacementOf(ctx context.Context, q *store.Queries, t horizonv1.ResourceType, id string, seq int64) (string, error) {
	by, err := replacementQueries[t](ctx, q, id, seq)
	if errors.Is(err, store.ErrNoRows) {
		return "", nil
	}
	return by, err
}

// supersedesOf is the original a staged historical resource replaces.
func supersedesOf(m proto.Message) string {
	switch r := m.(type) {
	case *horizonv1.Contribution:
		return r.GetSupersedesId()
	case *horizonv1.Decision:
		return r.GetSupersedesId()
	case *horizonv1.Assessment:
		return r.GetSupersedesId()
	}
	return ""
}

// original stages the committed resource a replacement supersedes, refusing
// one that does not exist, one this ChangeSet creates, and one that already
// has a replacement, committed or in this ChangeSet.
func (p *plan) original(ctx context.Context, t horizonv1.ResourceType, id, path string) (*staged, error) {
	resolved, err := p.resolve(id, t, path)
	if err != nil {
		return nil, err
	}
	s, err := p.stage(ctx, t, resolved)
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			return nil, e.at(path)
		}
		return nil, err
	}
	if s.created {
		return nil, invalidField(path, "%s %s is created in this ChangeSet; a correction replaces something already recorded", typeName(t), resolved)
	}
	by, err := replacementOf(ctx, p.tx.Queries, t, resolved, p.head)
	if err != nil {
		return nil, err
	}
	for _, k := range p.order {
		if k.t == t && p.staged[k].created && supersedesOf(p.staged[k].current) == resolved {
			by = k.id
		}
	}
	if by != "" {
		return nil, newError(horizonv1.ErrorReason_ERROR_REASON_ALREADY_SUPERSEDED,
			"%s %s is already replaced by %s; correct the replacement instead", typeName(t), resolved, by).at(path).on(ref(t, resolved))
	}
	return s, nil
}

// historySources resolves and checks a draft's provenance sources.
func (p *plan) historySources(ctx context.Context, prov *horizonv1.Provenance, path string) (*horizonv1.Provenance, error) {
	if prov == nil {
		return nil, nil
	}
	prov = proto.Clone(prov).(*horizonv1.Provenance)
	if err := p.resolveSources(prov, path+".provenance.sources"); err != nil {
		return nil, err
	}
	return prov, p.checkSources(ctx, prov.GetSources(), path+".provenance.sources")
}

// Contributions.

// contributionVersion is a stored contribution version without its search
// document.
type contributionVersion = store.GetContributionVersionAtRow

func addContribution(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.AddContributionMutation)
	record, err := p.resolve(m.GetRecordId(), recordType, "record_id")
	if err != nil {
		return err
	}
	if m.ExpectedRecordRevision != nil {
		// Only when asked: an append does not otherwise depend on the
		// record's revision (docs/api.md §4).
		s, err := p.stage(ctx, recordType, record)
		if err != nil {
			var e *Error
			if errors.As(err, &e) {
				return e.at("record_id")
			}
			return err
		}
		if err := p.expect(s, m.GetExpectedRecordRevision()); err != nil {
			return err
		}
	}
	return p.createContribution(ctx, m.GetAlias(), record, "", m.GetContribution(), "contribution")
}

func supersedeContribution(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.SupersedeContributionMutation)
	s, err := p.original(ctx, contributionType, m.GetContributionId(), "contribution_id")
	if err != nil {
		return err
	}
	orig := s.current.(*horizonv1.Contribution)
	if err := p.createContribution(ctx, m.GetAlias(), orig.GetRecordId(), orig.GetId(), m.GetReplacement(), "replacement"); err != nil {
		return err
	}
	p.lastCreated().reason = m.GetReason()
	return nil
}

func (p *plan) createContribution(ctx context.Context, alias, record, supersedes string, d *horizonv1.ContributionDraft, path string) error {
	if d == nil {
		return invalidField(path, "the mutation carries no contribution")
	}
	if d.GetKind() == horizonv1.ContributionKind_CONTRIBUTION_KIND_UNSPECIFIED {
		return invalidField(path+".kind", "name what the contribution adds: finding, observation, question, reflection, or synthesis")
	}
	if strings.TrimSpace(d.GetBody()) == "" {
		return invalidField(path+".body", "a contribution needs a body")
	}
	prov, err := p.historySources(ctx, d.GetProvenance(), path)
	if err != nil {
		return err
	}
	if err := p.checkKeys(ctx, contributionType, d.GetExternalKeys(), path+".external_keys"); err != nil {
		return err
	}
	c := &horizonv1.Contribution{RecordId: record, Kind: d.GetKind(), Body: d.GetBody(), Provenance: prov, Tags: dedupe(d.GetTags()), SupersedesId: supersedes}
	c.Id = p.newID(contributionType, alias)
	p.create(contributionType, c.GetId(), c, d.GetExternalKeys())
	return nil
}

func (contributionKind) load(ctx context.Context, p *plan, id string) (proto.Message, int64, bool, error) {
	v, err := p.tx.GetContributionVersionAt(ctx, store.GetContributionVersionAtParams{ContributionID: id, Seq: p.head})
	if errors.Is(err, store.ErrNoRows) {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	c, err := contributionFromRows(ctx, p.tx.Queries, v)
	if err != nil {
		return nil, 0, false, err
	}
	return stripRevisions(c), v.Revision, true, nil
}

func contributionFromRows(ctx context.Context, q *store.Queries, v contributionVersion) (*horizonv1.Contribution, error) {
	ident, err := q.GetContribution(ctx, v.ContributionID)
	if err != nil {
		return nil, err
	}
	kind, _ := codec.Value(horizonv1.ContributionKind(0).Descriptor(), v.Kind)
	c := &horizonv1.Contribution{
		Id: v.ContributionID, RecordId: ident.RecordID, Kind: horizonv1.ContributionKind(kind.Number()), Body: v.Body,
		Tags: nonNil(v.Tags), SupersedesId: deref(ident.SupersedesID),
	}
	if c.Provenance, err = provenanceFromRows(ctx, q, "contribution", v.ContributionID, v.Revision, v.Provenance); err != nil {
		return nil, err
	}
	return c, nil
}

func (contributionKind) identity(ctx context.Context, p *plan, s *staged) error {
	c := s.current.(*horizonv1.Contribution)
	return p.tx.InsertContribution(ctx, store.InsertContributionParams{ID: c.GetId(), RecordID: c.GetRecordId(), SupersedesID: optional(c.GetSupersedesId()), CreatedSeq: p.seq})
}

func (contributionKind) write(ctx context.Context, p *plan, s *staged) error {
	c := s.current.(*horizonv1.Contribution)
	prov, sources, err := provenanceToRows(c.GetProvenance())
	if err != nil {
		return err
	}
	if err := p.tx.InsertContributionVersion(ctx, store.InsertContributionVersionParams{
		ContributionID: c.GetId(), Revision: 1, ValidFrom: p.seq, Kind: codec.EnumName(c.GetKind()), Body: c.GetBody(), Provenance: prov, Tags: nonNil(c.GetTags()),
	}); err != nil {
		return err
	}
	return p.writeSources(ctx, "contribution", c.GetId(), 1, "provenance", sources)
}

func (contributionKind) get(ctx context.Context, r *reader, id string, seq, rev int64) (*horizonv1.Resource, error) {
	var v contributionVersion
	if rev > 0 {
		row, err := r.q.GetContributionVersion(ctx, store.GetContributionVersionParams{ContributionID: id, Revision: rev})
		if err != nil {
			return nil, noRows(err, ref(contributionType, id))
		}
		v = contributionVersion(row)
	} else {
		row, err := r.q.GetContributionVersionAt(ctx, store.GetContributionVersionAtParams{ContributionID: id, Seq: seq})
		if err != nil {
			return nil, noRows(err, ref(contributionType, id))
		}
		v = row
	}
	c, err := contributionFromRows(ctx, r.q, v)
	if err != nil {
		return nil, err
	}
	ident, err := r.q.GetContribution(ctx, id)
	if err != nil {
		return nil, err
	}
	if c.Meta, err = r.meta(ctx, contributionType, id, ident.CreatedSeq, v.Revision, v.ValidFrom); err != nil {
		return nil, err
	}
	if c.ExternalKeys, err = r.externalKeys(ctx, contributionType, id); err != nil {
		return nil, err
	}
	if c.SupersededById, err = replacementOf(ctx, r.q, contributionType, id, readSeq(seq)); err != nil {
		return nil, err
	}
	return &horizonv1.Resource{Resource: &horizonv1.Resource_Contribution{Contribution: c}}, nil
}

func (contributionKind) revisions(ctx context.Context, r *reader, id string, seq int64) ([]revisionAt, error) {
	rows, err := r.q.ListContributionRevisions(ctx, store.ListContributionRevisionsParams{ContributionID: id, Seq: seq})
	if err != nil {
		return nil, err
	}
	out := make([]revisionAt, len(rows))
	for i, row := range rows {
		out[i] = revisionAt{revision: row.Revision, seq: row.ValidFrom}
	}
	return out, nil
}

func (contributionKind) links(_ context.Context, _ *reader, res *horizonv1.Resource, _ int64) ([]*horizonv1.Link, error) {
	c := res.GetContribution()
	from := ref(contributionType, c.GetId())
	links := []*horizonv1.Link{structuralLink(horizonv1.StructuralKind_STRUCTURAL_KIND_CONTRIBUTION_RECORD, from, ref(recordType, c.GetRecordId()))}
	return append(links, supportingLinks(from, c.GetSupersedesId(), c.GetProvenance())...), nil
}

// supportingLinks are a historical resource's supersedes and source links.
func supportingLinks(from *horizonv1.ResourceRef, supersedes string, prov *horizonv1.Provenance) []*horizonv1.Link {
	var links []*horizonv1.Link
	if supersedes != "" {
		links = append(links, structuralLink(horizonv1.StructuralKind_STRUCTURAL_KIND_SUPERSEDES, from, ref(from.GetType(), supersedes)))
	}
	for _, src := range prov.GetSources() {
		links = append(links, structuralLink(horizonv1.StructuralKind_STRUCTURAL_KIND_SOURCE, from, ref(referenceType, src.GetReferenceId())))
	}
	return links
}

// Decisions.

func recordDecision(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.RecordDecisionMutation)
	return p.createDecision(ctx, m.GetAlias(), "", m.GetDecision(), "decision")
}

func supersedeDecision(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.SupersedeDecisionMutation)
	s, err := p.original(ctx, decisionType, m.GetDecisionId(), "decision_id")
	if err != nil {
		return err
	}
	if err := p.createDecision(ctx, m.GetAlias(), s.ref.GetId(), m.GetReplacement(), "replacement"); err != nil {
		return err
	}
	p.lastCreated().reason = m.GetReason()
	return nil
}

func (p *plan) createDecision(ctx context.Context, alias, supersedes string, d *horizonv1.DecisionDraft, path string) error {
	if d == nil {
		return invalidField(path, "the mutation carries no decision")
	}
	if strings.TrimSpace(d.GetChoice()) == "" {
		return invalidField(path+".choice", "a decision needs a choice")
	}
	if len(d.GetAffectedRecordIds()) == 0 {
		return invalidField(path+".affected_record_ids", "a decision affects at least one record")
	}
	affected, err := p.resolveAll(d.GetAffectedRecordIds(), recordType, path+".affected_record_ids")
	if err != nil {
		return err
	}
	prov, err := p.historySources(ctx, d.GetProvenance(), path)
	if err != nil {
		return err
	}
	if err := p.checkKeys(ctx, decisionType, d.GetExternalKeys(), path+".external_keys"); err != nil {
		return err
	}
	dec := &horizonv1.Decision{Choice: d.GetChoice(), Rationale: d.GetRationale(), AffectedRecordIds: affected, Provenance: prov, SupersedesId: supersedes}
	if d.GetDecisionMaker() != nil {
		dec.DecisionMaker = proto.Clone(d.GetDecisionMaker()).(*horizonv1.Actor)
	}
	if d.DecidedAt != nil {
		dec.DecidedAt = timestamppb.New(d.GetDecidedAt().AsTime().Truncate(time.Microsecond))
	}
	dec.Id = p.newID(decisionType, alias)
	p.create(decisionType, dec.GetId(), dec, d.GetExternalKeys())
	return nil
}

func (decisionKind) load(ctx context.Context, p *plan, id string) (proto.Message, int64, bool, error) {
	v, err := p.tx.GetDecisionVersionAt(ctx, store.GetDecisionVersionAtParams{DecisionID: id, Seq: p.head})
	if errors.Is(err, store.ErrNoRows) {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	d, err := decisionFromRows(ctx, p.tx.Queries, store.GetDecisionVersionRow(v))
	if err != nil {
		return nil, 0, false, err
	}
	return stripRevisions(d), v.Revision, true, nil
}

func decisionFromRows(ctx context.Context, q *store.Queries, v store.GetDecisionVersionRow) (*horizonv1.Decision, error) {
	ident, err := q.GetDecision(ctx, v.DecisionID)
	if err != nil {
		return nil, err
	}
	affected, err := q.ListDecisionAffected(ctx, store.ListDecisionAffectedParams{DecisionID: v.DecisionID, Revision: v.Revision})
	if err != nil {
		return nil, err
	}
	d := &horizonv1.Decision{Id: v.DecisionID, Choice: v.Choice, Rationale: v.Rationale, AffectedRecordIds: nonNil(affected), SupersedesId: deref(ident.SupersedesID)}
	actor := &horizonv1.Actor{}
	if err := loadJSON.Unmarshal(v.DecisionMaker, actor); err != nil {
		return nil, fmt.Errorf("domain: stored decision-maker of decision %s: %w", v.DecisionID, err)
	}
	if !proto.Equal(actor, &horizonv1.Actor{}) {
		d.DecisionMaker = actor
	}
	if v.DecidedAt != nil {
		d.DecidedAt = timestamppb.New(*v.DecidedAt)
	}
	if d.Provenance, err = provenanceFromRows(ctx, q, "decision", v.DecisionID, v.Revision, v.Provenance); err != nil {
		return nil, err
	}
	return d, nil
}

func (decisionKind) identity(ctx context.Context, p *plan, s *staged) error {
	d := s.current.(*horizonv1.Decision)
	return p.tx.InsertDecision(ctx, store.InsertDecisionParams{ID: d.GetId(), SupersedesID: optional(d.GetSupersedesId()), CreatedSeq: p.seq})
}

func (decisionKind) write(ctx context.Context, p *plan, s *staged) error {
	d := s.current.(*horizonv1.Decision)
	prov, sources, err := provenanceToRows(d.GetProvenance())
	if err != nil {
		return err
	}
	actor := json.RawMessage(`{}`)
	if d.GetDecisionMaker() != nil {
		if actor, err = storeJSON.Marshal(d.GetDecisionMaker()); err != nil {
			return err
		}
	}
	var at *time.Time
	if d.DecidedAt != nil {
		t := d.GetDecidedAt().AsTime()
		at = &t
	}
	if err := p.tx.InsertDecisionVersion(ctx, store.InsertDecisionVersionParams{
		DecisionID: d.GetId(), Revision: 1, ValidFrom: p.seq, Choice: d.GetChoice(), Rationale: d.GetRationale(),
		DecisionMaker: actor, Provenance: prov, DecidedAt: at,
	}); err != nil {
		return err
	}
	for i, record := range d.GetAffectedRecordIds() {
		if err := p.tx.InsertDecisionAffected(ctx, store.InsertDecisionAffectedParams{DecisionID: d.GetId(), Revision: 1, Ordinal: int64(i), RecordID: record}); err != nil {
			return err
		}
	}
	return p.writeSources(ctx, "decision", d.GetId(), 1, "provenance", sources)
}

func (decisionKind) get(ctx context.Context, r *reader, id string, seq, rev int64) (*horizonv1.Resource, error) {
	var v store.GetDecisionVersionRow
	var err error
	if rev > 0 {
		v, err = r.q.GetDecisionVersion(ctx, store.GetDecisionVersionParams{DecisionID: id, Revision: rev})
	} else {
		var row store.GetDecisionVersionAtRow
		row, err = r.q.GetDecisionVersionAt(ctx, store.GetDecisionVersionAtParams{DecisionID: id, Seq: seq})
		v = store.GetDecisionVersionRow(row)
	}
	if err != nil {
		return nil, noRows(err, ref(decisionType, id))
	}
	d, err := decisionFromRows(ctx, r.q, v)
	if err != nil {
		return nil, err
	}
	ident, err := r.q.GetDecision(ctx, id)
	if err != nil {
		return nil, err
	}
	if d.Meta, err = r.meta(ctx, decisionType, id, ident.CreatedSeq, v.Revision, v.ValidFrom); err != nil {
		return nil, err
	}
	if d.ExternalKeys, err = r.externalKeys(ctx, decisionType, id); err != nil {
		return nil, err
	}
	if d.SupersededById, err = replacementOf(ctx, r.q, decisionType, id, readSeq(seq)); err != nil {
		return nil, err
	}
	return &horizonv1.Resource{Resource: &horizonv1.Resource_Decision{Decision: d}}, nil
}

func (decisionKind) revisions(ctx context.Context, r *reader, id string, seq int64) ([]revisionAt, error) {
	rows, err := r.q.ListDecisionRevisions(ctx, store.ListDecisionRevisionsParams{DecisionID: id, Seq: seq})
	if err != nil {
		return nil, err
	}
	out := make([]revisionAt, len(rows))
	for i, row := range rows {
		out[i] = revisionAt{revision: row.Revision, seq: row.ValidFrom}
	}
	return out, nil
}

func (decisionKind) links(_ context.Context, _ *reader, res *horizonv1.Resource, _ int64) ([]*horizonv1.Link, error) {
	d := res.GetDecision()
	from := ref(decisionType, d.GetId())
	var links []*horizonv1.Link
	for _, record := range d.GetAffectedRecordIds() {
		links = append(links, structuralLink(horizonv1.StructuralKind_STRUCTURAL_KIND_DECISION_AFFECTS, from, ref(recordType, record)))
	}
	return append(links, supportingLinks(from, d.GetSupersedesId(), d.GetProvenance())...), nil
}

// Assessments.

func recordAssessment(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.RecordAssessmentMutation)
	outcome, err := p.resolve(m.GetOutcomeId(), recordType, "outcome_id")
	if err != nil {
		return err
	}
	return p.createAssessment(ctx, m.GetAlias(), outcome, "", m.GetAssessment(), "assessment")
}

func supersedeAssessment(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.SupersedeAssessmentMutation)
	s, err := p.original(ctx, assessmentType, m.GetAssessmentId(), "assessment_id")
	if err != nil {
		return err
	}
	orig := s.current.(*horizonv1.Assessment)
	replacement := m.GetReplacement()
	if replacement != nil && replacement.OutcomeRevision == nil {
		// A correction assesses what the original assessed unless it says
		// otherwise, so the evidence stays bound to that revision's measure.
		replacement = proto.Clone(replacement).(*horizonv1.AssessmentDraft)
		replacement.OutcomeRevision = &orig.OutcomeRevision
	}
	if err := p.createAssessment(ctx, m.GetAlias(), orig.GetOutcomeId(), orig.GetId(), replacement, "replacement"); err != nil {
		return err
	}
	p.lastCreated().reason = m.GetReason()
	return nil
}

func (p *plan) createAssessment(ctx context.Context, alias, outcome, supersedes string, d *horizonv1.AssessmentDraft, path string) error {
	if d == nil {
		return invalidField(path, "the mutation carries no assessment")
	}
	if d.GetAsOf() == nil {
		return invalidField(path+".as_of", "an assessment says the time it describes")
	}
	if d.GetJudgment() == horizonv1.AssessmentJudgment_ASSESSMENT_JUDGMENT_UNSPECIFIED {
		return invalidField(path+".judgment", "give the judgment explicitly: unknown, not_met, partly_met, or met")
	}
	for i, o := range d.GetObservations() {
		if o.DecimalValue != nil && !isDecimal(o.GetDecimalValue()) {
			return invalidField(fmt.Sprintf("%s.observations[%d].decimal_value", path, i), "%q is not a decimal number", o.GetDecimalValue())
		}
		if o.GetCriterionId() == "" && strings.TrimSpace(o.GetText()) == "" && o.DecimalValue == nil {
			return invalidField(fmt.Sprintf("%s.observations[%d]", path, i), "an observation needs text, a criterion, or a value")
		}
	}
	prov, err := p.historySources(ctx, d.GetProvenance(), path)
	if err != nil {
		return err
	}
	if err := p.checkKeys(ctx, assessmentType, d.GetExternalKeys(), path+".external_keys"); err != nil {
		return err
	}
	a := &horizonv1.Assessment{
		OutcomeId: outcome, OutcomeRevision: d.GetOutcomeRevision(), AsOf: timestamppb.New(d.GetAsOf().AsTime().Truncate(time.Microsecond)),
		Judgment: d.GetJudgment(), Provenance: prov, SupersedesId: supersedes,
	}
	for _, o := range d.GetObservations() {
		a.Observations = append(a.Observations, proto.Clone(o).(*horizonv1.Observation))
	}
	a.Id = p.newID(assessmentType, alias)
	p.create(assessmentType, a.GetId(), a, d.GetExternalKeys())
	return nil
}

func (assessmentKind) load(ctx context.Context, p *plan, id string) (proto.Message, int64, bool, error) {
	v, err := p.tx.GetAssessmentVersionAt(ctx, store.GetAssessmentVersionAtParams{AssessmentID: id, Seq: p.head})
	if errors.Is(err, store.ErrNoRows) {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	a, err := assessmentFromRows(ctx, p.tx.Queries, store.GetAssessmentVersionRow(v))
	if err != nil {
		return nil, 0, false, err
	}
	return stripRevisions(a), v.Revision, true, nil
}

func assessmentFromRows(ctx context.Context, q *store.Queries, v store.GetAssessmentVersionRow) (*horizonv1.Assessment, error) {
	ident, err := q.GetAssessment(ctx, v.AssessmentID)
	if err != nil {
		return nil, err
	}
	judgment, _ := codec.Value(horizonv1.AssessmentJudgment(0).Descriptor(), v.Judgment)
	a := &horizonv1.Assessment{
		Id: v.AssessmentID, OutcomeId: v.OutcomeID, OutcomeRevision: v.OutcomeRevision, AsOf: timestamppb.New(v.AsOf),
		Judgment: horizonv1.AssessmentJudgment(judgment.Number()), SupersedesId: deref(ident.SupersedesID),
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(v.Observations, &raw); err != nil {
		return nil, fmt.Errorf("domain: stored observations of assessment %s: %w", v.AssessmentID, err)
	}
	for _, r := range raw {
		o := &horizonv1.Observation{}
		if err := loadJSON.Unmarshal(r, o); err != nil {
			return nil, fmt.Errorf("domain: stored observation of assessment %s: %w", v.AssessmentID, err)
		}
		a.Observations = append(a.Observations, o)
	}
	if a.Provenance, err = provenanceFromRows(ctx, q, "assessment", v.AssessmentID, v.Revision, v.Provenance); err != nil {
		return nil, err
	}
	return a, nil
}

func (assessmentKind) identity(ctx context.Context, p *plan, s *staged) error {
	a := s.current.(*horizonv1.Assessment)
	return p.tx.InsertAssessment(ctx, store.InsertAssessmentParams{ID: a.GetId(), OutcomeID: a.GetOutcomeId(), SupersedesID: optional(a.GetSupersedesId()), CreatedSeq: p.seq})
}

func (assessmentKind) write(ctx context.Context, p *plan, s *staged) error {
	a := s.current.(*horizonv1.Assessment)
	prov, sources, err := provenanceToRows(a.GetProvenance())
	if err != nil {
		return err
	}
	observations := make([]json.RawMessage, 0, len(a.GetObservations()))
	for _, o := range a.GetObservations() {
		raw, err := storeJSON.Marshal(o)
		if err != nil {
			return err
		}
		observations = append(observations, raw)
	}
	stored, err := json.Marshal(observations)
	if err != nil {
		return err
	}
	if err := p.tx.InsertAssessmentVersion(ctx, store.InsertAssessmentVersionParams{
		AssessmentID: a.GetId(), Revision: 1, ValidFrom: p.seq, OutcomeID: a.GetOutcomeId(), OutcomeRevision: a.GetOutcomeRevision(),
		AsOf: a.GetAsOf().AsTime(), Judgment: codec.EnumName(a.GetJudgment()), Observations: stored, Provenance: prov,
	}); err != nil {
		return err
	}
	return p.writeSources(ctx, "assessment", a.GetId(), 1, "provenance", sources)
}

func (assessmentKind) get(ctx context.Context, r *reader, id string, seq, rev int64) (*horizonv1.Resource, error) {
	var v store.GetAssessmentVersionRow
	var err error
	if rev > 0 {
		v, err = r.q.GetAssessmentVersion(ctx, store.GetAssessmentVersionParams{AssessmentID: id, Revision: rev})
	} else {
		var row store.GetAssessmentVersionAtRow
		row, err = r.q.GetAssessmentVersionAt(ctx, store.GetAssessmentVersionAtParams{AssessmentID: id, Seq: seq})
		v = store.GetAssessmentVersionRow(row)
	}
	if err != nil {
		return nil, noRows(err, ref(assessmentType, id))
	}
	a, err := assessmentFromRows(ctx, r.q, v)
	if err != nil {
		return nil, err
	}
	ident, err := r.q.GetAssessment(ctx, id)
	if err != nil {
		return nil, err
	}
	if a.Meta, err = r.meta(ctx, assessmentType, id, ident.CreatedSeq, v.Revision, v.ValidFrom); err != nil {
		return nil, err
	}
	if a.ExternalKeys, err = r.externalKeys(ctx, assessmentType, id); err != nil {
		return nil, err
	}
	if a.SupersededById, err = replacementOf(ctx, r.q, assessmentType, id, readSeq(seq)); err != nil {
		return nil, err
	}
	return &horizonv1.Resource{Resource: &horizonv1.Resource_Assessment{Assessment: a}}, nil
}

func (assessmentKind) revisions(ctx context.Context, r *reader, id string, seq int64) ([]revisionAt, error) {
	rows, err := r.q.ListAssessmentRevisions(ctx, store.ListAssessmentRevisionsParams{AssessmentID: id, Seq: seq})
	if err != nil {
		return nil, err
	}
	out := make([]revisionAt, len(rows))
	for i, row := range rows {
		out[i] = revisionAt{revision: row.Revision, seq: row.ValidFrom}
	}
	return out, nil
}

func (assessmentKind) links(_ context.Context, _ *reader, res *horizonv1.Resource, _ int64) ([]*horizonv1.Link, error) {
	a := res.GetAssessment()
	from := ref(assessmentType, a.GetId())
	links := []*horizonv1.Link{structuralLink(horizonv1.StructuralKind_STRUCTURAL_KIND_ASSESSMENT_OUTCOME, from, ref(recordType, a.GetOutcomeId()))}
	return append(links, supportingLinks(from, a.GetSupersedesId(), a.GetProvenance())...), nil
}

// historyValid judges the historical resources a ChangeSet creates, now
// that every mutation is staged: a contribution's record and a decision's
// affected records exist, and an assessment's outcome is an outcome whose
// assessed revision defines every criterion its observations name.
func historyValid(ctx context.Context, p *plan) error {
	for _, k := range p.order {
		s := p.staged[k]
		if !s.created {
			continue
		}
		index, name := s.first()
		path := draftPaths[name]
		fail := func(err error) error { return atMutation(err, index, name) }
		switch r := s.current.(type) {
		case *horizonv1.Contribution:
			kind, err := p.recordKindAt(ctx, r.GetRecordId())
			if err != nil {
				return err
			}
			if kind == "" {
				return fail(notFound(ref(recordType, r.GetRecordId())).at("record_id"))
			}
		case *horizonv1.Decision:
			for i, record := range r.GetAffectedRecordIds() {
				kind, err := p.recordKindAt(ctx, record)
				if err != nil {
					return err
				}
				if kind == "" {
					return fail(notFound(ref(recordType, record)).at(fmt.Sprintf("%s.affected_record_ids[%d]", path, i)))
				}
			}
		case *horizonv1.Assessment:
			if err := p.assessedRevision(ctx, r, path); err != nil {
				return fail(err)
			}
		}
	}
	return nil
}

// assessedRevision fixes the outcome revision an assessment assesses — the
// outcome's revision once the ChangeSet applies, unless the caller named an
// earlier one — and resolves its observations' criteria against it.
func (p *plan) assessedRevision(ctx context.Context, a *horizonv1.Assessment, path string) error {
	s, err := p.stage(ctx, recordType, a.GetOutcomeId())
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			return e.at("outcome_id")
		}
		return err
	}
	current := s.current.(*horizonv1.Record)
	if current.GetOutcome() == nil {
		return invalidField("outcome_id", "record %s is a %s; only an outcome is assessed", a.GetOutcomeId(), recordKindOf(current))
	}
	final := s.revision
	if s.changed() {
		final++
	}
	rev := a.GetOutcomeRevision()
	if rev == 0 {
		rev = final
	}
	if rev < 1 || rev > final {
		return invalidField(path+".outcome_revision", "outcome %s has revisions 1 to %d, not %d", a.GetOutcomeId(), final, rev)
	}
	assessed := current
	if rev != final {
		if assessed, err = p.svc.readerOn(p.tx.Queries).record(ctx, a.GetOutcomeId(), 0, rev); err != nil {
			return err
		}
	}
	criteria := map[string]bool{}
	for _, c := range assessed.GetOutcome().GetCriteria() {
		criteria[c.GetId()] = true
	}
	for i, o := range a.GetObservations() {
		if o.GetCriterionId() != "" && !criteria[o.GetCriterionId()] {
			return invalidField(fmt.Sprintf("%s.observations[%d].criterion_id", path, i),
				"outcome %s at revision %d has no criterion %q; an observation's criterion resolves against the revision assessed", a.GetOutcomeId(), rev, o.GetCriterionId())
		}
	}
	a.OutcomeRevision = rev
	return nil
}

// historyLinksInto are the structural links into a resource from the
// historical resources: contributions attached to a record, decisions
// affecting it, assessments of it, and the replacement of a superseded one.
func historyLinksInto(ctx context.Context, r *reader, to *horizonv1.ResourceRef, seq int64) ([]*horizonv1.Link, error) {
	var links []*horizonv1.Link
	switch to.GetType() {
	case recordType:
		contributions, err := r.q.ListContributionsOfAt(ctx, store.ListContributionsOfAtParams{RecordID: to.GetId(), Seq: seq})
		if err != nil {
			return nil, err
		}
		for _, c := range contributions {
			links = append(links, structuralLink(horizonv1.StructuralKind_STRUCTURAL_KIND_CONTRIBUTION_RECORD, ref(contributionType, c), to))
		}
		decisions, err := r.q.ListDecisionsAffectingAt(ctx, store.ListDecisionsAffectingAtParams{RecordID: to.GetId(), Seq: seq})
		if err != nil {
			return nil, err
		}
		for _, d := range decisions {
			links = append(links, structuralLink(horizonv1.StructuralKind_STRUCTURAL_KIND_DECISION_AFFECTS, ref(decisionType, d), to))
		}
		assessments, err := r.q.ListAssessmentsOfAt(ctx, store.ListAssessmentsOfAtParams{OutcomeID: to.GetId(), Seq: seq})
		if err != nil {
			return nil, err
		}
		for _, a := range assessments {
			links = append(links, structuralLink(horizonv1.StructuralKind_STRUCTURAL_KIND_ASSESSMENT_OUTCOME, ref(assessmentType, a), to))
		}
	case contributionType, decisionType, assessmentType:
		by, err := replacementOf(ctx, r.q, to.GetType(), to.GetId(), seq)
		if err != nil {
			return nil, err
		}
		if by != "" {
			links = append(links, structuralLink(horizonv1.StructuralKind_STRUCTURAL_KIND_SUPERSEDES, ref(to.GetType(), by), to))
		}
	}
	return links, nil
}

// stripRevisions clears the reference revisions a stored resource's sources
// carry, which the server records and the engine does not compare.
func stripRevisions[M interface{ GetProvenance() *horizonv1.Provenance }](m M) M {
	for _, s := range m.GetProvenance().GetSources() {
		s.ReferenceRevision = 0
	}
	return m
}

// readSeq is the snapshot a read at seq sees, where 0 means a read by
// revision, which sees everything committed.
func readSeq(seq int64) int64 {
	if seq == 0 {
		return 1<<62 - 1
	}
	return seq
}

// optional is s as a nullable column value.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// lastCreated is the resource the current mutation just created.
func (p *plan) lastCreated() *staged {
	return p.staged[p.order[len(p.order)-1]]
}
