package domain

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/timestamppb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/store"
	"github.com/steading-ai/horizon/internal/ulid"
)

// Records (docs/domain-model.md §3–§5): six kinds behind one envelope,
// each with its own lifecycle. Kind never changes. Lifecycle changes go
// through TransitionRecord, area membership through SetRecordAreas, and
// visibility through archive and restore; none cascades to anything else.

const recordType = horizonv1.ResourceType_RESOURCE_TYPE_RECORD

type recordKind struct{}

func init() {
	kinds[recordType] = recordKind{}
	operations["create_record"] = operation{creates: recordType, apply: createRecord}
	operations["update_record"] = operation{apply: updateRecord}
	operations["transition_record"] = operation{apply: transitionRecord}
	operations["archive_record"] = operation{apply: func(ctx context.Context, p *plan, msg proto.Message) error {
		m := msg.(*horizonv1.ArchiveRecordMutation)
		return setRecordArchived(ctx, p, m.GetRecordId(), m.GetExpectedRevision(), true)
	}}
	operations["restore_record"] = operation{apply: func(ctx context.Context, p *plan, msg proto.Message) error {
		m := msg.(*horizonv1.RestoreRecordMutation)
		return setRecordArchived(ctx, p, m.GetRecordId(), m.GetExpectedRevision(), false)
	}}
	operations["set_record_areas"] = operation{apply: setRecordAreas}
	operations["adopt_possibility"] = operation{apply: adoptPossibility}
	validators = append(validators, recordsValid)
}

// The record kinds, by the name of their payload field.
const (
	kindInterest    = "interest"
	kindInquiry     = "inquiry"
	kindPossibility = "possibility"
	kindOutcome     = "outcome"
	kindStrategy    = "strategy"
	kindCommitment  = "commitment"
)

// transitions are the lifecycle changes docs/domain-model.md §5 permits:
// from each state, the states a TransitionRecord may move a record to.
// Moving back from a closed state is the explicit reopen or reconsider
// intent, never an automatic one.
var transitions = map[string]map[string][]string{
	kindInterest: {
		"active":  {"dormant", "retired"},
		"dormant": {"active", "retired"},
		"retired": {"active", "dormant"},
	},
	kindInquiry: {
		"open":     {"paused", "answered", "closed"},
		"paused":   {"open", "answered", "closed"},
		"answered": {"open"},
		"closed":   {"open"},
	},
	kindPossibility: {
		"open":      {"set_aside", "adopted", "rejected"},
		"set_aside": {"open", "adopted", "rejected"},
		"adopted":   {"open"},
		"rejected":  {"open"},
	},
	kindOutcome: {
		"proposed": {"pursuing", "paused", "achieved", "retired"},
		"pursuing": {"proposed", "paused", "achieved", "retired"},
		"paused":   {"proposed", "pursuing", "achieved", "retired"},
		"achieved": {"proposed", "pursuing", "paused"},
		"retired":  {"proposed", "pursuing", "paused"},
	},
	kindStrategy: {
		"proposed":   {"selected", "superseded", "retired"},
		"selected":   {"proposed", "superseded", "retired"},
		"superseded": {"proposed"},
		"retired":    {"proposed"},
	},
	kindCommitment: {
		"proposed":  {"active", "withdrawn"},
		"active":    {"paused", "fulfilled", "withdrawn"},
		"paused":    {"active", "fulfilled", "withdrawn"},
		"fulfilled": {},
		"withdrawn": {},
	},
}

// nextStates are the states TransitionRecord may move a record to from its
// current state: the kind's permitted transitions, but never achieved for a
// maintain outcome. A guard that depends on other records, such as a
// commitment's authority or a strategy's replacement, is judged when the
// transition is applied, not here.
func nextStates(rec *horizonv1.Record) []*horizonv1.RecordState {
	kind := recordKindOf(rec)
	var out []*horizonv1.RecordState
	for _, to := range transitions[kind][stateOf(rec)] {
		if kind == kindOutcome && to == "achieved" && rec.GetOutcome().GetMode() == horizonv1.OutcomeMode_OUTCOME_MODE_MAINTAIN {
			continue
		}
		out = append(out, recordStateOf(kind, to))
	}
	return out
}

// defaultState is the state a record is created in when none is given.
var defaultState = map[string]string{
	kindInterest: "active", kindInquiry: "open", kindPossibility: "open",
	kindOutcome: "proposed", kindStrategy: "proposed", kindCommitment: "proposed",
}

// recordKindOf is the kind a record's payload names, or empty.
func recordKindOf(r *horizonv1.Record) string {
	m := r.ProtoReflect()
	f := m.WhichOneof(m.Descriptor().Oneofs().ByName("payload"))
	if f == nil {
		return ""
	}
	return string(f.Name())
}

// payloadOf is a record's typed payload as a reflected message.
func payloadOf(r *horizonv1.Record) protoreflect.Message {
	m := r.ProtoReflect()
	f := m.WhichOneof(m.Descriptor().Oneofs().ByName("payload"))
	if f == nil {
		return nil
	}
	return m.Mutable(f).Message()
}

// stateOf is a record's state, as its short name.
func stateOf(r *horizonv1.Record) string {
	p := payloadOf(r)
	if p == nil {
		return ""
	}
	f := p.Descriptor().Fields().ByName("state")
	return codec.Short(f.Enum(), string(f.Enum().Values().ByNumber(p.Get(f).Enum()).Name()))
}

// setState sets a record's state from its short name.
func setState(r *horizonv1.Record, state string) {
	p := payloadOf(r)
	f := p.Descriptor().Fields().ByName("state")
	v, _ := codec.Value(f.Enum(), state)
	p.Set(f, protoreflect.ValueOfEnum(v.Number()))
}

func recordKindEnum(kind string) horizonv1.RecordKind {
	v, _ := codec.Value(horizonv1.RecordKind(0).Descriptor(), kind)
	return horizonv1.RecordKind(v.Number())
}

// The storage form: the fields that integrity, filtering, sorting, joins,
// or arithmetic use are columns or child rows (docs/architecture.md §4); the
// rest of the typed payload is JSON on the version row.

var (
	storeJSON = protojson.MarshalOptions{UseProtoNames: true}
	loadJSON  = protojson.UnmarshalOptions{DiscardUnknown: true}
)

// recordVersion is a stored record version: every column but the search
// document, which only the store's queries read.
type recordVersion = store.GetRecordVersionAtRow

