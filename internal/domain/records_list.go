package domain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"google.golang.org/protobuf/reflect/protoreflect"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/store"
)

// recordPosition is where a page of ListRecords ends, in the list's order.
type recordPosition struct {
	ID         string `json:"i"`
	ValidFrom  int64  `json:"u,omitempty"`
	CreatedSeq int64  `json:"c,omitempty"`
	Title      string `json:"t,omitempty"`
}

// recordSorts are the store's names for the contract's record orders.
var recordSorts = map[horizonv1.RecordSort]string{
	horizonv1.RecordSort_RECORD_SORT_UNSPECIFIED:  "updated",
	horizonv1.RecordSort_RECORD_SORT_UPDATED_DESC: "updated",
	horizonv1.RecordSort_RECORD_SORT_CREATED_ASC:  "created",
	horizonv1.RecordSort_RECORD_SORT_TITLE_ASC:    "title",
}

// ListRecords lists the records a request selects, each once, as of one
// snapshot, a page at a time (docs/api.md §3).
func (s *Service) ListRecords(ctx context.Context, req *horizonv1.ListRecordsRequest) (*horizonv1.ListRecordsResponse, error) {
	pg, err := paging(req, req.GetPageSize(), req.GetPageToken(), func() (int64, error) { return s.head(ctx) })
	if err != nil {
		return nil, err
	}
	r, err := s.reader(ctx)
	if err != nil {
		return nil, err
	}
	params, empty, err := s.recordFilter(ctx, r, req, pg.snapshot)
	if err != nil {
		return nil, err
	}
	res := &horizonv1.ListRecordsResponse{Snapshot: snapshotOf(pg.snapshot), Records: []*horizonv1.Record{}}
	if empty {
		return res, nil
	}
	if pg.after != nil {
		var at recordPosition
		if err := json.Unmarshal(pg.after, &at); err != nil || at.ID == "" {
			return nil, newError(horizonv1.ErrorReason_ERROR_REASON_INVALID_PAGE_TOKEN, "the page token is not one horizon issued").at("page_token")
		}
		params.AfterID, params.AfterSeq, params.AfterTitle = &at.ID, &at.ValidFrom, &at.Title
		if params.Sort == "created" {
			params.AfterSeq = &at.CreatedSeq
		}
	}

	switch req.GetArchive() {
	case horizonv1.ArchiveFilter_ARCHIVE_FILTER_INCLUDE:
	case horizonv1.ArchiveFilter_ARCHIVE_FILTER_ONLY:
		params.Archived = new(true)
	default:
		params.Archived = new(false)
		hidden := params
		hidden.Archived, hidden.AfterID, hidden.AfterSeq, hidden.AfterTitle, hidden.PageLimit = new(true), nil, nil, nil, 1
		rows, err := r.q.ListRecordKeys(ctx, hidden)
		if err != nil {
			return nil, err
		}
		res.ArchivedExcluded = len(rows) > 0
	}

	params.PageLimit = int64(pg.size) + 1
	keys, err := r.q.ListRecordKeys(ctx, params)
	if err != nil {
		return nil, err
	}
	if len(keys) > pg.size {
		keys = keys[:pg.size]
		last := keys[len(keys)-1]
		res.NextPageToken = pg.nextAfter(recordPosition{ID: last.RecordID, ValidFrom: last.ValidFrom, CreatedSeq: last.CreatedSeq, Title: last.Title})
	}
	ids := make([]string, len(keys))
	for i, k := range keys {
		ids[i] = k.RecordID
	}
	versions, err := r.q.GetRecordVersionsAt(ctx, store.GetRecordVersionsAtParams{Ids: ids, Seq: pg.snapshot})
	if err != nil {
		return nil, err
	}
	byID := map[string]recordVersion{}
	for _, v := range versions {
		byID[v.RecordID] = recordVersion(v)
	}
	for _, id := range ids {
		rec, err := r.recordFromVersion(ctx, byID[id])
		if err != nil {
			return nil, err
		}
		if req.GetView() == horizonv1.RecordView_RECORD_VIEW_SUMMARY {
			summarize(rec)
		}
		res.Records = append(res.Records, rec)
	}
	return res, nil
}

