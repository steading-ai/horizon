package domain

import (
	"context"
	"errors"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/timestamppb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/store"
)

// GetResource returns one resource by typed ID or resource URI: current, as
// of a snapshot, or at a revision; with its links.
func (s *Service) GetResource(ctx context.Context, req *horizonv1.GetResourceRequest) (*horizonv1.GetResourceResponse, error) {
	r, err := s.reader(ctx)
	if err != nil {
		return nil, err
	}
	var target *horizonv1.ResourceRef
	switch sel := req.GetSelector().(type) {
	case *horizonv1.GetResourceRequest_Ref:
		target = sel.Ref
	case *horizonv1.GetResourceRequest_Uri:
		instance, t, id, ok := parseURI(sel.Uri)
		if !ok {
			return nil, invalidField("uri", "%q is not a horizon resource URI, horizon:<instance>/<type>/<id>", sel.Uri)
		}
		if instance != r.instance {
			return nil, newError(horizonv1.ErrorReason_ERROR_REASON_FOREIGN_INSTANCE, "%s names another horizon instance", sel.Uri).at("uri")
		}
		target = ref(t, id)
	default:
		return nil, invalidField("selector", "name the resource by ref or by uri")
	}
	k, err := kindOf(target)
	if err != nil {
		return nil, err
	}
	if req.Revision != nil && req.Snapshot != nil {
		return nil, invalidField("snapshot", "give a revision or a snapshot, not both")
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
	res, err := k.get(ctx, r, target.GetId(), seq, req.GetRevision())
	if err != nil {
		return nil, err
	}
	links, err := k.links(ctx, r, res, seq)
	if err != nil {
		return nil, err
	}
	out := &horizonv1.GetResourceResponse{Resource: res, Links: links, Snapshot: snapshotOf(seq)}
	// Only the current revision can be transitioned.
	if rec := res.GetRecord(); rec != nil && req.Revision == nil && req.Snapshot == nil {
		out.NextStates = nextStates(rec)
	}
	return out, nil
}

// LookupExternalKey returns the resource holding an exact namespaced key.
func (s *Service) LookupExternalKey(ctx context.Context, req *horizonv1.LookupExternalKeyRequest) (*horizonv1.LookupExternalKeyResponse, error) {
	if req.GetType() == horizonv1.ResourceType_RESOURCE_TYPE_UNSPECIFIED {
		return nil, invalidField("type", "name the resource type the key belongs to")
	}
	r, err := s.reader(ctx)
	if err != nil {
		return nil, err
	}
	head, err := s.head(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.LookupExternalKey(ctx, store.LookupExternalKeyParams{
		ResourceType: typeName(req.GetType()), Namespace: req.GetNamespace(), Key: req.GetKey(), Seq: head,
	})
	if errors.Is(err, store.ErrNoRows) {
		return nil, newError(horizonv1.ErrorReason_ERROR_REASON_NOT_FOUND,
			"no %s holds external key %s/%s", typeName(req.GetType()), req.GetNamespace(), req.GetKey())
	}
	if err != nil {
		return nil, err
	}
	if req.GetType() == allocationType {
		return s.lookupAllocation(ctx, r, row.ResourceID, head)
	}
	target := ref(req.GetType(), row.ResourceID)
	k, err := kindOf(target)
	if err != nil {
		return nil, err
	}
	res, err := k.get(ctx, r, row.ResourceID, head, 0)
	if err != nil {
		return nil, err
	}
	return &horizonv1.LookupExternalKeyResponse{Resource: res, Snapshot: snapshotOf(head)}, nil
}

// GetResourceHistory pages through a resource's revisions, newest first,
// each with the state before and after it and the ChangeSet that wrote it.
func (s *Service) GetResourceHistory(ctx context.Context, req *horizonv1.GetResourceHistoryRequest) (*horizonv1.GetResourceHistoryResponse, error) {
	target := req.GetRef()
	k, err := kindOf(target)
	if err != nil {
		return nil, err
	}
	pg, err := paging(req, req.GetPageSize(), req.GetPageToken(), func() (int64, error) { return s.head(ctx) })
	if err != nil {
		return nil, err
	}
	r, err := s.reader(ctx)
	if err != nil {
		return nil, err
	}
	all, err := k.revisions(ctx, r, target.GetId(), pg.snapshot)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, notFound(target)
	}
	var revisions []revisionAt
	for _, rev := range all {
		if (req.FromRevision == nil || rev.revision >= req.GetFromRevision()) && (req.ToRevision == nil || rev.revision <= req.GetToRevision()) {
			revisions = append(revisions, rev)
		}
	}
	res := &horizonv1.GetResourceHistoryResponse{Snapshot: snapshotOf(pg.snapshot), NextPageToken: pg.next(len(revisions))}
	start, end := pg.window(len(revisions))
	for _, rev := range revisions[start:end] {
		after, err := k.get(ctx, r, target.GetId(), 0, rev.revision)
		if err != nil {
			return nil, err
		}
		entry := &horizonv1.HistoryEntry{Revision: rev.revision, After: after}
		if rev.revision > 1 {
			if entry.Before, err = k.get(ctx, r, target.GetId(), 0, rev.revision-1); err != nil {
				return nil, err
			}
		}
		entry.ChangedFields = changedFields(entry.GetBefore(), after)
		if entry.Changeset, err = r.changeSet(ctx, rev.seq); err != nil {
			return nil, err
		}
		res.Entries = append(res.Entries, entry)
	}
	return res, nil
}

// changedFields are the fields of a resource, other than its metadata,
// that differ between two revisions; every set field of the first one.
func changedFields(before, after *horizonv1.Resource) []string {
	a := inner(after)
	if a == nil {
		return nil
	}
	var b protoreflect.Message
	if bm := inner(before); bm != nil {
		b = bm
	}
	var out []string
	fields := a.Descriptor().Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		if f.Name() == "meta" {
			continue
		}
		switch {
		case b == nil:
			if a.Has(f) {
				out = append(out, string(f.Name()))
			}
		case a.Has(f) != b.Has(f) || !a.Get(f).Equal(b.Get(f)):
			out = append(out, string(f.Name()))
		}
	}
	return out
}