// recordRow is a staged record as rows: the version and its children.
type recordRow struct {
	version     store.InsertRecordVersionParams
	areas       []string
	adoptions   []string
	decisions   []string
	sources     []*horizonv1.SourceAssociation
	authorities []*horizonv1.SourceAssociation
}

func toRow(r *horizonv1.Record) (recordRow, error) {
	kind := recordKindOf(r)
	payload := proto.Clone(payloadOf(r).Interface())
	pm := payload.ProtoReflect()
	row := recordRow{version: store.InsertRecordVersionParams{
		RecordID: r.GetId(), Kind: kind, Title: r.GetTitle(), Body: r.GetBody(), State: stateOf(r),
		Archived: r.GetArchived(), Tags: nonNil(r.GetTags()),
	}}
	clear := func(names ...protoreflect.Name) {
		for _, n := range names {
			pm.Clear(pm.Descriptor().Fields().ByName(n))
		}
	}
	clear("state")
	switch p := payload.(type) {
	case *horizonv1.Outcome:
		mode := codec.EnumName(p.GetMode())
		row.version.OutcomeMode = &mode
		if p.GetScale() != horizonv1.OutcomeScale_OUTCOME_SCALE_UNSPECIFIED {
			scale := codec.EnumName(p.GetScale())
			row.version.OutcomeScale = &scale
		}
		if p.TargetDate != nil {
			d, _ := time.Parse(time.DateOnly, p.GetTargetDate())
			row.version.TargetDate = &d
		}
		clear("mode", "scale", "target_date")
	case *horizonv1.Possibility:
		row.adoptions = p.GetAdoptionTargetIds()
		clear("adoption_target_ids")
	case *horizonv1.Commitment:
		target := p.GetTargetId()
		row.version.CommitmentTargetID = &target
		if p.GetPeriod().GetStart() != nil {
			t := p.GetPeriod().GetStart().AsTime()
			row.version.PeriodStart = &t
		}
		if p.GetPeriod().GetEnd() != nil {
			t := p.GetPeriod().GetEnd().AsTime()
			row.version.PeriodEnd = &t
		}
		if basis := p.GetAuthorityBasis(); basis != nil {
			row.decisions = basis.GetDecisionIds()
			for _, id := range basis.GetReferenceIds() {
				row.authorities = append(row.authorities, &horizonv1.SourceAssociation{ReferenceId: id})
			}
			b := pm.Mutable(pm.Descriptor().Fields().ByName("authority_basis")).Message()
			b.Clear(b.Descriptor().Fields().ByName("decision_ids"))
			b.Clear(b.Descriptor().Fields().ByName("reference_ids"))
		}
		clear("target_id", "period", "allocations")
	}
	payloadJSON, err := storeJSON.Marshal(payload)
	if err != nil {
		return recordRow{}, err
	}
	prov := proto.Clone(r.GetProvenance()).(*horizonv1.Provenance)
	if prov == nil {
		prov = &horizonv1.Provenance{}
	}
	row.sources = prov.GetSources()
	prov.Sources = nil
	provJSON, err := storeJSON.Marshal(prov)
	if err != nil {
		return recordRow{}, err
	}
	row.version.Payload, row.version.Provenance = payloadJSON, provJSON
	row.areas = r.GetAreaIds()
	return row, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// recordFromRows reads a record back from its version and children, as the
// engine stages it: with no revision metadata, external keys, or source
// revisions, which the reader adds.
func recordFromRows(v recordVersion, areas, adoptions, decisions []string, sources, authorities []*horizonv1.SourceAssociation) (*horizonv1.Record, error) {
	r := &horizonv1.Record{Id: v.RecordID, Kind: recordKindEnum(v.Kind), Title: v.Title, Body: v.Body, AreaIds: nonNil(areas), Tags: nonNil(v.Tags), Archived: v.Archived}
	prov := &horizonv1.Provenance{}
	if err := loadJSON.Unmarshal(v.Provenance, prov); err != nil {
		return nil, fmt.Errorf("domain: stored provenance of record %s: %w", v.RecordID, err)
	}
	prov.Sources = sources
	if !proto.Equal(prov, &horizonv1.Provenance{}) {
		r.Provenance = prov
	}
	rm := r.ProtoReflect()
	field := rm.Descriptor().Fields().ByName(protoreflect.Name(v.Kind))
	payload := rm.NewField(field).Message()
	if err := loadJSON.Unmarshal(v.Payload, payload.Interface()); err != nil {
		return nil, fmt.Errorf("domain: stored payload of record %s: %w", v.RecordID, err)
	}
	rm.Set(field, protoreflect.ValueOfMessage(payload))
	setState(r, v.State)
	switch p := payload.Interface().(type) {
	case *horizonv1.Outcome:
		p.Mode = enumOf[horizonv1.OutcomeMode](deref(v.OutcomeMode), horizonv1.OutcomeMode(0).Descriptor())
		p.Scale = enumOf[horizonv1.OutcomeScale](deref(v.OutcomeScale), horizonv1.OutcomeScale(0).Descriptor())
		if v.TargetDate != nil {
			d := v.TargetDate.Format(time.DateOnly)
			p.TargetDate = &d
		}
	case *horizonv1.Possibility:
		p.AdoptionTargetIds = adoptions
	case *horizonv1.Commitment:
		p.TargetId = deref(v.CommitmentTargetID)
		if v.PeriodStart != nil || v.PeriodEnd != nil {
			p.Period = &horizonv1.Period{}
			if v.PeriodStart != nil {
				p.Period.Start = timestamppb.New(*v.PeriodStart)
			}
			if v.PeriodEnd != nil {
				p.Period.End = timestamppb.New(*v.PeriodEnd)
			}
		}
		if p.AuthorityBasis != nil || len(decisions) > 0 || len(authorities) > 0 {
			if p.AuthorityBasis == nil {
				p.AuthorityBasis = &horizonv1.AuthorityBasis{}
			}
			p.AuthorityBasis.DecisionIds = decisions
			for _, a := range authorities {
				p.AuthorityBasis.ReferenceIds = append(p.AuthorityBasis.ReferenceIds, a.GetReferenceId())
			}
		}
	}
	return r, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// enumOf reads a stored short enum name into its value; an unknown or empty
// name is the zero value.
func enumOf[T ~int32](short string, ed protoreflect.EnumDescriptor) T {
	v, ok := codec.Value(ed, short)
	if !ok {
		return 0
	}
	return T(v.Number())
}

// loadRecordVersion reads one record version and its children.
func loadRecordVersion(ctx context.Context, q *store.Queries, v recordVersion) (*horizonv1.Record, error) {
	areas, err := q.ListMemberships(ctx, store.ListMembershipsParams{RecordID: v.RecordID, Revision: v.Revision})
	if err != nil {
		return nil, err
	}
	var adoptions, decisions []string
	if v.Kind == kindPossibility {
		if adoptions, err = q.ListAdoptionTargets(ctx, store.ListAdoptionTargetsParams{RecordID: v.RecordID, Revision: v.Revision}); err != nil {
			return nil, err
		}
	}
	var authorities []*horizonv1.SourceAssociation
	if v.Kind == kindCommitment {
		if decisions, err = q.ListAuthorityDecisions(ctx, store.ListAuthorityDecisionsParams{RecordID: v.RecordID, Revision: v.Revision}); err != nil {
			return nil, err
		}
		if authorities, err = sourcesOf(ctx, q, "record", v.RecordID, v.Revision, "authority"); err != nil {
			return nil, err
		}
	}
	sources, err := sourcesOf(ctx, q, "record", v.RecordID, v.Revision, "provenance")
	if err != nil {
		return nil, err
	}
	rec, err := recordFromRows(v, areas, adoptions, decisions, sources, authorities)
	if err != nil {
		return nil, err
	}
	if c := rec.GetCommitment(); c != nil {
		if c.Allocations, err = loadAllocations(ctx, q, v.RecordID, v.Revision); err != nil {
			return nil, err
		}
	}
	return rec, nil
}

func sourcesOf(ctx context.Context, q *store.Queries, ownerType, ownerID string, revision int64, role string) ([]*horizonv1.SourceAssociation, error) {
	r := &reader{q: q}
	return r.sources(ctx, ownerType, ownerID, revision, role)
}

// stagedForm strips what a stored record carries that the engine does not
// compare: the cited reference revisions, which the server records.
func stagedForm(r *horizonv1.Record) *horizonv1.Record {
	for _, s := range r.GetProvenance().GetSources() {
		s.ReferenceRevision = 0
	}
	return r
}

func (recordKind) load(ctx context.Context, p *plan, id string) (proto.Message, int64, bool, error) {
	v, err := p.tx.GetCurrentRecordVersion(ctx, id)
	if errors.Is(err, store.ErrNoRows) {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	r, err := loadRecordVersion(ctx, p.tx.Queries, recordVersion(v))
	if err != nil {
		return nil, 0, false, err
	}
	return stagedForm(r), v.Revision, true, nil
}

func (recordKind) identity(ctx context.Context, p *plan, s *staged) error {
	return p.tx.InsertRecord(ctx, store.InsertRecordParams{ID: s.ref.GetId(), Kind: recordKindOf(s.current.(*horizonv1.Record)), CreatedSeq: p.seq})
}

func (recordKind) write(ctx context.Context, p *plan, s *staged) error {
	r := s.current.(*horizonv1.Record)
	if !s.created {
		closed, err := p.tx.CloseRecordVersion(ctx, store.CloseRecordVersionParams{ValidTo: p.seq, RecordID: r.GetId()})
		if err != nil {
			return err
		}
		if closed != 1 {
			return fmt.Errorf("domain: record %s had %d current versions, not 1", r.GetId(), closed)
		}
	}
	row, err := toRow(r)
	if err != nil {
		return err
	}
	revision := s.revision + 1
	row.version.Revision, row.version.ValidFrom = revision, p.seq
	if err := p.tx.InsertRecordVersion(ctx, row.version); err != nil {
		return err
	}
	for _, area := range row.areas {
		if err := p.tx.InsertMembership(ctx, store.InsertMembershipParams{RecordID: r.GetId(), Revision: revision, AreaID: area}); err != nil {
			return err
		}
	}
	for i, target := range row.adoptions {
		if err := p.tx.InsertAdoptionTarget(ctx, store.InsertAdoptionTargetParams{RecordID: r.GetId(), Revision: revision, Ordinal: int64(i), TargetID: target}); err != nil {
			return err
		}
	}
	for i, decision := range row.decisions {
		if err := p.tx.InsertAuthorityDecision(ctx, store.InsertAuthorityDecisionParams{RecordID: r.GetId(), Revision: revision, Ordinal: int64(i), DecisionID: decision}); err != nil {
			return err
		}
	}
	if err := p.writeSources(ctx, "record", r.GetId(), revision, "provenance", row.sources); err != nil {
		return err
	}
	if r.GetCommitment() != nil {
		if err := p.writeAllocations(ctx, s, revision); err != nil {
			return err
		}
	}
	return p.writeSources(ctx, "record", r.GetId(), revision, "authority", row.authorities)
}

func (recordKind) get(ctx context.Context, r *reader, id string, seq, rev int64) (*horizonv1.Resource, error) {
	rec, err := r.record(ctx, id, seq, rev)
	if err != nil {
		return nil, err
	}
	return &horizonv1.Resource{Resource: &horizonv1.Resource_Record{Record: rec}}, nil
}

func (r *reader) record(ctx context.Context, id string, seq, rev int64) (*horizonv1.Record, error) {
	var v recordVersion
	var err error
	if rev > 0 {
		var row store.GetRecordVersionRow
		row, err = r.q.GetRecordVersion(ctx, store.GetRecordVersionParams{RecordID: id, Revision: rev})
		v = recordVersion(row)
	} else {
		v, err = r.q.GetRecordVersionAt(ctx, store.GetRecordVersionAtParams{RecordID: id, Seq: seq})
	}
	if err != nil {
		return nil, noRows(err, ref(recordType, id))
	}
	return r.recordFromVersion(ctx, v)
}

func (r *reader) recordFromVersion(ctx context.Context, v recordVersion) (*horizonv1.Record, error) {
	rec, err := loadRecordVersion(ctx, r.q, v)
	if err != nil {
		return nil, err
	}
	for _, a := range rec.GetCommitment().GetAllocations() {
		a.CommitmentId = v.RecordID
	}
	identity, err := r.q.GetRecord(ctx, v.RecordID)
	if err != nil {
		return nil, err
	}
	if rec.Meta, err = r.meta(ctx, recordType, v.RecordID, identity.CreatedSeq, v.Revision, v.ValidFrom); err != nil {
		return nil, err
	}
	if rec.ExternalKeys, err = r.externalKeys(ctx, recordType, v.RecordID); err != nil {
		return nil, err
	}
	return rec, nil
}

func (recordKind) revisions(ctx context.Context, r *reader, id string, seq int64) ([]revisionAt, error) {
	rows, err := r.q.ListRecordRevisions(ctx, store.ListRecordRevisionsParams{RecordID: id, Seq: seq})
	if err != nil {
		return nil, err
	}
	out := make([]revisionAt, len(rows))
	for i, row := range rows {
		out[i] = revisionAt{revision: row.Revision, seq: row.ValidFrom}
	}
	return out, nil
}

func (recordKind) links(_ context.Context, _ *reader, res *horizonv1.Resource, _ int64) ([]*horizonv1.Link, error) {
	rec := res.GetRecord()
	from := ref(recordType, rec.GetId())
	structural := func(kind horizonv1.StructuralKind, to *horizonv1.ResourceRef) *horizonv1.Link {
		return &horizonv1.Link{Kind: &horizonv1.Link_Structural{Structural: kind}, From: from, To: to}
	}
	var links []*horizonv1.Link
	for _, area := range rec.GetAreaIds() {
		links = append(links, structural(horizonv1.StructuralKind_STRUCTURAL_KIND_AREA_MEMBERSHIP, ref(areaType, area)))
	}
	for _, target := range rec.GetPossibility().GetAdoptionTargetIds() {
		links = append(links, structural(horizonv1.StructuralKind_STRUCTURAL_KIND_ADOPTION_TARGET, ref(recordType, target)))
	}
	if c := rec.GetCommitment(); c != nil {
		links = append(links, structural(horizonv1.StructuralKind_STRUCTURAL_KIND_COMMITMENT_TARGET, ref(recordType, c.GetTargetId())))
	}
	for _, src := range rec.GetProvenance().GetSources() {
		links = append(links, structural(horizonv1.StructuralKind_STRUCTURAL_KIND_SOURCE, ref(horizonv1.ResourceType_RESOURCE_TYPE_REFERENCE, src.GetReferenceId())))
	}
	return links, nil
}

// localID is the pattern of a caller-chosen local ID: a criterion's, an
// assumption's, or an open question's (docs/adrs/006-identifiers-and-resource-uris.md).
var localID = regexp.MustCompile(`^[a-z0-9._-]{1,64}$`)

// assignLocalIDs gives every item without an ID a fresh one, and refuses a
// malformed or repeated ID.
func assignLocalIDs(ids []*string, path string) error {
	seen := map[string]bool{}
	for i, id := range ids {
		at := fmt.Sprintf("%s[%d].id", path, i)
		if *id == "" {
			*id = strings.ToLower(ulid.New())
		} else if !localID.MatchString(*id) {
			return invalidField(at, "local ID %q is not 1 to 64 lowercase letters, digits, dots, hyphens, and underscores", *id)
		}
		if seen[*id] {
			return newError(horizonv1.ErrorReason_ERROR_REASON_LOCAL_ID_REUSED, "local ID %q appears twice in one list", *id).at(at)
		}
		seen[*id] = true
	}
	return nil
}

// normalizePayload checks a record's typed content and fills its effective
// defaults, for a creation or an edit. It does not judge state.
func normalizePayload(r *horizonv1.Record, path string) error {
	if strings.TrimSpace(r.GetTitle()) == "" {
		return invalidField(path+".title", "a record needs a title")
	}
	r.Tags = dedupe(r.GetTags())
	switch p := r.GetPayload().(type) {
	case *horizonv1.Record_Interest:
	case *horizonv1.Record_Inquiry:
		if strings.TrimSpace(p.Inquiry.GetQuestion()) == "" {
			return invalidField(path+".inquiry.question", "an inquiry needs a question")
		}
		ids := make([]*string, len(p.Inquiry.GetOpenQuestions()))
		for i, q := range p.Inquiry.GetOpenQuestions() {
			ids[i] = &q.Id
		}
		return assignLocalIDs(ids, path+".inquiry.open_questions")
	case *horizonv1.Record_Possibility:
	case *horizonv1.Record_Outcome:
		o := p.Outcome
		if strings.TrimSpace(o.GetDesiredCondition()) == "" {
			return invalidField(path+".outcome.desired_condition", "an outcome needs a desired condition")
		}
		if o.GetMode() == horizonv1.OutcomeMode_OUTCOME_MODE_UNSPECIFIED {
			o.Mode = horizonv1.OutcomeMode_OUTCOME_MODE_ACHIEVE
		}
		if o.TargetDate != nil {
			if _, err := time.Parse(time.DateOnly, o.GetTargetDate()); err != nil {
				return invalidField(path+".outcome.target_date", "target date %q is not a calendar date, YYYY-MM-DD", o.GetTargetDate())
			}
		}
		ids := make([]*string, len(o.GetCriteria()))
		for i, c := range o.GetCriteria() {
			ids[i] = &c.Id
			if t := c.GetTarget(); t != nil {
				at := fmt.Sprintf("%s.outcome.criteria[%d].target", path, i)
				if t.GetOperator() == horizonv1.ComparisonOperator_COMPARISON_OPERATOR_UNSPECIFIED {
					return invalidField(at+".operator", "a numeric target needs an operator")
				}
				if !isDecimal(t.GetDecimalValue()) {
					return invalidField(at+".decimal_value", "%q is not a decimal number", t.GetDecimalValue())
				}
			}
		}
		return assignLocalIDs(ids, path+".outcome.criteria")
	case *horizonv1.Record_Strategy:
		if strings.TrimSpace(p.Strategy.GetApproach()) == "" {
			return invalidField(path+".strategy.approach", "a strategy needs an approach")
		}
		ids := make([]*string, len(p.Strategy.GetAssumptions()))
		for i, a := range p.Strategy.GetAssumptions() {
			ids[i] = &a.Id
		}
		return assignLocalIDs(ids, path+".strategy.assumptions")
	case *horizonv1.Record_Commitment:
		c := p.Commitment
		if c.GetTargetId() == "" {
			return invalidField(path+".commitment.target_id", "a commitment needs a target")
		}
		if strings.TrimSpace(c.GetScope()) == "" {
			return invalidField(path+".commitment.scope", "a commitment needs a scope")
		}
		return normalizePeriod(&c.Period, path+".commitment.period")
	default:
		return invalidField(path+".payload", "a record needs a typed payload: interest, inquiry, possibility, outcome, strategy, or commitment")
	}
	return nil
}

var decimal = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)

func isDecimal(s string) bool { return decimal.MatchString(s) }

func dedupe(in []string) []string {
	out := []string{}
	for _, s := range in {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// stageRecord stages the record id names, by ID or alias.
func (p *plan) stageRecord(ctx context.Context, id, path string) (*staged, *horizonv1.Record, error) {
	resolved, err := p.resolve(id, recordType, path)
	if err != nil {
		return nil, nil, err
	}
	s, err := p.stage(ctx, recordType, resolved)
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			return nil, nil, e.at(path)
		}
		return nil, nil, err
	}
	return s, s.current.(*horizonv1.Record), nil
}

func createRecord(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.CreateRecordMutation)
	in := m.GetRecord()
	if in == nil {
		return invalidField("record", "the mutation carries no record")
	}
	if in.GetArchived() {
		return invalidField("record.archived", "a record is created visible; archive it once it exists")
	}
	r := &horizonv1.Record{Title: in.GetTitle(), Body: in.GetBody(), Tags: slices.Clone(in.GetTags())}
	if in.GetProvenance() != nil {
		r.Provenance = proto.Clone(in.GetProvenance()).(*horizonv1.Provenance)
	}
	rm, im := r.ProtoReflect(), in.ProtoReflect()
	if f := im.WhichOneof(im.Descriptor().Oneofs().ByName("payload")); f != nil {
		rm.Set(f, protoreflect.ValueOfMessage(proto.Clone(im.Get(f).Message().Interface()).ProtoReflect()))
	}
	if err := normalizePayload(r, "record"); err != nil {
		return err
	}
	if c := r.GetCommitment(); c != nil {
		if err := p.normalizeAllocations(ctx, "", c, nil, "record"); err != nil {
			return err
		}
	}
	kind := recordKindOf(r)
	if in.GetKind() != horizonv1.RecordKind_RECORD_KIND_UNSPECIFIED && in.GetKind() != recordKindEnum(kind) {
		return invalidField("record.kind", "kind is %s but the payload is a %s; the payload fixes the kind", codec.EnumName(in.GetKind()), kind)
	}
	r.Kind = recordKindEnum(kind)
	explicitState := stateOf(r) != "unspecified"
	if !explicitState {
		setState(r, defaultState[kind])
	}
	if err := p.checkKeys(ctx, recordType, in.GetExternalKeys(), "record.external_keys"); err != nil {
		return err
	}
	areas, err := p.resolveAll(in.GetAreaIds(), areaType, "record.area_ids")
	if err != nil {
		return err
	}
	r.AreaIds = areas
	if err := p.resolveRecordRefs(r, "record"); err != nil {
		return err
	}
	if err := p.checkSources(ctx, r.GetProvenance().GetSources(), "record.provenance.sources"); err != nil {
		return err
	}
	r.Id = p.newID(recordType, m.GetAlias())
	s := p.create(recordType, r.GetId(), r, in.GetExternalKeys())
	return claimRecord(p, s, explicitState)
}

// claimRecord claims every aspect a creation's request supplies, under the
// names later mutations claim them by, so a later mutation of the same
// ChangeSet setting one differently conflicts with it. What the request left
// to its default is not claimed: changing it later contradicts nothing.
func claimRecord(p *plan, s *staged, explicitState bool) error {
	r := s.current.(*horizonv1.Record)
	kind := recordKindOf(r)
	claims := map[string]string{}
	if explicitState {
		claims["state"] = stateOf(r)
	}
	if len(r.GetAreaIds()) > 0 {
		claims["areas"] = strings.Join(r.GetAreaIds(), ",")
	}
	paths := []string{}
	for path := range patchFields[""] {
		paths = append(paths, path)
	}
	for field := range patchFields[kind] {
		paths = append(paths, kind+"."+field)
	}
	for _, path := range paths {
		if v := fieldText(r, path); v != "" {
			claims[path] = v
		}
	}
	for aspect, value := range claims {
		if err := p.claim(s, aspect, value); err != nil {
			return err
		}
	}
	return nil
}

// resolveAll resolves a list of IDs or aliases of one type, sorted and
// without repeats, as a set is stored.
func (p *plan) resolveAll(ids []string, t horizonv1.ResourceType, path string) ([]string, error) {
	out := []string{}
	for i, id := range ids {
		resolved, err := p.resolve(id, t, fmt.Sprintf("%s[%d]", path, i))
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out, resolved) {
			out = append(out, resolved)
		}
	}
	slices.Sort(out)
	return out, nil
}

