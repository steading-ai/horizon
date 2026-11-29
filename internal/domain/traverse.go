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

// Traverse walks the graph breadth-first from start resources, as of one
// snapshot, along semantic relations and, when asked, structural links. It
// visits each resource once, so a graph with cycles ends; it returns every
// followed link between the resources it reached, stops at its depth, node,
// and link limits, and says which it reached, how many neighbors it left
// out, and which reached resources it did not expand, so a caller can
// continue from them. It never presents a bounded walk as the whole graph
// (docs/api.md §3). Start resources are returned whatever the boundary.
func (s *Service) Traverse(ctx context.Context, req *horizonv1.TraverseRequest) (*horizonv1.TraverseResponse, error) {
	depth, nodes, links, err := traverseBounds(req)
	if err != nil {
		return nil, err
	}
	switch n := len(req.GetStart()); {
	case n == 0:
		return nil, invalidField("start", "start from at least one resource")
	case n > MaxTraverseNodes:
		return nil, limitExceeded("max_traverse_nodes", MaxTraverseNodes, "%d start resources are more than a traversal returns, %d", n, MaxTraverseNodes).at("start")
	}
	r, err := s.reader(ctx)
	if err != nil {
		return nil, err
	}
	head, err := s.head(ctx)
	if err != nil {
		return nil, err
	}
	seq := head
	if req.Snapshot != nil {
		if seq = req.GetSnapshot(); seq < 0 || seq > head {
			return nil, invalidField("snapshot", "snapshot %d is not a committed watermark; the head is %d", seq, head)
		}
	}
	w := &walker{r: r, seq: seq, req: req, outgoing: req.GetDirection() != horizonv1.Direction_DIRECTION_INCOMING,
		incoming: req.GetDirection() != horizonv1.Direction_DIRECTION_OUTGOING, cache: map[string]*horizonv1.Resource{}}
	for i, k := range req.GetRelationKinds() {
		name := codec.EnumName(k)
		if _, ok := endpointRules[name]; !ok {
			return nil, invalidField(fmt.Sprintf("relation_kinds[%d]", i), "name a relation kind")
		}
		w.relations = append(w.relations, name)
	}
	for i, k := range req.GetStructuralKinds() {
		if k == horizonv1.StructuralKind_STRUCTURAL_KIND_UNSPECIFIED {
			return nil, invalidField(fmt.Sprintf("structural_kinds[%d]", i), "name a structural link kind")
		}
	}
	if b := req.GetAreaBoundary(); b.GetScope() != nil {
		if _, global := b.GetScope().(*horizonv1.Scope_Global); !global {
			areas, unassigned, err := r.scopeAreas(ctx, b, seq)
			if err != nil {
				return nil, err
			}
			w.boundary = &boundary{areas: areas, unassigned: unassigned}
		}
	}

	res := &horizonv1.TraverseResponse{Snapshot: snapshotOf(seq), Truncation: &horizonv1.Truncation{}, Nodes: []*horizonv1.TraversalNode{}, Links: []*horizonv1.Link{}}
	t := res.Truncation
	reached := func(limit string) {
		t.Truncated = true
		if !slices.Contains(t.LimitsReached, limit) {
			t.LimitsReached = append(t.LimitsReached, limit)
		}
	}
	// Each neighbor left out counts once, however many links reach it, and
	// each resource to continue from is named once.
	excluded, outside, frontier := map[string]bool{}, map[string]bool{}, map[string]bool{}
	exclude := func(r *horizonv1.ResourceRef) {
		if k := refKey(r); !excluded[k] {
			excluded[k] = true
			t.ExcludedNeighbors++
		}
	}
	continueFrom := func(r *horizonv1.ResourceRef) {
		t.Truncated = true
		if k := refKey(r); !frontier[k] {
			frontier[k] = true
			t.Frontier = append(t.Frontier, r)
		}
	}
	visited := map[string]bool{}
	seenLink := map[string]bool{}
	var level []*horizonv1.ResourceRef
	for i, start := range req.GetStart() {
		node, err := w.node(ctx, start)
		if err != nil {
			var e *Error
			if errors.As(err, &e) {
				return nil, e.at(fmt.Sprintf("start[%d]", i))
			}
			return nil, err
		}
		if visited[refKey(start)] {
			continue
		}
		if len(res.Nodes) == nodes {
			reached("max_nodes")
			exclude(start)
			continueFrom(start)
			continue
		}
		visited[refKey(start)] = true
		res.Nodes = append(res.Nodes, &horizonv1.TraversalNode{Resource: node, Depth: 0})
		level = append(level, start)
	}

	for d := 0; len(level) > 0; d++ {
		var next []*horizonv1.ResourceRef
		for li, at := range level {
			out, err := w.neighbors(ctx, at)
			if err != nil {
				return nil, err
			}
			for _, l := range out {
				key := linkKey(l)
				if seenLink[key] {
					continue
				}
				to := other(l, at)
				toKey := refKey(to)
				known := visited[toKey]
				if !known {
					if w.boundary != nil {
						inside, err := w.inside(ctx, to)
						if err != nil {
							return nil, err
						}
						if !inside {
							t.Truncated = true
							if !outside[toKey] {
								outside[toKey] = true
								t.BoundaryExcluded++
							}
							continue
						}
					}
					// From the deepest level, links to resources not yet
					// reached are left out, and the walk continues there;
					// its links among reached resources are still returned.
					if d == depth {
						reached("max_depth")
						exclude(to)
						continueFrom(at)
						continue
					}
					if len(res.Nodes) == nodes {
						reached("max_nodes")
						exclude(to)
						continueFrom(at)
						continue
					}
				}
				if len(res.Links) == links {
					reached("max_links")
					if !known {
						exclude(to)
					}
					continueFrom(at)
					for _, rest := range level[li+1:] {
						continueFrom(rest)
					}
					for _, n := range next {
						continueFrom(n)
					}
					return res, nil
				}
				if !known {
					node, err := w.node(ctx, to)
					if err != nil {
						return nil, err
					}
					visited[toKey] = true
					res.Nodes = append(res.Nodes, &horizonv1.TraversalNode{Resource: node, Depth: int32(d + 1)})
					next = append(next, to)
				}
				seenLink[key] = true
				res.Links = append(res.Links, l)
			}
		}
		level = next
	}
	return res, nil
}