// recordFilter turns a request's selection into the store's filter. empty
// reports a selection that can match nothing, such as an external key no
// record holds.
func (s *Service) recordFilter(ctx context.Context, r *reader, req *horizonv1.ListRecordsRequest, seq int64) (store.ListRecordKeysParams, bool, error) {
	f := store.ListRecordKeysParams{Seq: seq, Sort: recordSorts[req.GetSort()]}
	if f.Sort == "" {
		return f, false, invalidField("sort", "sort %d is not a record order", req.GetSort())
	}
	switch sc := req.GetScope().GetScope().(type) {
	case nil, *horizonv1.Scope_Global:
	case *horizonv1.Scope_Unassigned:
		f.Unassigned = true
	case *horizonv1.Scope_Area:
		areas, err := r.areaScope(ctx, sc.Area.GetAreaId(), sc.Area.GetIncludeDescendants(), seq)
		if err != nil {
			return f, false, err
		}
		f.AreaIds = areas
	}
	for i, k := range req.GetKinds() {
		if k == horizonv1.RecordKind_RECORD_KIND_UNSPECIFIED {
			return f, false, invalidField(fmt.Sprintf("kinds[%d]", i), "name a record kind")
		}
		f.Kinds = append(f.Kinds, codec.EnumName(k))
	}
	for i, st := range req.GetStates() {
		m := st.ProtoReflect()
		field := m.WhichOneof(m.Descriptor().Oneofs().ByName("state"))
		at := fmt.Sprintf("states[%d]", i)
		if field == nil || m.Get(field).Enum() == 0 {
			return f, false, invalidField(at, "name a state of a record kind")
		}
		kind := string(field.Name())
		if len(f.Kinds) > 0 && !slices.Contains(f.Kinds, kind) {
			return f, false, invalidField(at, "a %s state cannot match, since kinds leaves out %s records", kind, kind)
		}
		f.StateKinds, f.StateNames = append(f.StateKinds, kind), append(f.StateNames, stateName(field, m.Get(field).Enum()))
	}
	if len(req.GetTags()) > 0 {
		f.Tags = dedupe(req.GetTags())
	}
	if req.UpdatedAfter != nil {
		t := req.GetUpdatedAfter().AsTime()
		f.UpdatedAfter = &t
	}
	if req.UpdatedBefore != nil {
		t := req.GetUpdatedBefore().AsTime()
		f.UpdatedBefore = &t
	}
	if f.UpdatedAfter != nil && f.UpdatedBefore != nil && !f.UpdatedBefore.After(*f.UpdatedAfter) {
		return f, false, invalidField("updated_before", "updated_before must be later than updated_after")
	}
	if k := req.GetExternalKey(); k != nil {
		held, err := r.q.LookupExternalKey(ctx, store.LookupExternalKeyParams{ResourceType: typeName(recordType), Namespace: k.GetNamespace(), Key: k.GetKey(), Seq: seq})
		if errors.Is(err, store.ErrNoRows) {
			return f, true, nil
		}
		if err != nil {
			return f, false, err
		}
		f.RecordID = &held.ResourceID
	}
	return f, false, nil
}

func stateName(f protoreflect.FieldDescriptor, n protoreflect.EnumNumber) string {
	return codec.Short(f.Enum(), string(f.Enum().Values().ByNumber(n).Name()))
}

// areaScope is the area an area scope names, with its descendants as of seq
// when asked, so a record in several of them is selected once.
func (r *reader) areaScope(ctx context.Context, id string, descendants bool, seq int64) ([]string, error) {
	rows, err := r.q.ListAreaVersionsAt(ctx, seq)
	if err != nil {
		return nil, err
	}
	children := map[string][]string{}
	found := false
	for _, v := range rows {
		if v.AreaID == id {
			found = true
		}
		if v.ParentID != nil {
			children[*v.ParentID] = append(children[*v.ParentID], v.AreaID)
		}
	}
	if !found {
		return nil, notFound(ref(areaType, id)).at("scope.area.area_id")
	}
	out := []string{id}
	for i := 0; descendants && i < len(out); i++ {
		out = append(out, children[out[i]]...)
	}
	return out, nil
}

// summaryFields are the typed fields a summary keeps: state and the dates,
// targets, and modes a list shows.
var summaryFields = map[protoreflect.Name]bool{
	"state": true, "mode": true, "scale": true, "target_date": true, "target_id": true, "period": true, "adoption_target_ids": true,
}

// summarize reduces a record to its summary view: identity, title, kind,
// state, areas, and dates, without the body, sources, or long typed fields.
func summarize(r *horizonv1.Record) {
	r.Body = ""
	if r.Provenance != nil {
		r.Provenance.Sources = nil
	}
	p := payloadOf(r)
	p.Range(func(f protoreflect.FieldDescriptor, _ protoreflect.Value) bool {
		if !summaryFields[f.Name()] {
			p.Clear(f)
		}
		return true
	})
}