// resolveRecordRefs resolves the record IDs a payload names: a commitment's
// target, a possibility's adoption targets, and an authority basis's
// decisions.
func (p *plan) resolveRecordRefs(r *horizonv1.Record, path string) error {
	switch pl := r.GetPayload().(type) {
	case *horizonv1.Record_Commitment:
		target, err := p.resolve(pl.Commitment.GetTargetId(), recordType, path+".commitment.target_id")
		if err != nil {
			return err
		}
		pl.Commitment.TargetId = target
		if err := p.resolveBasis(pl.Commitment.GetAuthorityBasis(), path+".commitment.authority_basis"); err != nil {
			return err
		}
	case *horizonv1.Record_Possibility:
		targets := []string{}
		for i, id := range pl.Possibility.GetAdoptionTargetIds() {
			resolved, err := p.resolve(id, recordType, fmt.Sprintf("%s.possibility.adoption_target_ids[%d]", path, i))
			if err != nil {
				return err
			}
			if !slices.Contains(targets, resolved) {
				targets = append(targets, resolved)
			}
		}
		pl.Possibility.AdoptionTargetIds = targets
	}
	for i, src := range r.GetProvenance().GetSources() {
		id, err := p.resolve(src.GetReferenceId(), horizonv1.ResourceType_RESOURCE_TYPE_REFERENCE, fmt.Sprintf("%s.provenance.sources[%d].reference_id", path, i))
		if err != nil {
			return err
		}
		src.ReferenceId = id
		src.ReferenceRevision = 0
	}
	return nil
}

