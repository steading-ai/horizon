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

// Planning placements (docs/domain-model.md §9) arrange outcomes and
// strategies on a roadmap: one placement per subject and scope, global or
// one area, with a server-assigned rank. A roadmap shows each subject by its
// scope's own placement, else the global one, else unscheduled; nothing is
// inherited between areas. An area placement holds only while its subject
// belongs to the area or a descendant. Placements are presentation: they
// change no record, state, date, or investment.

const placementType = horizonv1.ResourceType_RESOURCE_TYPE_PLACEMENT

type placementKind struct{}

func init() {
	kinds[placementType] = placementKind{}
	operations["set_planning_placement"] = operation{creates: placementType, apply: setPlacement}
	operations["remove_planning_placement"] = operation{apply: removePlacement}
	validators = append(validators, placementsValid)
	// A placement's identity names its subject and area, which a record or
	// area created in the same ChangeSet writes first.
	writtenLast[placementType] = true
}

// placementVersion is a stored placement version without its generated
// scope key.
type placementVersion = store.GetPlacementVersionAtRow

func placementFromRow(v placementVersion) *horizonv1.PlanningPlacement {
	p := &horizonv1.PlanningPlacement{Id: v.PlacementID, SubjectId: v.SubjectID, Horizon: v.Horizon, Rank: v.Rank, Pinned: v.Pinned, Removed: v.Removed}
	p.Scope = scopeOf(v.ScopeAreaID)
	return p
}

func scopeOf(area *string) *horizonv1.PlacementScope {
	if area == nil {
		return &horizonv1.PlacementScope{Scope: &horizonv1.PlacementScope_Global{Global: &horizonv1.Unit{}}}
	}
	return &horizonv1.PlacementScope{Scope: &horizonv1.PlacementScope_AreaId{AreaId: *area}}
}

// scopeArea is a placement scope's area, or nil for the global roadmap.
func scopeArea(s *horizonv1.PlacementScope) *string {
	if a, ok := s.GetScope().(*horizonv1.PlacementScope_AreaId); ok {
		return &a.AreaId
	}
	return nil
}

func scopeKey(s *horizonv1.PlacementScope) string {
	if a := scopeArea(s); a != nil {
		return *a
	}
	return ""
}

