package domain

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/store"
)

// Areas (docs/domain-model.md §3): a tree of organizational scopes with
// server-owned sibling order. Moving or renaming one keeps its identity;
// archiving one archives nothing else; no change may form a cycle, which
// the writer lock makes a transactional guarantee
// (docs/adrs/002-one-writer-at-a-time.md).

const areaType = horizonv1.ResourceType_RESOURCE_TYPE_AREA

type areaKind struct{}

func init() {
	kinds[areaType] = areaKind{}
	operations["create_area"] = operation{creates: areaType, apply: createArea}
	operations["update_area"] = operation{apply: updateArea}
	operations["move_area"] = operation{apply: moveArea}
	operations["reorder_area"] = operation{apply: reorderArea}
	operations["archive_area"] = operation{apply: func(ctx context.Context, p *plan, msg proto.Message) error {
		m := msg.(*horizonv1.ArchiveAreaMutation)
		return setAreaArchived(ctx, p, m.GetAreaId(), m.GetExpectedRevision(), true)
	}}
	operations["restore_area"] = operation{apply: func(ctx context.Context, p *plan, msg proto.Message) error {
		m := msg.(*horizonv1.RestoreAreaMutation)
		return setAreaArchived(ctx, p, m.GetAreaId(), m.GetExpectedRevision(), false)
	}}
	validators = append(validators, noAreaCycles)
}

// areaFromRow is an area version as the engine stages it: its content,
// without revision metadata or external keys.
func areaFromRow(v store.AreaVersion) *horizonv1.Area {
	return &horizonv1.Area{Id: v.AreaID, Name: v.Name, Description: v.Description, ParentId: v.ParentID, Rank: v.Rank, Archived: v.Archived}
}