// resolveBasis resolves the decisions and references an authority basis
// cites, each once, in the order first given.
func (p *plan) resolveBasis(basis *horizonv1.AuthorityBasis, path string) error {
	if basis == nil {
		return nil
	}
	resolve := func(ids []string, t horizonv1.ResourceType, field string) ([]string, error) {
		out := []string{}
		for i, id := range ids {
			resolved, err := p.resolve(id, t, fmt.Sprintf("%s.%s[%d]", path, field, i))
			if err != nil {
				return nil, err
			}
			if !slices.Contains(out, resolved) {
				out = append(out, resolved)
			}
		}
		return out, nil
	}
	var err error
	if basis.DecisionIds, err = resolve(basis.GetDecisionIds(), horizonv1.ResourceType_RESOURCE_TYPE_DECISION, "decision_ids"); err != nil {
		return err
	}
	basis.ReferenceIds, err = resolve(basis.GetReferenceIds(), horizonv1.ResourceType_RESOURCE_TYPE_REFERENCE, "reference_ids")
	return err
}

// basisExists refuses an authority basis citing a decision or reference
// that does not exist, at the field naming it.
func (p *plan) basisExists(ctx context.Context, basis *horizonv1.AuthorityBasis, path string) error {
	for i, id := range basis.GetDecisionIds() {
		if p.staged[resKey{horizonv1.ResourceType_RESOURCE_TYPE_DECISION, id}] != nil {
			continue
		}
		found, err := p.tx.DecisionExists(ctx, id)
		if err != nil {
			return err
		}
		if !found {
			return notFound(ref(horizonv1.ResourceType_RESOURCE_TYPE_DECISION, id)).at(fmt.Sprintf("%s.decision_ids[%d]", path, i))
		}
	}
	for i, id := range basis.GetReferenceIds() {
		if _, err := p.referenceRevision(ctx, id); err != nil {
			var e *Error
			if errors.As(err, &e) {
				return e.at(fmt.Sprintf("%s.reference_ids[%d]", path, i))
			}
			return err
		}
	}
	return nil
}