func (placementKind) load(ctx context.Context, p *plan, id string) (proto.Message, int64, bool, error) {
	v, err := p.tx.GetCurrentPlacementVersion(ctx, id)
	if errors.Is(err, store.ErrNoRows) {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	return placementFromRow(placementVersion(v)), v.Revision, true, nil
}

func (placementKind) identity(ctx context.Context, p *plan, s *staged) error {
	pl := s.current.(*horizonv1.PlanningPlacement)
	return p.tx.InsertPlacement(ctx, store.InsertPlacementParams{ID: pl.GetId(), SubjectID: pl.GetSubjectId(), ScopeAreaID: scopeArea(pl.GetScope()), CreatedSeq: p.seq})
}

func (placementKind) write(ctx context.Context, p *plan, s *staged) error {
	pl := s.current.(*horizonv1.PlanningPlacement)
	if !s.created {
		closed, err := p.tx.ClosePlacementVersion(ctx, store.ClosePlacementVersionParams{ValidTo: p.seq, PlacementID: pl.GetId()})
		if err != nil {
			return err
		}
		if closed != 1 {
			return fmt.Errorf("domain: placement %s had %d current versions, not 1", pl.GetId(), closed)
		}
	}
	return p.tx.InsertPlacementVersion(ctx, store.InsertPlacementVersionParams{
		PlacementID: pl.GetId(), Revision: s.revision + 1, ValidFrom: p.seq, SubjectID: pl.GetSubjectId(),
		ScopeAreaID: scopeArea(pl.GetScope()), Horizon: pl.Horizon, Rank: pl.GetRank(), Pinned: pl.GetPinned(), Removed: pl.GetRemoved(),
	})
}

func (placementKind) get(ctx context.Context, r *reader, id string, seq, rev int64) (*horizonv1.Resource, error) {
	pl, err := r.placement(ctx, id, seq, rev)
	if err != nil {
		return nil, err
	}
	return &horizonv1.Resource{Resource: &horizonv1.Resource_Placement{Placement: pl}}, nil
}

func (r *reader) placement(ctx context.Context, id string, seq, rev int64) (*horizonv1.PlanningPlacement, error) {
	var v placementVersion
	var err error
	if rev > 0 {
		var row store.GetPlacementVersionRow
		row, err = r.q.GetPlacementVersion(ctx, store.GetPlacementVersionParams{PlacementID: id, Revision: rev})
		v = placementVersion(row)
	} else {
		v, err = r.q.GetPlacementVersionAt(ctx, store.GetPlacementVersionAtParams{PlacementID: id, Seq: seq})
	}
	if err != nil {
		return nil, noRows(err, ref(placementType, id))
	}
	return r.placementFromVersion(ctx, v)
}

func (r *reader) placementFromVersion(ctx context.Context, v placementVersion) (*horizonv1.PlanningPlacement, error) {
	pl := placementFromRow(v)
	ident, err := r.q.GetPlacement(ctx, v.PlacementID)
	if err != nil {
		return nil, err
	}
	if pl.Meta, err = r.meta(ctx, placementType, v.PlacementID, ident.CreatedSeq, v.Revision, v.ValidFrom); err != nil {
		return nil, err
	}
	if pl.ExternalKeys, err = r.externalKeys(ctx, placementType, v.PlacementID); err != nil {
		return nil, err
	}
	return pl, nil
}

func (placementKind) revisions(ctx context.Context, r *reader, id string, seq int64) ([]revisionAt, error) {
	rows, err := r.q.ListPlacementRevisions(ctx, store.ListPlacementRevisionsParams{PlacementID: id, Seq: seq})
	if err != nil {
		return nil, err
	}
	out := make([]revisionAt, len(rows))
	for i, row := range rows {
		out[i] = revisionAt{revision: row.Revision, seq: row.ValidFrom}
	}
	return out, nil
}

func (placementKind) links(context.Context, *reader, *horizonv1.Resource, int64) ([]*horizonv1.Link, error) {
	return nil, nil
}

// loadScopePlacements stages the committed active placements of one scope,
// untouched, so ordering sees the scope's whole roadmap.
func (p *plan) loadScopePlacements(ctx context.Context, key string) error {
	if p.scopesLoaded == nil {
		p.scopesLoaded = map[string]bool{}
	}
	if p.scopesLoaded[key] {
		return nil
	}
	rows, err := p.tx.ListScopePlacementsAt(ctx, store.ListScopePlacementsAtParams{ScopeKey: key, Seq: p.head})
	if err != nil {
		return err
	}
	for _, v := range rows {
		p.put(placementType, v.PlacementID, placementFromRow(placementVersion(v)), v.Revision)
	}
	p.scopesLoaded[key] = true
	return nil
}

// scopePlacements are the placements active in scope key in the staged
// state, by rank, but for except.
func (p *plan) scopePlacements(key, except string) []*horizonv1.PlanningPlacement {
	var out []*horizonv1.PlanningPlacement
	for k, s := range p.staged {
		if k.t != placementType || k.id == except {
			continue
		}
		pl := s.current.(*horizonv1.PlanningPlacement)
		if !pl.GetRemoved() && scopeKey(pl.GetScope()) == key {
			out = append(out, pl)
		}
	}
	slices.SortFunc(out, func(a, b *horizonv1.PlanningPlacement) int {
		if c := strings.Compare(a.GetRank(), b.GetRank()); c != 0 {
			return c
		}
		return strings.Compare(a.GetId(), b.GetId())
	})
	return out
}

// placementRank is the rank a placement takes at pos in its scope: at the
// end by default, or just before or after another current placement there.
// One already in that place keeps its rank.
func (p *plan) placementRank(pl *horizonv1.PlanningPlacement, pos *horizonv1.SiblingPosition, path string) (string, error) {
	sibs := p.scopePlacements(scopeKey(pl.GetScope()), pl.GetId())
	current := pl.GetRank()
	keep := func(lo, hi string) bool {
		return current != "" && current > lo && (hi == "" || current < hi)
	}
	anchor := func(id, field string) (int, error) {
		resolved, err := p.resolve(id, placementType, path+"."+field)
		if err != nil {
			return 0, err
		}
		for i, s := range sibs {
			if s.GetId() == resolved {
				return i, nil
			}
		}
		return 0, newError(horizonv1.ErrorReason_ERROR_REASON_INVALID_ANCHOR,
			"placement %s is not a current placement in the same scope", resolved).at(path + "." + field)
	}
	switch at := pos.GetPosition().(type) {
	case *horizonv1.SiblingPosition_BeforeId:
		i, err := anchor(at.BeforeId, "before_id")
		if err != nil {
			return "", err
		}
		prev := ""
		if i > 0 {
			prev = sibs[i-1].GetRank()
		}
		if keep(prev, sibs[i].GetRank()) {
			return current, nil
		}
		return rankBetween(prev, sibs[i].GetRank())
	case *horizonv1.SiblingPosition_AfterId:
		i, err := anchor(at.AfterId, "after_id")
		if err != nil {
			return "", err
		}
		next := ""
		if i+1 < len(sibs) {
			next = sibs[i+1].GetRank()
		}
		if keep(sibs[i].GetRank(), next) {
			return current, nil
		}
		return rankBetween(sibs[i].GetRank(), next)
	}
	last := ""
	if len(sibs) > 0 {
		last = sibs[len(sibs)-1].GetRank()
	}
	if pos == nil && current != "" || keep(last, "") {
		return current, nil
	}
	return rankBetween(last, "")
}

func setPlacement(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.SetPlanningPlacementMutation)
	subject, err := p.resolve(m.GetSubjectId(), recordType, "subject_id")
	if err != nil {
		return err
	}
	scope := &horizonv1.PlacementScope{}
	switch sc := m.GetScope().GetScope().(type) {
	case *horizonv1.PlacementScope_Global:
		scope.Scope = &horizonv1.PlacementScope_Global{Global: &horizonv1.Unit{}}
	case *horizonv1.PlacementScope_AreaId:
		area, err := p.resolve(sc.AreaId, areaType, "scope.area_id")
		if err != nil {
			return err
		}
		scope.Scope = &horizonv1.PlacementScope_AreaId{AreaId: area}
	default:
		return invalidField("scope", "place the subject on the global roadmap or an area's")
	}
	if m.Horizon != nil && strings.TrimSpace(m.GetHorizon()) == "" {
		return invalidField("horizon", "a horizon label is not blank; omit it to leave the subject unscheduled")
	}
	key := scopeKey(scope)
	if err := p.loadScopePlacements(ctx, key); err != nil {
		return err
	}
	var existing *staged
	for _, pl := range p.scopePlacements(key, "") {
		if pl.GetSubjectId() == subject {
			existing = p.staged[resKey{placementType, pl.GetId()}]
		}
	}

	var s *staged
	switch pre := m.GetPrecondition().(type) {
	case *horizonv1.SetPlanningPlacementMutation_CreateIfAbsent:
		if existing != nil {
			return newError(horizonv1.ErrorReason_ERROR_REASON_DUPLICATE_PLACEMENT,
				"subject %s already has placement %s on this roadmap; edit it under its revision", subject, existing.ref.GetId()).at("create_if_absent").on(existing.ref)
		}
		if err := p.checkKeys(ctx, placementType, m.GetExternalKeys(), "external_keys"); err != nil {
			return err
		}
		pl := &horizonv1.PlanningPlacement{SubjectId: subject, Scope: scope}
		pl.Id = p.newID(placementType, m.GetAlias())
		s = p.create(placementType, pl.GetId(), pl, m.GetExternalKeys())
	case *horizonv1.SetPlanningPlacementMutation_ExpectedRevision:
		if existing == nil {
			return newError(horizonv1.ErrorReason_ERROR_REASON_NOT_FOUND,
				"subject %s has no placement on this roadmap; create one with create_if_absent", subject).at("expected_revision")
		}
		if m.GetAlias() != "" {
			return invalidField("alias", "an alias names a placement this mutation creates; this one edits %s", existing.ref.GetId())
		}
		if err := p.expect(existing, pre.ExpectedRevision); err != nil {
			return err
		}
		s = existing
	default:
		return invalidField("precondition", "give the placement's expected_revision, or create_if_absent")
	}

	pl := s.current.(*horizonv1.PlanningPlacement)
	rank, err := p.placementRank(pl, m.GetPosition(), "position")
	if err != nil {
		return err
	}
	pl.Horizon, pl.Pinned, pl.Rank = m.Horizon, m.GetPinned(), rank
	horizon := ""
	if pl.Horizon != nil {
		horizon = "label:" + pl.GetHorizon()
	}
	for aspect, value := range map[string]string{"horizon": horizon, "pinned": fmt.Sprint(pl.GetPinned()), "rank": rank} {
		if err := p.claim(s, aspect, value); err != nil {
			return err
		}
	}
	p.touch(s)
	return nil
}