func traverseBounds(req *horizonv1.TraverseRequest) (depth, nodes, links int, err error) {
	bound := func(v int32, def, limit int, field, name string) (int, error) {
		switch {
		case v < 0:
			return 0, invalidField(field, "%s %d is negative", field, v)
		case v == 0:
			return def, nil
		case int(v) > limit:
			return 0, limitExceeded(name, int64(limit), "%s %d is above the most a traversal allows, %d", field, v, limit).at(field)
		}
		return int(v), nil
	}
	if depth, err = bound(req.GetMaxDepth(), DefaultTraverseDepth, MaxTraverseDepth, "max_depth", "max_traverse_depth"); err != nil {
		return
	}
	if nodes, err = bound(req.GetMaxNodes(), MaxTraverseNodes, MaxTraverseNodes, "max_nodes", "max_traverse_nodes"); err != nil {
		return
	}
	links, err = bound(req.GetMaxLinks(), MaxTraverseLinks, MaxTraverseLinks, "max_links", "max_traverse_links")
	return
}

// walker reads the graph for one traversal.
type walker struct {
	r                  *reader
	seq                int64
	req                *horizonv1.TraverseRequest
	outgoing, incoming bool
	relations          []string
	boundary           *boundary
	// cache holds the resources read, whole, by reference.
	cache map[string]*horizonv1.Resource
}

// boundary is an area boundary: the areas whose records a walk may enter,
// or the records in no area.
type boundary struct {
	areas      []string
	unassigned bool
}

// read is a resource as of the walk's snapshot, read once.
func (w *walker) read(ctx context.Context, at *horizonv1.ResourceRef) (*horizonv1.Resource, error) {
	if res := w.cache[refKey(at)]; res != nil {
		return res, nil
	}
	k, err := kindOf(at)
	if err != nil {
		return nil, err
	}
	res, err := k.get(ctx, w.r, at.GetId(), w.seq, 0)
	if err != nil {
		return nil, err
	}
	w.cache[refKey(at)] = res
	return res, nil
}