// inner is the typed message a Resource holds.
func inner(res *horizonv1.Resource) protoreflect.Message {
	if res == nil {
		return nil
	}
	r := res.ProtoReflect()
	f := r.WhichOneof(r.Descriptor().Oneofs().ByName("resource"))
	if f == nil {
		return nil
	}
	return r.Get(f).Message()
}

// GetChangeSet returns one committed ChangeSet and the revisions it wrote.
func (s *Service) GetChangeSet(ctx context.Context, req *horizonv1.GetChangeSetRequest) (*horizonv1.GetChangeSetResponse, error) {
	r, err := s.reader(ctx)
	if err != nil {
		return nil, err
	}
	row, err := r.q.GetChangeSet(ctx, req.GetId())
	if err != nil {
		return nil, noRows(err, ref(horizonv1.ResourceType_RESOURCE_TYPE_CHANGESET, req.GetId()))
	}
	cs, err := r.changeSet(ctx, row.Seq)
	if err != nil {
		return nil, err
	}
	res := &horizonv1.GetChangeSetResponse{Changeset: cs}
	for _, e := range cs.GetEntries() {
		k, err := kindOf(e.GetResource())
		if err != nil {
			return nil, err
		}
		got, err := k.get(ctx, r, e.GetResource().GetId(), 0, e.GetRevision())
		if err != nil {
			return nil, err
		}
		res.Resources = append(res.Resources, got)
	}
	return res, nil
}

// GetChangeHead returns the latest committed ChangeSet's sequence, now or
// as it stood at as_of.
func (s *Service) GetChangeHead(ctx context.Context, req *horizonv1.GetChangeHeadRequest) (*horizonv1.GetChangeHeadResponse, error) {
	if req.AsOf != nil {
		if err := req.GetAsOf().CheckValid(); err != nil {
			return nil, invalidField("as_of", "as_of is not a valid time: %v", err)
		}
		head, err := s.store.Queries().HeadSeqAt(ctx, req.GetAsOf().AsTime())
		if err != nil {
			return nil, err
		}
		return &horizonv1.GetChangeHeadResponse{Cursor: head, ObservedAt: timestamppb.Now()}, nil
	}
	head, err := s.head(ctx)
	if err != nil {
		return nil, err
	}
	return &horizonv1.GetChangeHeadResponse{Cursor: head, ObservedAt: timestamppb.Now()}, nil
}

// ListChanges returns the committed ChangeSets after a cursor, in commit
// order or newest first, all or those concerning a scope or carrying
// contribution tags. Writers commit in sequence order under one lock, so every
// ChangeSet at or below the head is committed, and none is ever skipped
// (docs/adrs/002-one-writer-at-a-time.md).
func (s *Service) ListChanges(ctx context.Context, req *horizonv1.ListChangesRequest) (*horizonv1.ListChangesResponse, error) {
	size := req.GetPageSize()
	switch {
	case size < 0:
		return nil, invalidField("page_size", "page_size %d is negative", size)
	case size == 0:
		size = DefaultPageSize
	case size > MaxPageSize:
		return nil, limitExceeded("max_page_size", MaxPageSize, "page_size %d is above the most a page returns, %d", size, MaxPageSize).at("page_size")
	}
	if req.GetAfterCursor() < 0 {
		return nil, invalidField("after_cursor", "a cursor is never negative")
	}
	r, err := s.reader(ctx)
	if err != nil {
		return nil, err
	}
	head, err := s.head(ctx)
	if err != nil {
		return nil, err
	}
	if req.BeforeCursor != nil && req.GetBeforeCursor() <= req.GetAfterCursor()+1 {
		return nil, invalidField("before_cursor", "before_cursor %d leaves nothing after after_cursor %d", req.GetBeforeCursor(), req.GetAfterCursor())
	}
	areas, unassigned, err := r.scopeAreas(ctx, req.GetScope(), head)
	if err != nil {
		return nil, err
	}
	_, global := req.GetScope().GetScope().(*horizonv1.Scope_Global)
	params := store.ListScopedChangeSetsParams{
		After:      req.GetAfterCursor(),
		Head:       head,
		Before:     req.BeforeCursor,
		Scoped:     req.GetScope().GetScope() != nil && !global,
		Unassigned: unassigned,
		AreaIds:    append([]string{}, areas...),
		PageSize:   int64(size) + 1,
	}
	if len(req.GetContributionTags()) > 0 {
		params.Tags = req.GetContributionTags()
	}
	var rows []store.Changeset
	if req.GetNewestFirst() {
		rows, err = r.q.ListScopedChangeSetsNewest(ctx, store.ListScopedChangeSetsNewestParams(params))
	} else {
		rows, err = r.q.ListScopedChangeSets(ctx, params)
	}
	if err != nil {
		return nil, err
	}
	res := &horizonv1.ListChangesResponse{NextCursor: req.GetAfterCursor(), HasMore: len(rows) > int(size)}
	if res.HasMore {
		rows = rows[:size]
	}
	for _, row := range rows {
		r.changesets[row.Seq] = row
		cs, err := r.changeSet(ctx, row.Seq)
		if err != nil {
			return nil, err
		}
		res.Changesets = append(res.Changesets, cs)
		res.NextCursor = row.Seq
	}
	return res, nil
}