// patchFields are the fields of each record kind's patch an update may name,
// and whether each is required, and so cannot be cleared.
var patchFields = map[string]map[string]bool{
	"":              {"title": true, "body": false, "tags": false, "provenance": false},
	kindInterest:    {"focus": false},
	kindInquiry:     {"question": true, "open_questions": false},
	kindPossibility: {},
	kindOutcome:     {"mode": true, "scale": false, "desired_condition": true, "criteria": false, "target_date": false, "review_condition": false},
	kindStrategy:    {"approach": true, "assumptions": false, "review_conditions": false},
	kindCommitment:  {"target_id": true, "scope": true, "owner": false, "decision_maker": false, "authority_basis": false, "allocations": false, "period": false, "review_condition": false},
}

func updateRecord(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.UpdateRecordMutation)
	s, r, err := p.stageRecord(ctx, m.GetRecordId(), "record_id")
	if err != nil {
		return err
	}
	if err := p.expect(s, m.GetExpectedRevision()); err != nil {
		return err
	}
	kind := recordKindOf(r)
	var priorAllocations []*horizonv1.Allocation
	for _, a := range r.GetCommitment().GetAllocations() {
		priorAllocations = append(priorAllocations, proto.Clone(a).(*horizonv1.Allocation))
	}
	fields := map[string]bool{}
	for name, required := range patchFields[""] {
		fields[name] = required
	}
	for name, required := range patchFields[kind] {
		fields[kind+"."+name] = required
	}
	patch := m.GetPatch()
	pm := patch.ProtoReflect()
	if f := pm.WhichOneof(pm.Descriptor().Oneofs().ByName("payload")); f != nil && string(f.Name()) != kind {
		return invalidField("patch."+string(f.Name()), "record %s is a %s; its kind never changes, so it takes no %s fields", r.GetId(), kind, f.Name())
	}
	update, clear, err := masks(m.GetUpdateMask().GetPaths(), m.GetClearMask().GetPaths(), fields)
	if err != nil {
		return err
	}
	for _, path := range update {
		if err := setRecordField(r, patch, path); err != nil {
			return err
		}
	}
	for _, path := range clear {
		clearRecordField(r, path)
	}
	if err := normalizePayload(r, "patch"); err != nil {
		return err
	}
	if c := r.GetCommitment(); c != nil {
		if err := p.normalizeAllocations(ctx, r.GetId(), c, priorAllocations, "patch"); err != nil {
			return err
		}
	}
	if err := p.resolveRecordRefs(r, "patch"); err != nil {
		return err
	}
	if err := p.checkSources(ctx, r.GetProvenance().GetSources(), "patch.provenance.sources"); err != nil {
		return err
	}
	for _, path := range append(slices.Clone(update), clear...) {
		if err := p.claim(s, path, fieldText(r, path)); err != nil {
			return err
		}
	}
	p.touch(s)
	return nil
}

