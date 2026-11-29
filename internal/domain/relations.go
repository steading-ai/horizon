package domain

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/store"
)

// Relations (docs/domain-model.md §8) are typed semantic edges with stable
// IDs. Kind and endpoints never change: retracting one keeps it in history,
// and the same link added again is a new relation. Supersession and
// precedence stay acyclic. Structural associations — memberships, targets,
// sources — are fields of their resources, listed here read-only and never
// created as relations.

const relationType = horizonv1.ResourceType_RESOURCE_TYPE_RELATION

type relationKind struct{}

func init() {
	kinds[relationType] = relationKind{}
	operations["create_relation"] = operation{creates: relationType, apply: createRelation}
	operations["update_relation"] = operation{apply: updateRelation}
	operations["remove_relation"] = operation{apply: removeRelation}
	validators = append(validators, relationsValid)
	supersededHasReplacement = hasReplacement
}

// An endpoint is a resource type, or a record of one kind: "record" is a
// record of any kind, and a record kind's name is a record of that kind.
type endpointRule struct {
	sources, targets []string
	// sameKind requires a record source and target of one kind.
	sameKind bool
}

// endpointRules is the endpoint table of docs/domain-model.md §8.
var endpointRules = map[string]endpointRule{
	"relates_to": {sources: []string{"record"}, targets: []string{"record"}},
	"informs":    {sources: []string{"inquiry", "contribution", "assessment", "reference"}, targets: []string{"record"}},
	"inspires":   {sources: []string{"record", "contribution", "reference"}, targets: []string{"inquiry", "possibility", "outcome", "strategy"}},
	"supports":   {sources: []string{"contribution", "assessment", "reference"}, targets: []string{"record", "contribution"}},
	"challenges": {sources: []string{"contribution", "assessment", "reference"}, targets: []string{"record", "contribution"}},
	"advances":   {sources: []string{"outcome", "strategy"}, targets: []string{"outcome"}},
	"supersedes": {sources: []string{"record"}, targets: []string{"record"}, sameKind: true},
	"precedes":   {sources: []string{"outcome"}, targets: []string{"outcome"}},
}

// acyclic are the relation kinds whose graph may not cycle.
var acyclic = []string{"supersedes", "precedes"}

// relationKey is a relation's kind and normalized endpoints, which at most
// one active relation holds.
type relationKey struct {
	kind                 string
	sourceType, sourceID string
	targetType, targetID string
}

func keyOf(r *horizonv1.Relation) relationKey {
	return relationKey{
		kind:       codec.EnumName(r.GetKind()),
		sourceType: typeName(r.GetSource().GetType()), sourceID: r.GetSource().GetId(),
		targetType: typeName(r.GetTarget().GetType()), targetID: r.GetTarget().GetId(),
	}
}