func removePlacement(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.RemovePlanningPlacementMutation)
	id, err := p.resolve(m.GetPlacementId(), placementType, "placement_id")
	if err != nil {
		return err
	}
	s, err := p.stage(ctx, placementType, id)
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			return e.at("placement_id")
		}
		return err
	}
	if err := p.expect(s, m.GetExpectedRevision()); err != nil {
		return err
	}
	if err := p.claim(s, "removed", "true"); err != nil {
		return err
	}
	s.current.(*horizonv1.PlanningPlacement).Removed = true
	p.touch(s)
	return nil
}

// placementsValid judges the final state's placements: a staged placement
// places an outcome or strategy in an area that exists, and every active
// area placement whose subject's memberships, or whose area's place in the
// tree, the ChangeSet changes still has its subject in that area or a
// descendant. Invalid ones are named together, at the latest mutation that
// made them so.
func placementsValid(ctx context.Context, p *plan) error {
	moved, membership := false, map[string]bool{}
	var movers []*staged
	var written []*staged
	for _, k := range p.order {
		s := p.staged[k]
		if !s.changed() {
			continue
		}
		switch r := s.current.(type) {
		case *horizonv1.PlanningPlacement:
			written = append(written, s)
		case *horizonv1.Record:
			var before []string
			if s.initial != nil {
				before = s.initial.(*horizonv1.Record).GetAreaIds()
			}
			if !slices.Equal(before, r.GetAreaIds()) {
				membership[r.GetId()] = true
			}
		case *horizonv1.Area:
			if s.initial != nil && s.initial.(*horizonv1.Area).GetParentId() != r.GetParentId() {
				moved = true
				movers = append(movers, s)
			}
		}
	}
	if len(written) == 0 && len(membership) == 0 && !moved {
		return nil
	}

	for _, s := range written {
		pl := s.current.(*horizonv1.PlanningPlacement)
		if pl.GetRemoved() {
			continue
		}
		index, name := s.last()
		kind, err := p.recordKindAt(ctx, pl.GetSubjectId())
		if err != nil {
			return err
		}
		switch kind {
		case "":
			return atMutation(notFound(ref(recordType, pl.GetSubjectId())).at("subject_id"), index, name)
		case kindOutcome, kindStrategy:
		default:
			return atMutation(invalidField("subject_id", "a roadmap places outcomes and strategies, not a %s", kind), index, name)
		}
		if area := scopeArea(pl.GetScope()); area != nil {
			if _, err := p.stage(ctx, areaType, *area); err != nil {
				var e *Error
				if errors.As(err, &e) {
					return atMutation(e.at("scope.area_id"), index, name)
				}
				return err
			}
		}
	}

	// The candidates: the staged placements, and, for what moved or
	// changed membership, the committed area placements it may strand.
	candidates := map[string]*horizonv1.PlanningPlacement{}
	for _, s := range written {
		candidates[s.ref.GetId()] = s.current.(*horizonv1.PlanningPlacement)
	}
	if moved || len(membership) > 0 {
		rows, err := p.tx.ListActiveAreaPlacements(ctx)
		if err != nil {
			return err
		}
		for _, v := range rows {
			if !moved && !membership[v.SubjectID] {
				continue
			}
			if _, ok := candidates[v.PlacementID]; ok {
				continue
			}
			if s := p.staged[resKey{placementType, v.PlacementID}]; s != nil {
				candidates[v.PlacementID] = s.current.(*horizonv1.PlanningPlacement)
			} else {
				candidates[v.PlacementID] = placementFromRow(placementVersion(v))
			}
		}
	}
	if err := p.loadAreas(ctx); err != nil {
		return err
	}
	parent := func(id string) string {
		if s := p.staged[resKey{areaType, id}]; s != nil {
			return s.current.(*horizonv1.Area).GetParentId()
		}
		return ""
	}
	within := func(area, scope string) bool {
		for at, steps := area, 0; at != "" && steps < 1<<16; at, steps = parent(at), steps+1 {
			if at == scope {
				return true
			}
		}
		return false
	}

	var invalid []*horizonv1.ResourceRef
	index, name := -1, ""
	blame := func(s *staged) {
		if s != nil && len(s.indexes) > 0 {
			if i, n := s.last(); i > index {
				index, name = i, n
			}
		}
	}
	ids := make([]string, 0, len(candidates))
	for id := range candidates {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		pl := candidates[id]
		area := scopeArea(pl.GetScope())
		if pl.GetRemoved() || area == nil {
			continue
		}
		subject, err := p.stage(ctx, recordType, pl.GetSubjectId())
		if err != nil {
			return err
		}
		ok := false
		for _, a := range subject.current.(*horizonv1.Record).GetAreaIds() {
			if within(a, *area) {
				ok = true
			}
		}
		if ok {
			continue
		}
		// The mutations that stranded it: the placement's own, its
		// subject's membership change, and the area moves.
		invalid = append(invalid, ref(placementType, id))
		blame(p.staged[resKey{placementType, id}])
		if membership[pl.GetSubjectId()] || subject.created {
			blame(subject)
		}
		for _, m := range movers {
			blame(m)
		}
	}
	if len(invalid) == 0 {
		return nil
	}
	names := make([]string, len(invalid))
	for i, r := range invalid {
		names[i] = r.GetId()
	}
	e := newError(horizonv1.ErrorReason_ERROR_REASON_INVALID_PLACEMENT,
		"area placements %s would place subjects outside their areas; remove or rehome them in the same ChangeSet", strings.Join(names, ", "))
	e.Detail.Affected = invalid
	if index >= 0 {
		return atMutation(e, index, name)
	}
	return e
}