// setRecordField assigns one masked path of a patch to a record: its
// supplied value, even an empty one, with a repeated value replacing the
// whole list (docs/api.md §4).
func setRecordField(r *horizonv1.Record, patch *horizonv1.RecordPatch, path string) error {
	head, field, nested := strings.Cut(path, ".")
	src, dst, name := patch.ProtoReflect(), r.ProtoReflect(), head
	if nested {
		src = src.Get(src.Descriptor().Fields().ByName(protoreflect.Name(head))).Message()
		dst, name = payloadOf(r), field
	}
	sf := src.Descriptor().Fields().ByName(protoreflect.Name(name))
	df := dst.Descriptor().Fields().ByName(protoreflect.Name(name))
	switch {
	case df.IsList():
		list := dst.NewField(df).List()
		from := src.Get(sf).List()
		for i := range from.Len() {
			v := from.Get(i)
			if df.Message() != nil {
				v = protoreflect.ValueOfMessage(proto.Clone(v.Message().Interface()).ProtoReflect())
			}
			list.Append(v)
		}
		dst.Set(df, protoreflect.ValueOfList(list))
	case df.Message() != nil:
		if !src.Has(sf) {
			return invalidField("patch."+path, "%s is in update_mask but the patch leaves it unset; name it in clear_mask to clear it", path)
		}
		dst.Set(df, protoreflect.ValueOfMessage(proto.Clone(src.Get(sf).Message().Interface()).ProtoReflect()))
	case df.Enum() != nil && src.Get(sf).Enum() == 0 && patchFields[head][field]:
		return invalidField("patch."+path, "%s is required, so it cannot be set to unspecified", path)
	default:
		dst.Set(df, src.Get(sf))
	}
	return nil
}