func (relationKind) load(ctx context.Context, p *plan, id string) (proto.Message, int64, bool, error) {
	v, err := p.tx.GetCurrentRelationVersion(ctx, id)
	if errors.Is(err, store.ErrNoRows) {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	r, err := relationFromRow(ctx, p.tx.Queries, v)
	if err != nil {
		return nil, 0, false, err
	}
	for _, s := range r.GetProvenance().GetSources() {
		s.ReferenceRevision = 0
	}
	return r, v.Revision, true, nil
}

func relationFromRow(ctx context.Context, q *store.Queries, v store.RelationVersion) (*horizonv1.Relation, error) {
	kind, _ := codec.Value(horizonv1.RelationKind(0).Descriptor(), v.Kind)
	r := &horizonv1.Relation{
		Id: v.RelationID, Kind: horizonv1.RelationKind(kind.Number()),
		Source: ref(typeOf(v.SourceType), v.SourceID), Target: ref(typeOf(v.TargetType), v.TargetID),
		Rationale: v.Rationale, Removed: v.Removed,
	}
	prov, err := provenanceFromRows(ctx, q, "relation", v.RelationID, v.Revision, v.Provenance)
	if err != nil {
		return nil, err
	}
	r.Provenance = prov
	return r, nil
}

// typeOf is the resource type a stored type name names.
func typeOf(name string) horizonv1.ResourceType {
	v, _ := codec.Value(horizonv1.ResourceType(0).Descriptor(), name)
	return horizonv1.ResourceType(v.Number())
}

func (relationKind) identity(ctx context.Context, p *plan, s *staged) error {
	r := s.current.(*horizonv1.Relation)
	k := keyOf(r)
	return p.tx.InsertRelation(ctx, store.InsertRelationParams{
		ID: r.GetId(), Kind: k.kind, SourceType: k.sourceType, SourceID: k.sourceID, TargetType: k.targetType, TargetID: k.targetID, CreatedSeq: p.seq,
	})
}

func (relationKind) write(ctx context.Context, p *plan, s *staged) error {
	r := s.current.(*horizonv1.Relation)
	if !s.created {
		closed, err := p.tx.CloseRelationVersion(ctx, store.CloseRelationVersionParams{ValidTo: p.seq, RelationID: r.GetId()})
		if err != nil {
			return err
		}
		if closed != 1 {
			return fmt.Errorf("domain: relation %s had %d current versions, not 1", r.GetId(), closed)
		}
	}
	prov, sources, err := provenanceToRows(r.GetProvenance())
	if err != nil {
		return err
	}
	k := keyOf(r)
	revision := s.revision + 1
	if err := p.tx.InsertRelationVersion(ctx, store.InsertRelationVersionParams{
		RelationID: r.GetId(), Revision: revision, ValidFrom: p.seq, Kind: k.kind,
		SourceType: k.sourceType, SourceID: k.sourceID, TargetType: k.targetType, TargetID: k.targetID,
		Rationale: r.GetRationale(), Provenance: prov, Removed: r.GetRemoved(),
	}); err != nil {
		return err
	}
	return p.writeSources(ctx, "relation", r.GetId(), revision, "provenance", sources)
}

func (relationKind) get(ctx context.Context, r *reader, id string, seq, rev int64) (*horizonv1.Resource, error) {
	rel, err := r.relation(ctx, id, seq, rev)
	if err != nil {
		return nil, err
	}
	return &horizonv1.Resource{Resource: &horizonv1.Resource_Relation{Relation: rel}}, nil
}

func (r *reader) relation(ctx context.Context, id string, seq, rev int64) (*horizonv1.Relation, error) {
	var v store.RelationVersion
	var err error
	if rev > 0 {
		v, err = r.q.GetRelationVersion(ctx, store.GetRelationVersionParams{RelationID: id, Revision: rev})
	} else {
		v, err = r.q.GetRelationVersionAt(ctx, store.GetRelationVersionAtParams{RelationID: id, Seq: seq})
	}
	if err != nil {
		return nil, noRows(err, ref(relationType, id))
	}
	return r.relationFromVersion(ctx, v)
}

func (r *reader) relationFromVersion(ctx context.Context, v store.RelationVersion) (*horizonv1.Relation, error) {
	out, err := relationFromRow(ctx, r.q, v)
	if err != nil {
		return nil, err
	}
	ident, err := r.q.GetRelation(ctx, v.RelationID)
	if err != nil {
		return nil, err
	}
	if out.Meta, err = r.meta(ctx, relationType, v.RelationID, ident.CreatedSeq, v.Revision, v.ValidFrom); err != nil {
		return nil, err
	}
	if out.ExternalKeys, err = r.externalKeys(ctx, relationType, v.RelationID); err != nil {
		return nil, err
	}
	return out, nil
}

func (relationKind) revisions(ctx context.Context, r *reader, id string, seq int64) ([]revisionAt, error) {
	rows, err := r.q.ListRelationRevisions(ctx, store.ListRelationRevisionsParams{RelationID: id, Seq: seq})
	if err != nil {
		return nil, err
	}
	out := make([]revisionAt, len(rows))
	for i, row := range rows {
		out[i] = revisionAt{revision: row.Revision, seq: row.ValidFrom}
	}
	return out, nil
}

func (relationKind) links(_ context.Context, _ *reader, res *horizonv1.Resource, _ int64) ([]*horizonv1.Link, error) {
	rel := res.GetRelation()
	var links []*horizonv1.Link
	for _, src := range rel.GetProvenance().GetSources() {
		links = append(links, &horizonv1.Link{
			Kind: &horizonv1.Link_Structural{Structural: horizonv1.StructuralKind_STRUCTURAL_KIND_SOURCE},
			From: ref(relationType, rel.GetId()), To: ref(referenceType, src.GetReferenceId()),
		})
	}
	return links, nil
}

// endpointKind is what an endpoint is, in endpointRules' terms: its type
// name, or a record's kind; empty when it does not exist.
func (p *plan) endpointKind(ctx context.Context, e *horizonv1.ResourceRef) (string, error) {
	t := e.GetType()
	if t == recordType {
		return p.recordKindAt(ctx, e.GetId())
	}
	if _, ok := kinds[t]; !ok {
		return "", nil
	}
	if _, err := p.stage(ctx, t, e.GetId()); err != nil {
		if IsReason(err, horizonv1.ErrorReason_ERROR_REASON_NOT_FOUND) {
			return "", nil
		}
		return "", err
	}
	return typeName(t), nil
}

// allows reports whether an endpoint of kind kind fits one of the allowed
// endpoint names.
func allows(allowed []string, endpointType, kind string) bool {
	for _, a := range allowed {
		if a == kind || endpointType == "record" && a == "record" {
			return true
		}
	}
	return false
}

func createRelation(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.CreateRelationMutation)
	in := m.GetRelation()
	if in == nil {
		return invalidField("relation", "the mutation carries no relation")
	}
	if in.GetRemoved() {
		return invalidField("relation.removed", "a relation is created active; remove it once it exists")
	}
	kind := codec.EnumName(in.GetKind())
	if _, ok := endpointRules[kind]; !ok {
		return invalidField("relation.kind", "name a relation kind: %s", strings.Join(slices.Sorted(mapKeys(endpointRules)), ", "))
	}
	r := &horizonv1.Relation{Kind: in.GetKind(), Rationale: in.GetRationale()}
	if in.GetProvenance() != nil {
		r.Provenance = proto.Clone(in.GetProvenance()).(*horizonv1.Provenance)
	}
	var err error
	if r.Source, err = p.endpoint(in.GetSource(), "relation.source"); err != nil {
		return err
	}
	if r.Target, err = p.endpoint(in.GetTarget(), "relation.target"); err != nil {
		return err
	}
	if proto.Equal(r.Source, r.Target) {
		return newError(horizonv1.ErrorReason_ERROR_REASON_INVALID_ENDPOINT, "a relation cannot link %s %s to itself", typeName(r.Source.GetType()), r.Source.GetId()).at("relation.target")
	}
	// relates_to is symmetric: store its canonical unordered pair, so A
	// relates_to B and B relates_to A are one relation.
	// Errors about its endpoints still name the side the caller wrote.
	swapped := false
	if k := keyOf(r); kind == "relates_to" && (k.targetType < k.sourceType || k.targetType == k.sourceType && k.targetID < k.sourceID) {
		r.Source, r.Target, swapped = r.Target, r.Source, true
	}
	if err := p.resolveSources(r.GetProvenance(), "relation.provenance.sources"); err != nil {
		return err
	}
	if err := p.checkSources(ctx, r.GetProvenance().GetSources(), "relation.provenance.sources"); err != nil {
		return err
	}
	if err := p.checkKeys(ctx, relationType, in.GetExternalKeys(), "relation.external_keys"); err != nil {
		return err
	}
	r.Id = p.newID(relationType, m.GetAlias())
	p.create(relationType, r.GetId(), r, in.GetExternalKeys())
	if swapped {
		if p.swapped == nil {
			p.swapped = map[string]bool{}
		}
		p.swapped[r.GetId()] = true
	}
	return nil
}