func (areaKind) load(ctx context.Context, p *plan, id string) (proto.Message, int64, bool, error) {
	v, err := p.tx.GetAreaVersionAt(ctx, store.GetAreaVersionAtParams{AreaID: id, Seq: p.head})
	if errors.Is(err, store.ErrNoRows) {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	return areaFromRow(v), v.Revision, true, nil
}

func (areaKind) identity(ctx context.Context, p *plan, s *staged) error {
	return p.tx.InsertArea(ctx, store.InsertAreaParams{ID: s.ref.GetId(), CreatedSeq: p.seq})
}

func (areaKind) write(ctx context.Context, p *plan, s *staged) error {
	a := s.current.(*horizonv1.Area)
	if !s.created {
		closed, err := p.tx.CloseAreaVersion(ctx, store.CloseAreaVersionParams{ValidTo: p.seq, AreaID: a.GetId()})
		if err != nil {
			return err
		}
		if closed != 1 {
			return fmt.Errorf("domain: area %s had %d current versions, not 1", a.GetId(), closed)
		}
	}
	return p.tx.InsertAreaVersion(ctx, store.InsertAreaVersionParams{
		AreaID: a.GetId(), Revision: s.revision + 1, ValidFrom: p.seq, Name: a.GetName(),
		Description: a.GetDescription(), ParentID: a.ParentId, Rank: a.GetRank(), Archived: a.GetArchived(),
	})
}

func (areaKind) get(ctx context.Context, r *reader, id string, seq, rev int64) (*horizonv1.Resource, error) {
	a, err := r.area(ctx, id, seq, rev)
	if err != nil {
		return nil, err
	}
	return &horizonv1.Resource{Resource: &horizonv1.Resource_Area{Area: a}}, nil
}

func (r *reader) area(ctx context.Context, id string, seq, rev int64) (*horizonv1.Area, error) {
	var v store.AreaVersion
	var err error
	if rev > 0 {
		v, err = r.q.GetAreaVersion(ctx, store.GetAreaVersionParams{AreaID: id, Revision: rev})
	} else {
		v, err = r.q.GetAreaVersionAt(ctx, store.GetAreaVersionAtParams{AreaID: id, Seq: seq})
	}
	if err != nil {
		return nil, noRows(err, ref(areaType, id))
	}
	return r.areaFromVersion(ctx, v)
}

func (r *reader) areaFromVersion(ctx context.Context, v store.AreaVersion) (*horizonv1.Area, error) {
	identity, err := r.q.GetArea(ctx, v.AreaID)
	if err != nil {
		return nil, err
	}
	a := areaFromRow(v)
	if a.Meta, err = r.meta(ctx, areaType, v.AreaID, identity.CreatedSeq, v.Revision, v.ValidFrom); err != nil {
		return nil, err
	}
	// External keys are given at creation and never removed, so every
	// revision carries all of them.
	if a.ExternalKeys, err = r.externalKeys(ctx, areaType, v.AreaID, math.MaxInt64); err != nil {
		return nil, err
	}
	return a, nil
}

func (areaKind) revisions(ctx context.Context, r *reader, id string, seq int64) ([]revisionAt, error) {
	rows, err := r.q.ListAreaRevisions(ctx, store.ListAreaRevisionsParams{AreaID: id, Seq: seq})
	if err != nil {
		return nil, err
	}
	out := make([]revisionAt, len(rows))
	for i, row := range rows {
		out[i] = revisionAt{revision: row.Revision, seq: row.ValidFrom}
	}
	return out, nil
}

func (areaKind) links(_ context.Context, _ *reader, res *horizonv1.Resource, _ int64) ([]*horizonv1.Link, error) {
	a := res.GetArea()
	if a.ParentId == nil {
		return nil, nil
	}
	return []*horizonv1.Link{{
		Kind: &horizonv1.Link_Structural{Structural: horizonv1.StructuralKind_STRUCTURAL_KIND_AREA_PARENT},
		From: ref(areaType, a.GetId()), To: ref(areaType, a.GetParentId()),
	}}, nil
}

// loadAreas stages every committed area, untouched, so sibling order and
// cycle checks see the whole tree: the staged changes over the state
// committed before this ChangeSet.
func (p *plan) loadAreas(ctx context.Context) error {
	if p.areasLoaded {
		return nil
	}
	rows, err := p.tx.ListAreaVersionsAt(ctx, p.head)
	if err != nil {
		return err
	}
	for _, v := range rows {
		p.put(areaType, v.AreaID, areaFromRow(v), v.Revision)
	}
	p.areasLoaded = true
	return nil
}

// stageArea stages an area for change, with the whole tree loaded.
func (p *plan) stageArea(ctx context.Context, id, path string) (*staged, error) {
	if err := p.loadAreas(ctx); err != nil {
		return nil, err
	}
	resolved, err := p.resolve(id, areaType, path)
	if err != nil {
		return nil, err
	}
	s, err := p.stage(ctx, areaType, resolved)
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			return nil, e.at(path)
		}
		return nil, err
	}
	return s, nil
}

// parentArea resolves a parent named by ID or alias. An alias may name an
// area a later mutation of the ChangeSet creates; that mutation is the one
// declaring the alias, so the area exists once the ChangeSet applies.
func (p *plan) parentArea(ctx context.Context, id, path string) (*string, error) {
	if a := p.aliases[id]; a != nil {
		resolved, err := p.resolve(id, areaType, path)
		if err != nil {
			return nil, err
		}
		return &resolved, nil
	}
	s, err := p.stageArea(ctx, id, path)
	if err != nil {
		return nil, err
	}
	resolved := s.ref.GetId()
	return &resolved, nil
}