// roadmapEntry is a subject with its effective placement, for ordering.
type roadmapEntry struct {
	entry      *horizonv1.RoadmapEntry
	createdSeq int64
}

// GetRoadmap projects a scope's outcomes and strategies with their
// effective placements, as of one snapshot: the scope's own placement, else
// the global one, else unscheduled. Entries come pinned first; within that,
// the scope's own placements by rank, then global fallbacks by rank; then
// unscheduled subjects, oldest first.
func (s *Service) GetRoadmap(ctx context.Context, req *horizonv1.GetRoadmapRequest) (*horizonv1.GetRoadmapResponse, error) {
	pg, err := paging(req, req.GetPageSize(), req.GetPageToken(), func() (int64, error) { return s.head(ctx) })
	if err != nil {
		return nil, err
	}
	r, err := s.reader(ctx)
	if err != nil {
		return nil, err
	}
	params := store.ListRecordKeysParams{Seq: pg.snapshot, Sort: "created", PageLimit: int64(MaxPageSize)}
	key := ""
	switch sc := req.GetScope().GetScope().(type) {
	case *horizonv1.Scope_Unassigned:
		return nil, invalidField("scope.unassigned", "a roadmap is global or an area's; unassigned records have no roadmap of their own")
	case *horizonv1.Scope_Area:
		key = sc.Area.GetAreaId()
		if params.AreaIds, err = r.areaScope(ctx, key, sc.Area.GetIncludeDescendants(), pg.snapshot); err != nil {
			return nil, err
		}
	}
	params.Kinds = []string{kindOutcome, kindStrategy}
	if len(req.GetKinds()) > 0 {
		params.Kinds = nil
		for i, k := range req.GetKinds() {
			name := codec.EnumName(k)
			if name != kindOutcome && name != kindStrategy {
				return nil, invalidField(fmt.Sprintf("kinds[%d]", i), "a roadmap holds outcomes and strategies")
			}
			params.Kinds = append(params.Kinds, name)
		}
	}
	switch req.GetArchive() {
	case horizonv1.ArchiveFilter_ARCHIVE_FILTER_INCLUDE:
	case horizonv1.ArchiveFilter_ARCHIVE_FILTER_ONLY:
		params.Archived = new(true)
	default:
		params.Archived = new(false)
	}

	exact, err := scopePlacementsAt(ctx, r, key, pg.snapshot)
	if err != nil {
		return nil, err
	}
	fallback := exact
	if key != "" {
		if fallback, err = scopePlacementsAt(ctx, r, "", pg.snapshot); err != nil {
			return nil, err
		}
	}

	var entries []roadmapEntry
	for {
		keys, err := r.q.ListRecordKeys(ctx, params)
		if err != nil {
			return nil, err
		}
		for _, k := range keys {
			e := &horizonv1.RoadmapEntry{Source: horizonv1.PlacementSource_PLACEMENT_SOURCE_UNSCHEDULED}
			if pl := exact[k.RecordID]; pl != nil {
				e.Placement, e.Source = pl, horizonv1.PlacementSource_PLACEMENT_SOURCE_EXACT
			} else if pl := fallback[k.RecordID]; pl != nil {
				e.Placement, e.Source = pl, horizonv1.PlacementSource_PLACEMENT_SOURCE_GLOBAL_FALLBACK
			}
			e.Subject = &horizonv1.Record{Id: k.RecordID}
			entries = append(entries, roadmapEntry{entry: e, createdSeq: k.CreatedSeq})
		}
		if len(keys) < int(params.PageLimit) {
			break
		}
		last := keys[len(keys)-1]
		params.AfterID, params.AfterSeq = &last.RecordID, &last.CreatedSeq
	}
	group := func(e *horizonv1.RoadmapEntry) int {
		switch {
		case e.GetSource() == horizonv1.PlacementSource_PLACEMENT_SOURCE_UNSCHEDULED:
			return 4
		case e.GetPlacement().GetPinned() && e.GetSource() == horizonv1.PlacementSource_PLACEMENT_SOURCE_EXACT:
			return 0
		case e.GetPlacement().GetPinned():
			return 1
		case e.GetSource() == horizonv1.PlacementSource_PLACEMENT_SOURCE_EXACT:
			return 2
		}
		return 3
	}
	slices.SortStableFunc(entries, func(a, b roadmapEntry) int {
		if c := group(a.entry) - group(b.entry); c != 0 {
			return c
		}
		if c := strings.Compare(a.entry.GetPlacement().GetRank(), b.entry.GetPlacement().GetRank()); c != 0 {
			return c
		}
		if a.createdSeq != b.createdSeq {
			return int(a.createdSeq - b.createdSeq)
		}
		return strings.Compare(a.entry.GetSubject().GetId(), b.entry.GetSubject().GetId())
	})

	res := &horizonv1.GetRoadmapResponse{Snapshot: snapshotOf(pg.snapshot), Entries: []*horizonv1.RoadmapEntry{}}
	start, stop := pg.window(len(entries))
	var ids []string
	for _, e := range entries[start:stop] {
		subject, err := r.record(ctx, e.entry.GetSubject().GetId(), pg.snapshot, 0)
		if err != nil {
			return nil, err
		}
		e.entry.Subject = subject
		// Only the page's placements are read in full.
		if pl := e.entry.GetPlacement(); pl != nil {
			if e.entry.Placement, err = r.placement(ctx, pl.GetId(), pg.snapshot, 0); err != nil {
				return nil, err
			}
		}
		res.Entries = append(res.Entries, e.entry)
		ids = append(ids, subject.GetId())
	}
	if len(ids) > 0 {
		links, err := r.q.ListSequencingAt(ctx, store.ListSequencingAtParams{Ids: ids, Seq: pg.snapshot})
		if err != nil {
			return nil, err
		}
		for _, l := range links {
			kind, ok := codec.Value(horizonv1.RelationKind(0).Descriptor(), l.Kind)
			if !ok {
				return nil, fmt.Errorf("domain: relation %s has unknown kind %q", l.RelationID, l.Kind)
			}
			res.Sequencing = append(res.Sequencing, &horizonv1.Link{
				Kind: &horizonv1.Link_Relation{Relation: horizonv1.RelationKind(kind.Number())},
				From: ref(recordType, l.SourceID), To: ref(recordType, l.TargetID), RelationId: l.RelationID,
			})
		}
	}
	res.NextPageToken = pg.next(len(entries))
	return res, nil
}

// scopePlacementsAt are the active placements of a scope as of seq, by
// subject, as stored: enough to order them.
func scopePlacementsAt(ctx context.Context, r *reader, key string, seq int64) (map[string]*horizonv1.PlanningPlacement, error) {
	rows, err := r.q.ListScopePlacementsAt(ctx, store.ListScopePlacementsAtParams{ScopeKey: key, Seq: seq})
	if err != nil {
		return nil, err
	}
	out := map[string]*horizonv1.PlanningPlacement{}
	for _, v := range rows {
		out[v.SubjectID] = placementFromRow(placementVersion(v))
	}
	return out, nil
}