// endpoint resolves a relation endpoint named by ID or alias.
func (p *plan) endpoint(e *horizonv1.ResourceRef, path string) (*horizonv1.ResourceRef, error) {
	if e.GetType() == horizonv1.ResourceType_RESOURCE_TYPE_UNSPECIFIED {
		return nil, invalidField(path+".type", "name the endpoint's resource type")
	}
	id, err := p.resolve(e.GetId(), e.GetType(), path+".id")
	if err != nil {
		return nil, err
	}
	return ref(e.GetType(), id), nil
}

func orList(names []string) string {
	shown := make([]string, len(names))
	for i, n := range names {
		if _, isKind := defaultState[n]; isKind {
			shown[i] = "an " + n + " record"
			if !strings.ContainsAny(n[:1], "aeiou") {
				shown[i] = "a " + n + " record"
			}
		} else if n == "record" {
			shown[i] = "a record"
		} else {
			shown[i] = "a " + n
			if strings.ContainsAny(n[:1], "aeiou") {
				shown[i] = "an " + n
			}
		}
	}
	switch len(shown) {
	case 1:
		return shown[0]
	case 2:
		return shown[0] + " or " + shown[1]
	}
	return strings.Join(shown[:len(shown)-1], ", ") + ", or " + shown[len(shown)-1]
}

func mapKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// stageRelation stages the relation id names, by ID or alias.
func (p *plan) stageRelation(ctx context.Context, id, path string) (*staged, *horizonv1.Relation, error) {
	resolved, err := p.resolve(id, relationType, path)
	if err != nil {
		return nil, nil, err
	}
	s, err := p.stage(ctx, relationType, resolved)
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			return nil, nil, e.at(path)
		}
		return nil, nil, err
	}
	return s, s.current.(*horizonv1.Relation), nil
}

func updateRelation(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.UpdateRelationMutation)
	s, r, err := p.stageRelation(ctx, m.GetRelationId(), "relation_id")
	if err != nil {
		return err
	}
	if err := p.expect(s, m.GetExpectedRevision()); err != nil {
		return err
	}
	if r.GetRemoved() {
		return newError(horizonv1.ErrorReason_ERROR_REASON_INVARIANT_VIOLATED, "relation %s was removed and is kept only as history; create the link again to describe it anew", r.GetId()).at("relation_id").on(s.ref)
	}
	update, clear, err := masks(m.GetUpdateMask().GetPaths(), m.GetClearMask().GetPaths(), map[string]bool{"rationale": false, "provenance": false})
	if err != nil {
		return err
	}
	for _, path := range update {
		switch path {
		case "rationale":
			r.Rationale = m.GetPatch().GetRationale()
		case "provenance":
			if m.GetPatch().Provenance == nil {
				return invalidField("patch.provenance", "provenance is in update_mask but the patch leaves it unset; name it in clear_mask to clear it")
			}
			r.Provenance = proto.Clone(m.GetPatch().GetProvenance()).(*horizonv1.Provenance)
		}
	}
	for _, path := range clear {
		switch path {
		case "rationale":
			r.Rationale = ""
		case "provenance":
			r.Provenance = nil
		}
	}
	if err := p.resolveSources(r.GetProvenance(), "patch.provenance.sources"); err != nil {
		return err
	}
	if err := p.checkSources(ctx, r.GetProvenance().GetSources(), "patch.provenance.sources"); err != nil {
		return err
	}
	for _, path := range append(update, clear...) {
		value := r.GetRationale()
		if path == "provenance" {
			raw, _ := proto.MarshalOptions{Deterministic: true}.Marshal(r.GetProvenance())
			value = string(raw)
		}
		if err := p.claim(s, path, value); err != nil {
			return err
		}
	}
	p.touch(s)
	return nil
}

func removeRelation(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.RemoveRelationMutation)
	s, r, err := p.stageRelation(ctx, m.GetRelationId(), "relation_id")
	if err != nil {
		return err
	}
	if err := p.expect(s, m.GetExpectedRevision()); err != nil {
		return err
	}
	if err := p.claim(s, "removed", "true"); err != nil {
		return err
	}
	if !r.GetRemoved() && m.GetReason() != "" {
		s.reason = m.GetReason()
	}
	r.Removed = true
	p.touch(s)
	return nil
}