// siblings are the staged areas under parent, in order, leaving out except.
func (p *plan) siblings(parent *string, except string) []*horizonv1.Area {
	var out []*horizonv1.Area
	for k, s := range p.staged {
		if k.t != areaType || k.id == except {
			continue
		}
		a := s.current.(*horizonv1.Area)
		if (a.ParentId == nil) == (parent == nil) && (parent == nil || a.GetParentId() == *parent) {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, compareRank)
	return out
}

func compareRank(a, b *horizonv1.Area) int {
	if c := strings.Compare(a.GetRank(), b.GetRank()); c != 0 {
		return c
	}
	return strings.Compare(a.GetId(), b.GetId())
}

// position is the rank an area takes at pos among parent's children: at
// the end by default, or immediately before or after a current sibling. An
// area already in that place keeps its rank, so a reorder that changes
// nothing makes no revision.
func (p *plan) position(id string, parent *string, pos *horizonv1.SiblingPosition, path string) (string, error) {
	sibs := p.siblings(parent, id)
	current := ""
	if s := p.staged[resKey{areaType, id}]; s != nil {
		a := s.current.(*horizonv1.Area)
		if (a.ParentId == nil) == (parent == nil) && (parent == nil || a.GetParentId() == *parent) {
			current = a.GetRank()
		}
	}
	// keep reports whether the area already sits between ranks lo and hi.
	keep := func(lo, hi string) bool {
		return current != "" && current > lo && (hi == "" || current < hi)
	}
	anchorAt := func(anchorID, field string) (int, error) {
		resolved, err := p.resolve(anchorID, areaType, path+"."+field)
		if err != nil {
			return 0, err
		}
		for i, s := range sibs {
			if s.GetId() == resolved {
				return i, nil
			}
		}
		return 0, newError(horizonv1.ErrorReason_ERROR_REASON_INVALID_ANCHOR,
			"area %s is not a sibling under the chosen parent", resolved).at(path + "." + field).on(ref(areaType, resolved))
	}
	switch at := pos.GetPosition().(type) {
	case *horizonv1.SiblingPosition_BeforeId:
		i, err := anchorAt(at.BeforeId, "before_id")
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
		i, err := anchorAt(at.AfterId, "after_id")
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
	default:
		last := ""
		if len(sibs) > 0 {
			last = sibs[len(sibs)-1].GetRank()
		}
		if keep(last, "") {
			return current, nil
		}
		return rankBetween(last, "")
	}
}

func createArea(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.CreateAreaMutation)
	if strings.TrimSpace(m.GetName()) == "" {
		return invalidField("name", "an area needs a name")
	}
	if err := p.loadAreas(ctx); err != nil {
		return err
	}
	var parent *string
	if m.ParentId != nil {
		var err error
		if parent, err = p.parentArea(ctx, m.GetParentId(), "parent_id"); err != nil {
			return err
		}
	}
	if err := p.checkKeys(ctx, areaType, m.GetExternalKeys(), "external_keys"); err != nil {
		return err
	}
	id := p.newID(areaType, m.GetAlias())
	rank, err := p.position(id, parent, m.GetPosition(), "position")
	if err != nil {
		return err
	}
	s := p.create(areaType, id, &horizonv1.Area{Id: id, Name: m.GetName(), Description: m.GetDescription(), ParentId: parent, Rank: rank}, m.GetExternalKeys())
	// A creation claims what its request supplies, so a later mutation of
	// the same ChangeSet setting it differently conflicts; what it left to
	// a default, a later mutation may still set.
	claims := map[string]string{"name": m.GetName()}
	if m.GetDescription() != "" {
		claims["description"] = m.GetDescription()
	}
	if parent != nil {
		claims["parent"] = *parent
	}
	if m.GetPosition() != nil {
		claims["rank"] = rank
	}
	for aspect, value := range claims {
		if err := p.claim(s, aspect, value); err != nil {
			return err
		}
	}
	return nil
}

func updateArea(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.UpdateAreaMutation)
	s, err := p.stageArea(ctx, m.GetAreaId(), "area_id")
	if err != nil {
		return err
	}
	if err := p.expect(s, m.GetExpectedRevision()); err != nil {
		return err
	}
	update, clear, err := masks(m.GetUpdateMask().GetPaths(), m.GetClearMask().GetPaths(), map[string]bool{"name": true, "description": false})
	if err != nil {
		return err
	}
	a := s.current.(*horizonv1.Area)
	for _, path := range update {
		switch path {
		case "name":
			if strings.TrimSpace(m.GetPatch().GetName()) == "" {
				return invalidField("patch.name", "an area needs a name")
			}
			a.Name = m.GetPatch().GetName()
		case "description":
			a.Description = m.GetPatch().GetDescription()
		}
		if err := p.claim(s, path, fieldValue(a, path)); err != nil {
			return err
		}
	}
	for _, path := range clear {
		a.Description = ""
		if err := p.claim(s, path, ""); err != nil {
			return err
		}
	}
	p.touch(s)
	return nil
}