// node is a reached resource as a traversal returns it: a record in
// summary, anything else whole.
func (w *walker) node(ctx context.Context, at *horizonv1.ResourceRef) (*horizonv1.Resource, error) {
	res, err := w.read(ctx, at)
	if err != nil {
		return nil, err
	}
	res = proto.Clone(res).(*horizonv1.Resource)
	if rec := res.GetRecord(); rec != nil {
		summarize(rec)
	}
	return res, nil
}

// neighbors are the links a walk may follow from at, in a stable order:
// semantic relations oldest first, then structural links.
func (w *walker) neighbors(ctx context.Context, at *horizonv1.ResourceRef) ([]*horizonv1.Link, error) {
	followAll := len(w.req.GetRelationKinds()) == 0 && len(w.req.GetStructuralKinds()) == 0
	var out []*horizonv1.Link
	if followAll || len(w.relations) > 0 {
		rows, err := w.r.q.ListEndpointRelationsAt(ctx, store.ListEndpointRelationsAtParams{
			Seq: w.seq, Outgoing: w.outgoing, Incoming: w.incoming, EndpointType: typeName(at.GetType()), EndpointID: at.GetId(),
			Kinds: w.relations, IncludeRemoved: w.req.GetIncludeRemoved(),
		})
		if err != nil {
			return nil, err
		}
		for _, v := range rows {
			kind, ok := codec.Value(horizonv1.RelationKind(0).Descriptor(), v.Kind)
			if !ok {
				return nil, fmt.Errorf("domain: relation %s has unknown kind %q", v.RelationID, v.Kind)
			}
			out = append(out, &horizonv1.Link{
				Kind: &horizonv1.Link_Relation{Relation: horizonv1.RelationKind(kind.Number())},
				From: ref(typeOf(v.SourceType), v.SourceID), To: ref(typeOf(v.TargetType), v.TargetID), RelationId: v.RelationID,
			})
		}
	}
	if len(w.req.GetStructuralKinds()) > 0 {
		var structural []*horizonv1.Link
		if w.outgoing {
			k, err := kindOf(at)
			if err != nil {
				return nil, err
			}
			res, err := w.read(ctx, at)
			if err != nil {
				return nil, err
			}
			got, err := k.links(ctx, w.r, res, w.seq)
			if err != nil {
				return nil, err
			}
			structural = append(structural, got...)
		}
		if w.incoming {
			for _, in := range incomingLinks {
				got, err := in(ctx, w.r, at, w.seq)
				if err != nil {
					return nil, err
				}
				structural = append(structural, got...)
			}
		}
		structural = slices.DeleteFunc(structural, func(l *horizonv1.Link) bool {
			return !slices.Contains(w.req.GetStructuralKinds(), l.GetStructural())
		})
		slices.SortStableFunc(structural, func(a, b *horizonv1.Link) int { return strings.Compare(linkKey(a), linkKey(b)) })
		out = append(out, structural...)
	}
	return out, nil
}

// inside reports whether a walk may enter a resource under the boundary. The
// boundary bounds records and areas; other resources are attached to what
// links them and are not bounded themselves.
func (w *walker) inside(ctx context.Context, at *horizonv1.ResourceRef) (bool, error) {
	switch at.GetType() {
	case areaType:
		return slices.Contains(w.boundary.areas, at.GetId()), nil
	case recordType:
		res, err := w.read(ctx, at)
		if err != nil {
			return false, err
		}
		rec := res.GetRecord()
		if w.boundary.unassigned {
			return len(rec.GetAreaIds()) == 0, nil
		}
		for _, a := range rec.GetAreaIds() {
			if slices.Contains(w.boundary.areas, a) {
				return true, nil
			}
		}
		return false, nil
	}
	return true, nil
}

// other is the end of a link that is not at; for a link between one
// resource and itself, at.
func other(l *horizonv1.Link, at *horizonv1.ResourceRef) *horizonv1.ResourceRef {
	if refKey(l.GetFrom()) == refKey(at) {
		return l.GetTo()
	}
	return l.GetFrom()
}

func refKey(r *horizonv1.ResourceRef) string {
	return typeName(r.GetType()) + "/" + r.GetId()
}

func linkKey(l *horizonv1.Link) string {
	if l.GetRelationId() != "" {
		return "relation/" + l.GetRelationId()
	}
	return codec.EnumName(l.GetStructural()) + "/" + refKey(l.GetFrom()) + "/" + refKey(l.GetTo())
}