// clearRecordField clears one path of a record.
func clearRecordField(r *horizonv1.Record, path string) {
	head, field, nested := strings.Cut(path, ".")
	rm := r.ProtoReflect()
	if !nested {
		rm.Clear(rm.Descriptor().Fields().ByName(protoreflect.Name(head)))
		return
	}
	target := payloadOf(r)
	target.Clear(target.Descriptor().Fields().ByName(protoreflect.Name(field)))
}

// fieldText is a path's value as text, for claims.
func fieldText(r *horizonv1.Record, path string) string {
	head, field, nested := strings.Cut(path, ".")
	m := r.ProtoReflect()
	name := head
	if nested {
		m, name = payloadOf(r), field
	}
	f := m.Descriptor().Fields().ByName(protoreflect.Name(name))
	if !m.Has(f) {
		return ""
	}
	v := m.Get(f)
	switch {
	case f.IsList():
		var parts []string
		for i := range v.List().Len() {
			parts = append(parts, fmt.Sprint(v.List().Get(i).Interface()))
		}
		return strings.Join(parts, "\x00")
	case f.Message() != nil:
		raw, _ := proto.MarshalOptions{Deterministic: true}.Marshal(v.Message().Interface())
		return string(raw)
	}
	return fmt.Sprint(v.Interface())
}

func transitionRecord(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.TransitionRecordMutation)
	s, r, err := p.stageRecord(ctx, m.GetRecordId(), "record_id")
	if err != nil {
		return err
	}
	if err := p.expect(s, m.GetExpectedRevision()); err != nil {
		return err
	}
	kind := recordKindOf(r)
	tm := m.GetTo().ProtoReflect()
	f := tm.WhichOneof(tm.Descriptor().Oneofs().ByName("state"))
	if f == nil {
		return invalidField("to", "name the state to move to")
	}
	if string(f.Name()) != kind {
		return invalidField("to."+string(f.Name()), "record %s is a %s, so its states are a %s's", r.GetId(), kind, kind)
	}
	to := codec.Short(f.Enum(), string(f.Enum().Values().ByNumber(tm.Get(f).Enum()).Name()))
	if to == "unspecified" {
		return invalidField("to."+kind, "name the state to move to")
	}
	from := stateOf(r)
	if to != from && !slices.Contains(transitions[kind][from], to) {
		e := newError(horizonv1.ErrorReason_ERROR_REASON_INVALID_TRANSITION,
			"a %s cannot move from %s to %s; from %s it can move to %s", kind, from, to, from, orNone(transitions[kind][from])).at("to").on(s.ref)
		e.Detail.Allowed = transitions[kind][from]
		return e
	}
	c := r.GetCommitment()
	if c == nil && (m.GetAuthorityBasis() != nil || m.GetDecisionMaker() != nil) {
		return invalidField("authority_basis", "only a commitment's transition carries an authority basis or a decision-maker; record %s is a %s", r.GetId(), kind)
	}
	if m.GetAuthorityBasis() != nil {
		c.AuthorityBasis = proto.Clone(m.GetAuthorityBasis()).(*horizonv1.AuthorityBasis)
		if err := p.resolveBasis(c.AuthorityBasis, "authority_basis"); err != nil {
			return err
		}
		if err := p.claim(s, "commitment.authority_basis", fieldText(r, "commitment.authority_basis")); err != nil {
			return err
		}
	}
	if m.GetDecisionMaker() != nil {
		c.DecisionMaker = proto.Clone(m.GetDecisionMaker()).(*horizonv1.Actor)
		if err := p.claim(s, "commitment.decision_maker", fieldText(r, "commitment.decision_maker")); err != nil {
			return err
		}
	}
	if err := p.claim(s, "state", to); err != nil {
		return err
	}
	setState(r, to)
	if m.GetReason() != "" {
		s.reason = m.GetReason()
	}
	p.touch(s)
	return nil
}

func orNone(states []string) string {
	if len(states) == 0 {
		return "nothing: the state is terminal"
	}
	return strings.Join(states, ", ")
}

func setRecordArchived(ctx context.Context, p *plan, id string, expected int64, archived bool) error {
	s, r, err := p.stageRecord(ctx, id, "record_id")
	if err != nil {
		return err
	}
	if err := p.expect(s, expected); err != nil {
		return err
	}
	if err := p.claim(s, "archived", fmt.Sprint(archived)); err != nil {
		return err
	}
	r.Archived = archived
	p.touch(s)
	return nil
}

func setRecordAreas(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.SetRecordAreasMutation)
	s, r, err := p.stageRecord(ctx, m.GetRecordId(), "record_id")
	if err != nil {
		return err
	}
	if err := p.expect(s, m.GetExpectedRevision()); err != nil {
		return err
	}
	areas, err := p.resolveAll(m.GetAreaIds(), areaType, "area_ids")
	if err != nil {
		return err
	}
	if err := p.claim(s, "areas", strings.Join(areas, ",")); err != nil {
		return err
	}
	r.AreaIds = areas
	p.touch(s)
	return nil
}

func adoptPossibility(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.AdoptPossibilityMutation)
	s, r, err := p.stageRecord(ctx, m.GetPossibilityId(), "possibility_id")
	if err != nil {
		return err
	}
	if err := p.expect(s, m.GetExpectedRevision()); err != nil {
		return err
	}
	poss := r.GetPossibility()
	if poss == nil {
		return invalidField("possibility_id", "record %s is a %s, not a possibility", r.GetId(), recordKindOf(r))
	}
	if len(m.GetTargetIds()) == 0 {
		return newError(horizonv1.ErrorReason_ERROR_REASON_MISSING_ADOPTION_TARGET, "adopting a possibility needs at least one target").at("target_ids").on(s.ref)
	}
	from := stateOf(r)
	if from != "adopted" && !slices.Contains(transitions[kindPossibility][from], "adopted") {
		e := newError(horizonv1.ErrorReason_ERROR_REASON_INVALID_TRANSITION,
			"a %s possibility cannot be adopted; reconsider it as open first", from).on(s.ref)
		e.Detail.Allowed = transitions[kindPossibility][from]
		return e
	}
	for i, id := range m.GetTargetIds() {
		resolved, err := p.resolve(id, recordType, fmt.Sprintf("target_ids[%d]", i))
		if err != nil {
			return err
		}
		if !slices.Contains(poss.AdoptionTargetIds, resolved) {
			poss.AdoptionTargetIds = append(poss.AdoptionTargetIds, resolved)
		}
	}
	if err := p.claim(s, "state", "adopted"); err != nil {
		return err
	}
	setState(r, "adopted")
	if m.GetReason() != "" {
		s.reason = m.GetReason()
	}
	p.touch(s)
	return nil
}