// masks checks an update's masks against the fields a patch has: each
// path's required flag says whether it may be cleared. It returns both
// masks' paths in order.
func masks(update, clear []string, fields map[string]bool) ([]string, []string, error) {
	seen := map[string]bool{}
	for _, path := range update {
		if _, ok := fields[path]; !ok {
			return nil, nil, invalidMask("update_mask", "%q is not a field this patch can set; it can set %s", path, fieldList(fields))
		}
		seen[path] = true
	}
	for _, path := range clear {
		required, ok := fields[path]
		switch {
		case !ok:
			return nil, nil, invalidMask("clear_mask", "%q is not a field this patch can clear; it can set %s", path, fieldList(fields))
		case required:
			return nil, nil, invalidMask("clear_mask", "%q is required and cannot be cleared", path)
		case seen[path]:
			return nil, nil, invalidMask("clear_mask", "%q is in both update_mask and clear_mask", path)
		}
	}
	if len(update)+len(clear) == 0 {
		return nil, nil, invalidMask("update_mask", "the update names no field to set or clear")
	}
	return update, clear, nil
}

func fieldList(fields map[string]bool) string {
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	slices.Sort(names)
	return strings.Join(names, ", ")
}

func fieldValue(a *horizonv1.Area, path string) string {
	if path == "name" {
		return a.GetName()
	}
	return a.GetDescription()
}

func moveArea(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.MoveAreaMutation)
	s, err := p.stageArea(ctx, m.GetAreaId(), "area_id")
	if err != nil {
		return err
	}
	if err := p.expect(s, m.GetExpectedRevision()); err != nil {
		return err
	}
	var parent *string
	switch d := m.GetDestination().(type) {
	case *horizonv1.MoveAreaMutation_ParentId:
		if parent, err = p.parentArea(ctx, d.ParentId, "parent_id"); err != nil {
			return err
		}
	case *horizonv1.MoveAreaMutation_Root:
	default:
		return invalidField("destination", "a move names a parent_id, or root to make the area a root")
	}
	a := s.current.(*horizonv1.Area)
	rank, err := p.position(a.GetId(), parent, m.GetPosition(), "position")
	if err != nil {
		return err
	}
	parentValue := ""
	if parent != nil {
		parentValue = *parent
	}
	if err := p.claim(s, "parent", parentValue); err != nil {
		return err
	}
	if err := p.claim(s, "rank", rank); err != nil {
		return err
	}
	a.ParentId, a.Rank = parent, rank
	p.touch(s)
	return nil
}

func reorderArea(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.ReorderAreaMutation)
	s, err := p.stageArea(ctx, m.GetAreaId(), "area_id")
	if err != nil {
		return err
	}
	if err := p.expect(s, m.GetExpectedRevision()); err != nil {
		return err
	}
	if m.GetPosition().GetPosition() == nil {
		return invalidField("position", "a reorder names where the area goes: before_id, after_id, or end")
	}
	a := s.current.(*horizonv1.Area)
	rank, err := p.position(a.GetId(), a.ParentId, m.GetPosition(), "position")
	if err != nil {
		return err
	}
	if err := p.claim(s, "rank", rank); err != nil {
		return err
	}
	a.Rank = rank
	p.touch(s)
	return nil
}

func setAreaArchived(ctx context.Context, p *plan, id string, expected int64, archived bool) error {
	s, err := p.stageArea(ctx, id, "area_id")
	if err != nil {
		return err
	}
	if err := p.expect(s, expected); err != nil {
		return err
	}
	if err := p.claim(s, "archived", fmt.Sprint(archived)); err != nil {
		return err
	}
	s.current.(*horizonv1.Area).Archived = archived
	p.touch(s)
	return nil
}