// finalRelation is a staged relation's state, or nil when the ChangeSet does
// not stage it.
func (p *plan) finalRelation(id string) *horizonv1.Relation {
	if s := p.staged[resKey{relationType, id}]; s != nil {
		return s.current.(*horizonv1.Relation)
	}
	return nil
}

// activeHolder is the relation, other than except, that holds key in the
// final state: staged in this ChangeSet or committed and not removed by it.
func (p *plan) activeHolder(ctx context.Context, key relationKey, except string) (string, error) {
	for _, k := range p.order {
		if k.t != relationType || k.id == except {
			continue
		}
		r := p.staged[k].current.(*horizonv1.Relation)
		if !r.GetRemoved() && keyOf(r) == key {
			return k.id, nil
		}
	}
	id, err := p.tx.FindActiveRelation(ctx, store.FindActiveRelationParams{
		Kind: key.kind, SourceType: key.sourceType, SourceID: key.sourceID, TargetType: key.targetType, TargetID: key.targetID,
	})
	if errors.Is(err, store.ErrNoRows) || id == except {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if final := p.finalRelation(id); final != nil && final.GetRemoved() {
		return "", nil
	}
	return id, nil
}

// relationsValid judges the final state of the relations a ChangeSet
// changes: endpoints that exist and fit the kind, no duplicate of an active
// relation, acyclic supersession and precedence, and no superseded strategy
// left without its replacement.
func relationsValid(ctx context.Context, p *plan) error {
	touched := map[string]bool{}
	for _, k := range p.order {
		if k.t != relationType {
			continue
		}
		s := p.staged[k]
		if !s.changed() {
			continue
		}
		r := s.current.(*horizonv1.Relation)
		if s.created && r.GetRemoved() {
			continue // created and retracted in one ChangeSet: it never held its link
		}
		index, name := s.first()
		fail := func(err error) error { return atMutation(err, index, name) }
		if r.GetRemoved() {
			index, name = s.last()
		}
		kind := codec.EnumName(r.GetKind())
		touched[kind] = true
		if s.created {
			if err := p.checkEndpoints(ctx, r); err != nil {
				return fail(err)
			}
			holder, err := p.activeHolder(ctx, keyOf(r), r.GetId())
			if err != nil {
				return err
			}
			if holder != "" {
				e := newError(horizonv1.ErrorReason_ERROR_REASON_DUPLICATE_RELATION, "relation %s already links these endpoints as %s", holder, kind).on(ref(relationType, holder))
				return fail(e)
			}
		}
		if r.GetRemoved() && kind == "supersedes" && r.GetTarget().GetType() == recordType {
			if err := p.replacementKept(ctx, r.GetTarget().GetId()); err != nil {
				return fail(err)
			}
		}
	}
	for _, kind := range acyclic {
		if touched[kind] {
			if err := p.noRelationCycles(ctx, kind); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkEndpoints refuses a new relation whose endpoints do not exist or do
// not fit its kind, source first. It runs once every mutation is staged, so
// an endpoint may be a record a later mutation creates.
func (p *plan) checkEndpoints(ctx context.Context, r *horizonv1.Relation) error {
	kind := codec.EnumName(r.GetKind())
	rule := endpointRules[kind]
	type side struct {
		end     *horizonv1.ResourceRef
		allowed []string
		path    string
	}
	sides := []side{{r.GetSource(), rule.sources, "relation.source"}, {r.GetTarget(), rule.targets, "relation.target"}}
	if p.swapped[r.GetId()] {
		// Judge the sides as the caller wrote them, source first.
		sides = []side{{r.GetTarget(), rule.targets, "relation.source"}, {r.GetSource(), rule.sources, "relation.target"}}
	}
	var found [2]string
	for i, side := range sides {
		t := typeName(side.end.GetType())
		if t != "record" && !allows(side.allowed, t, t) {
			e := newError(horizonv1.ErrorReason_ERROR_REASON_INVALID_ENDPOINT, "a %s relation's %s is %s, not %s",
				kind, side.path[len("relation."):], orList(side.allowed), orList([]string{t})).at(side.path).on(side.end)
			e.Detail.Allowed = side.allowed
			return e
		}
		k, err := p.endpointKind(ctx, side.end)
		if err != nil {
			return err
		}
		if k == "" {
			return notFound(side.end).at(side.path + ".id")
		}
		if !allows(side.allowed, typeName(side.end.GetType()), k) {
			e := newError(horizonv1.ErrorReason_ERROR_REASON_INVALID_ENDPOINT, "a %s relation's %s is %s, not %s",
				kind, side.path[len("relation."):], orList(side.allowed), orList([]string{k})).at(side.path).on(side.end)
			e.Detail.Allowed = side.allowed
			return e
		}
		found[i] = k
	}
	if rule.sameKind && found[0] != found[1] {
		e := newError(horizonv1.ErrorReason_ERROR_REASON_INVALID_ENDPOINT, "a %s relation connects records of one kind, not a %s and a %s", kind, found[0], found[1]).at("relation.target")
		e.Detail.Allowed = []string{found[0]}
		return e
	}
	return nil
}

// noRelationCycles refuses a final state in which relations of kind form a
// cycle, at the mutation whose edge closed it. The writer lock serializes
// ChangeSets, so the committed edges cannot change while this runs. It reads
// every active edge of the kind, which is proportional to that graph; a
// bounded walk from the new edges' targets would replace it if the graphs
// grow large.
func (p *plan) noRelationCycles(ctx context.Context, kind string) error {
	rows, err := p.tx.ListActiveEdges(ctx, kind)
	if err != nil {
		return err
	}
	next := map[string][]string{}
	edge := map[[2]string]string{}
	for _, row := range rows {
		if final := p.finalRelation(row.RelationID); final != nil && final.GetRemoved() {
			continue
		}
		next[row.SourceID] = append(next[row.SourceID], row.TargetID)
		edge[[2]string{row.SourceID, row.TargetID}] = row.RelationID
	}
	// Add the ChangeSet's new edges in mutation order: the first to close a
	// cycle is the one to blame, since none before it did.
	type added struct {
		s     *staged
		index int
	}
	var adds []added
	for _, k := range p.order {
		s := p.staged[k]
		if k.t != relationType || !s.created {
			continue
		}
		r := s.current.(*horizonv1.Relation)
		if codec.EnumName(r.GetKind()) != kind || r.GetRemoved() {
			continue
		}
		index, _ := s.first()
		adds = append(adds, added{s, index})
	}
	slices.SortFunc(adds, func(a, b added) int { return a.index - b.index })
	for _, a := range adds {
		r := a.s.current.(*horizonv1.Relation)
		from, to := r.GetSource().GetId(), r.GetTarget().GetId()
		if path := pathBetween(next, to, from); path != nil {
			affected := []*horizonv1.ResourceRef{ref(relationType, r.GetId())}
			for i := 0; i+1 < len(path); i++ {
				if id, ok := edge[[2]string{path[i], path[i+1]}]; ok {
					affected = append(affected, ref(relationType, id))
				}
			}
			e := newError(horizonv1.ErrorReason_ERROR_REASON_CYCLE, "%s relations may not cycle, and this one would close a loop through %d records", kind, len(path)).on(ref(relationType, r.GetId()))
			e.Detail.Affected = affected
			index, name := a.s.first()
			return atMutation(e, index, name)
		}
		next[from] = append(next[from], to)
		edge[[2]string{from, to}] = r.GetId()
	}
	return nil
}

// pathBetween is a path of nodes from one node to another along next, or
// nil when there is none.
func pathBetween(next map[string][]string, from, to string) []string {
	prev := map[string]string{from: ""}
	queue := []string{from}
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		if at == to {
			var path []string
			for n := to; n != ""; n = prev[n] {
				path = append([]string{n}, path...)
				if n == from {
					break
				}
			}
			return path
		}
		for _, n := range next[at] {
			if _, seen := prev[n]; !seen {
				prev[n] = at
				queue = append(queue, n)
			}
		}
	}
	return nil
}

// hasReplacement reports whether a record has an active supersedes relation
// into it in the final state.
func hasReplacement(ctx context.Context, p *plan, id string) (bool, error) {
	for _, k := range p.order {
		if k.t != relationType {
			continue
		}
		r := p.staged[k].current.(*horizonv1.Relation)
		if !r.GetRemoved() && r.GetKind() == horizonv1.RelationKind_RELATION_KIND_SUPERSEDES && r.GetTarget().GetId() == id {
			return true, nil
		}
	}
	rows, err := p.tx.ListActiveSupersedersOf(ctx, id)
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		if final := p.finalRelation(row.RelationID); final == nil || !final.GetRemoved() {
			return true, nil
		}
	}
	return false, nil
}

// replacementKept refuses removing the last supersedes relation into a
// strategy that stays superseded.
func (p *plan) replacementKept(ctx context.Context, id string) error {
	s, err := p.stage(ctx, recordType, id)
	if err != nil {
		if IsReason(err, horizonv1.ErrorReason_ERROR_REASON_NOT_FOUND) {
			return nil
		}
		return err
	}
	r := s.current.(*horizonv1.Record)
	if r.GetStrategy() == nil || stateOf(r) != "superseded" {
		return nil
	}
	ok, err := hasReplacement(ctx, p, id)
	if err != nil || ok {
		return err
	}
	return newError(horizonv1.ErrorReason_ERROR_REASON_MISSING_REPLACEMENT,
		"strategy %s is superseded, and this is its last replacement link; return it to proposed in the same ChangeSet, or link another replacement", id).on(ref(recordType, id))
}

// ListRelations lists the semantic relations at an endpoint as of one
// snapshot, oldest first, and its structural links when asked.
func (s *Service) ListRelations(ctx context.Context, req *horizonv1.ListRelationsRequest) (*horizonv1.ListRelationsResponse, error) {
	pg, err := paging(req, req.GetPageSize(), req.GetPageToken(), func() (int64, error) { return s.head(ctx) })
	if err != nil {
		return nil, err
	}
	r, err := s.reader(ctx)
	if err != nil {
		return nil, err
	}
	end := req.GetEndpoint()
	k, ok := kinds[end.GetType()]
	if end.GetId() == "" || !ok {
		return nil, invalidField("endpoint", "name the endpoint by its type and ID")
	}
	resource, err := k.get(ctx, r, end.GetId(), pg.snapshot, 0)
	if err != nil {
		return nil, err
	}
	outgoing := req.GetDirection() != horizonv1.Direction_DIRECTION_INCOMING
	incoming := req.GetDirection() != horizonv1.Direction_DIRECTION_OUTGOING
	params := store.ListEndpointRelationsAtParams{
		Seq: pg.snapshot, Outgoing: outgoing, Incoming: incoming,
		EndpointType: typeName(end.GetType()), EndpointID: end.GetId(), IncludeRemoved: req.GetIncludeRemoved(),
	}
	for i, kind := range req.GetKinds() {
		name := codec.EnumName(kind)
		if _, ok := endpointRules[name]; !ok {
			return nil, invalidField(fmt.Sprintf("kinds[%d]", i), "name a relation kind")
		}
		params.Kinds = append(params.Kinds, name)
	}
	rows, err := r.q.ListEndpointRelationsAt(ctx, params)
	if err != nil {
		return nil, err
	}
	res := &horizonv1.ListRelationsResponse{Snapshot: snapshotOf(pg.snapshot), Relations: []*horizonv1.Relation{}}
	if !req.GetIncludeRemoved() {
		hidden := params
		hidden.IncludeRemoved = true
		all, err := r.q.ListEndpointRelationsAt(ctx, hidden)
		if err != nil {
			return nil, err
		}
		res.RemovedExcluded = len(all) > len(rows)
	}

	var links []*horizonv1.Link
	if req.GetIncludeStructural() && req.GetPageToken() == "" {
		if outgoing {
			out, err := k.links(ctx, r, resource, pg.snapshot)
			if err != nil {
				return nil, err
			}
			links = append(links, out...)
		}
		if incoming {
			for _, in := range incomingLinks {
				got, err := in(ctx, r, end, pg.snapshot)
				if err != nil {
					return nil, err
				}
				links = append(links, got...)
			}
		}
	}
	// The structural links come whole on the first page; the relations
	// page by offset into a list fixed by the snapshot.
	res.Structural = links
	start, stop := pg.window(len(rows))
	for _, row := range rows[start:stop] {
		rel, err := r.relationFromVersion(ctx, row)
		if err != nil {
			return nil, err
		}
		res.Relations = append(res.Relations, rel)
	}
	res.NextPageToken = pg.next(len(rows))
	return res, nil
}

// incomingLinks find the structural links into a resource: each resource
// type that holds a structural field registers one.
var incomingLinks = []func(ctx context.Context, r *reader, to *horizonv1.ResourceRef, seq int64) ([]*horizonv1.Link, error){
	func(ctx context.Context, r *reader, to *horizonv1.ResourceRef, seq int64) ([]*horizonv1.Link, error) {
		if to.GetType() != areaType {
			return nil, nil
		}
		children, err := r.q.ListAreaChildrenAt(ctx, store.ListAreaChildrenAtParams{ParentID: to.GetId(), Seq: seq})
		if err != nil {
			return nil, err
		}
		members, err := r.q.ListAreaMembersAt(ctx, store.ListAreaMembersAtParams{AreaID: to.GetId(), Seq: seq})
		if err != nil {
			return nil, err
		}
		var links []*horizonv1.Link
		for _, c := range children {
			links = append(links, structuralLink(horizonv1.StructuralKind_STRUCTURAL_KIND_AREA_PARENT, ref(areaType, c), to))
		}
		for _, m := range members {
			links = append(links, structuralLink(horizonv1.StructuralKind_STRUCTURAL_KIND_AREA_MEMBERSHIP, ref(recordType, m), to))
		}
		return links, nil
	},
	func(ctx context.Context, r *reader, to *horizonv1.ResourceRef, seq int64) ([]*horizonv1.Link, error) {
		if to.GetType() != recordType {
			return nil, nil
		}
		commitments, err := r.q.ListCommitmentsTargetingAt(ctx, store.ListCommitmentsTargetingAtParams{TargetID: to.GetId(), Seq: seq})
		if err != nil {
			return nil, err
		}
		adopters, err := r.q.ListAdoptersOfAt(ctx, store.ListAdoptersOfAtParams{TargetID: to.GetId(), Seq: seq})
		if err != nil {
			return nil, err
		}
		var links []*horizonv1.Link
		for _, c := range commitments {
			links = append(links, structuralLink(horizonv1.StructuralKind_STRUCTURAL_KIND_COMMITMENT_TARGET, ref(recordType, c), to))
		}
		for _, a := range adopters {
			links = append(links, structuralLink(horizonv1.StructuralKind_STRUCTURAL_KIND_ADOPTION_TARGET, ref(recordType, a), to))
		}
		return links, nil
	},
	func(ctx context.Context, r *reader, to *horizonv1.ResourceRef, seq int64) ([]*horizonv1.Link, error) {
		if to.GetType() != referenceType {
			return nil, nil
		}
		owners, err := r.q.ListSourceOwnersAt(ctx, store.ListSourceOwnersAtParams{RefID: to.GetId(), Seq: seq})
		if err != nil {
			return nil, err
		}
		var links []*horizonv1.Link
		for _, o := range owners {
			links = append(links, structuralLink(horizonv1.StructuralKind_STRUCTURAL_KIND_SOURCE, ref(typeOf(o.OwnerType), o.OwnerID), to))
		}
		return links, nil
	},
}

func structuralLink(kind horizonv1.StructuralKind, from, to *horizonv1.ResourceRef) *horizonv1.Link {
	return &horizonv1.Link{Kind: &horizonv1.Link_Structural{Structural: kind}, From: from, To: to}
}