// recordKindAt is the kind of the record id names, staged or committed, or
// empty when there is none.
func (p *plan) recordKindAt(ctx context.Context, id string) (string, error) {
	if s := p.staged[resKey{recordType, id}]; s != nil {
		return recordKindOf(s.current.(*horizonv1.Record)), nil
	}
	kind, err := p.tx.GetRecordKindAt(ctx, store.GetRecordKindAtParams{ID: id, Seq: p.head})
	if errors.Is(err, store.ErrNoRows) {
		return "", nil
	}
	return kind, err
}

// supersededHasReplacement reports whether a strategy has a replacement
// linked to it by a supersedes relation. Relations register it.
var supersededHasReplacement = func(context.Context, *plan, string) (bool, error) { return false, nil }

// recordsValid judges the final state of every record a ChangeSet changes.
func recordsValid(ctx context.Context, p *plan) error {
	for _, k := range p.order {
		if k.t != recordType {
			continue
		}
		s := p.staged[k]
		if !s.changed() {
			continue
		}
		fail := func(err error) error {
			index, name := s.last()
			return atMutation(err, index, name)
		}
		r := s.current.(*horizonv1.Record)
		for i, area := range r.GetAreaIds() {
			if _, err := p.stage(ctx, areaType, area); err != nil {
				var e *Error
				if errors.As(err, &e) {
					return fail(e.at(fmt.Sprintf("area_ids[%d]", i)))
				}
				return err
			}
		}
		state := stateOf(r)
		switch pl := r.GetPayload().(type) {
		case *horizonv1.Record_Outcome:
			if pl.Outcome.GetMode() == horizonv1.OutcomeMode_OUTCOME_MODE_MAINTAIN && state == "achieved" {
				e := newError(horizonv1.ErrorReason_ERROR_REASON_INVALID_TRANSITION,
					"a maintain outcome describes a condition to keep true, and is never achieved; move it to pursuing, paused, or retired in the same ChangeSet").on(s.ref)
				e.Detail.Allowed = []string{"proposed", "pursuing", "paused", "retired"}
				return fail(e)
			}
			if err := criteriaKeepMeaning(ctx, p, s, pl.Outcome); err != nil {
				return fail(err)
			}
		case *horizonv1.Record_Possibility:
			if state == "adopted" && len(pl.Possibility.GetAdoptionTargetIds()) == 0 {
				return fail(newError(horizonv1.ErrorReason_ERROR_REASON_MISSING_ADOPTION_TARGET, "an adopted possibility names what it was adopted as").on(s.ref))
			}
			for i, target := range pl.Possibility.GetAdoptionTargetIds() {
				kind, err := p.recordKindAt(ctx, target)
				if err != nil {
					return err
				}
				at := fmt.Sprintf("possibility.adoption_target_ids[%d]", i)
				switch kind {
				case "":
					return fail(notFound(ref(recordType, target)).at(at))
				case kindInquiry, kindOutcome, kindStrategy:
				default:
					return fail(invalidField(at, "a possibility is adopted as an inquiry, an outcome, or a strategy, not a %s", kind))
				}
			}
		case *horizonv1.Record_Strategy:
			if state == "superseded" {
				ok, err := supersededHasReplacement(ctx, p, r.GetId())
				if err != nil {
					return err
				}
				if !ok {
					return fail(newError(horizonv1.ErrorReason_ERROR_REASON_MISSING_REPLACEMENT,
						"a superseded strategy needs its replacement linked to it by a supersedes relation").on(s.ref))
				}
			}
		case *horizonv1.Record_Commitment:
			kind, err := p.recordKindAt(ctx, pl.Commitment.GetTargetId())
			if err != nil {
				return err
			}
			switch kind {
			case "":
				return fail(notFound(ref(recordType, pl.Commitment.GetTargetId())).at("commitment.target_id"))
			case kindInquiry, kindPossibility, kindOutcome, kindStrategy:
			default:
				return fail(invalidField("commitment.target_id", "a commitment targets an inquiry, a possibility, an outcome, or a strategy, not a %s", kind))
			}
			if err := p.basisExists(ctx, pl.Commitment.GetAuthorityBasis(), "commitment.authority_basis"); err != nil {
				return fail(err)
			}
			if err := commitmentGuards(ctx, p, s, pl.Commitment, state); err != nil {
				return fail(err)
			}
		}
	}
	return nil
}

// commitmentGuards checks what an active or paused commitment needs.
// Commitments register it.
var commitmentGuards = func(context.Context, *plan, *staged, *horizonv1.Commitment, string) error { return nil }

// criteriaKeepMeaning refuses a criterion ID that an earlier revision of the
// outcome used for a different measure: a different unit or numeric target.
// A changed measure takes a new ID, so evidence against the old one keeps
// its meaning (docs/acceptance.md AC08).
func criteriaKeepMeaning(ctx context.Context, p *plan, s *staged, o *horizonv1.Outcome) error {
	if s.created {
		return nil
	}
	rows, err := p.tx.ListRecordPayloads(ctx, s.ref.GetId())
	if err != nil {
		return err
	}
	earlier := map[string]*horizonv1.Criterion{}
	for _, row := range rows {
		var past horizonv1.Outcome
		if err := loadJSON.Unmarshal(row.Payload, &past); err != nil {
			return err
		}
		for _, c := range past.GetCriteria() {
			earlier[c.GetId()] = c
		}
	}
	for i, c := range o.GetCriteria() {
		if prior, ok := earlier[c.GetId()]; ok && (prior.GetUnit() != c.GetUnit() || !proto.Equal(prior.GetTarget(), c.GetTarget())) {
			return newError(horizonv1.ErrorReason_ERROR_REASON_LOCAL_ID_REUSED,
				"criterion %q measured something else in an earlier revision; give the changed measure a new ID", c.GetId()).
				at(fmt.Sprintf("outcome.criteria[%d].id", i)).on(s.ref)
		}
	}
	return nil
}