// noAreaCycles refuses a final state in which an area is its own ancestor.
func noAreaCycles(_ context.Context, p *plan) error {
	if !p.areasLoaded {
		return nil
	}
	parents := map[string]string{}
	for k, s := range p.staged {
		if k.t == areaType {
			if a := s.current.(*horizonv1.Area); a.ParentId != nil {
				parents[k.id] = a.GetParentId()
			}
		}
	}
	for _, k := range p.order {
		if k.t != areaType {
			continue
		}
		seen := map[string]bool{k.id: true}
		path := []*horizonv1.ResourceRef{ref(areaType, k.id)}
		for at := parents[k.id]; at != ""; at = parents[at] {
			path = append(path, ref(areaType, at))
			if seen[at] {
				e := newError(horizonv1.ErrorReason_ERROR_REASON_CYCLE, "area %s would be its own ancestor", k.id).on(ref(areaType, k.id))
				e.Detail.Affected = path
				// The mutation that closed the loop is the latest one to
				// touch an area on it, not on the path leading into it.
				start := 0
				for i, r := range path {
					if r.GetId() == at {
						start = i
						break
					}
				}
				index, name := -1, ""
				for _, r := range path[start:] {
					if s := p.staged[resKey{areaType, r.GetId()}]; s != nil && len(s.indexes) > 0 {
						if last, op := s.last(); last > index {
							index, name = last, op
						}
					}
				}
				if index >= 0 {
					return atMutation(e, index, name)
				}
				return e
			}
			seen[at] = true
		}
	}
	return nil
}

// ListAreas lists areas in tree order as of one snapshot: each after its
// parent, siblings by rank. An archived area is left out by default, and
// its active descendants stay listed, marked as under an archived
// ancestor.
func (s *Service) ListAreas(ctx context.Context, req *horizonv1.ListAreasRequest) (*horizonv1.ListAreasResponse, error) {
	pg, err := paging(req, req.GetPageSize(), req.GetPageToken(), func() (int64, error) { return s.head(ctx) })
	if err != nil {
		return nil, err
	}
	r, err := s.reader(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListAreaVersionsAt(ctx, pg.snapshot)
	if err != nil {
		return nil, err
	}
	byParent := map[string][]store.AreaVersion{}
	byID := map[string]store.AreaVersion{}
	for _, v := range rows {
		parent := ""
		if v.ParentID != nil {
			parent = *v.ParentID
		}
		byParent[parent] = append(byParent[parent], v)
		byID[v.AreaID] = v
	}
	for _, list := range byParent {
		slices.SortFunc(list, func(a, b store.AreaVersion) int {
			if c := strings.Compare(a.Rank, b.Rank); c != 0 {
				return c
			}
			return strings.Compare(a.AreaID, b.AreaID)
		})
	}

	type entry struct {
		v                store.AreaVersion
		ancestors        []string
		archivedAncestor bool
	}
	var ordered []entry
	var walk func(parent string, ancestors []string, archived bool)
	walk = func(parent string, ancestors []string, archived bool) {
		for _, v := range byParent[parent] {
			ordered = append(ordered, entry{v: v, ancestors: slices.Clone(ancestors), archivedAncestor: archived})
			walk(v.AreaID, append(ancestors, v.AreaID), archived || v.Archived)
		}
	}
	walk("", nil, false)

	archive := req.GetArchive()
	excluded := false
	var kept []entry
	for _, e := range ordered {
		switch p := req.GetParent().(type) {
		case *horizonv1.ListAreasRequest_ParentId:
			if e.v.ParentID == nil || *e.v.ParentID != p.ParentId {
				continue
			}
		case *horizonv1.ListAreasRequest_Roots:
			if e.v.ParentID != nil {
				continue
			}
		}
		switch archive {
		case horizonv1.ArchiveFilter_ARCHIVE_FILTER_INCLUDE:
		case horizonv1.ArchiveFilter_ARCHIVE_FILTER_ONLY:
			if !e.v.Archived {
				continue
			}
		default:
			if e.v.Archived {
				excluded = true
				continue
			}
		}
		kept = append(kept, e)
	}
	if p, ok := req.GetParent().(*horizonv1.ListAreasRequest_ParentId); ok {
		if _, found := byID[p.ParentId]; !found {
			return nil, notFound(ref(areaType, p.ParentId)).at("parent_id")
		}
	}

	res := &horizonv1.ListAreasResponse{Snapshot: snapshotOf(pg.snapshot), ArchivedExcluded: excluded, NextPageToken: pg.next(len(kept))}
	start, end := pg.window(len(kept))
	for _, e := range kept[start:end] {
		a, err := r.areaFromVersion(ctx, e.v)
		if err != nil {
			return nil, err
		}
		res.Areas = append(res.Areas, &horizonv1.AreaEntry{
			Area: a, Depth: int32(len(e.ancestors)), AncestorIds: e.ancestors, ArchivedAncestor: e.archivedAncestor,
		})
	}
	return res, nil
}
