package domain

import (
	"context"
	"encoding/json"

	"google.golang.org/protobuf/types/known/timestamppb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/store"
	"github.com/steading-ai/horizon/internal/ulid"
)

// ExportFormat is the version of the logical export's format
// (docs/export-format.md).
const ExportFormat = 1

// exportCategory is one kind of exported item, in the order an export
// lists them: each resource type after the types it refers to, then the
// ChangeSets. The numbers are the store's export categories.
type exportCategory struct {
	number int32
	name   string
	typ    horizonv1.ResourceType
}

var exportCategories = []exportCategory{
	{1, "areas", horizonv1.ResourceType_RESOURCE_TYPE_AREA},
	{2, "references", horizonv1.ResourceType_RESOURCE_TYPE_REFERENCE},
	{3, "records", horizonv1.ResourceType_RESOURCE_TYPE_RECORD},
	{4, "relations", horizonv1.ResourceType_RESOURCE_TYPE_RELATION},
	{5, "contributions", horizonv1.ResourceType_RESOURCE_TYPE_CONTRIBUTION},
	{6, "decisions", horizonv1.ResourceType_RESOURCE_TYPE_DECISION},
	{7, "assessments", horizonv1.ResourceType_RESOURCE_TYPE_ASSESSMENT},
	{8, "placements", horizonv1.ResourceType_RESOURCE_TYPE_PLACEMENT},
	{9, "changesets", horizonv1.ResourceType_RESOURCE_TYPE_CHANGESET},
}

// changesetCategory is the category of ChangeSets, which follow every
// resource revision.
const changesetCategory = 9

// exportExcluded is what an export deliberately leaves out.
var exportExcluded = []string{"idempotency_receipts", "server_secrets", "operational_credentials", "external_source_content"}

// exportPosition is where an export's next page begins: after the given
// category, resource, and revision, or for ChangeSets after the sequence.
type exportPosition struct {
	Category int32  `json:"c"`
	ID       string `json:"i,omitempty"`
	Revision int64  `json:"r,omitempty"`
	Seq      int64  `json:"s,omitempty"`
}

// ExportSnapshot pages through every revision of every resource, and every
// ChangeSet, committed at or below one watermark: the latest committed
// sequence when the export began, which every later page keeps. Version
// rows valid at or below a committed watermark never change, so pages read
// at different times show one coherent state
// (docs/adrs/001-versioned-tables-for-snapshot-reads.md). The first page
// carries the manifest and the last the completion counts, counted at the
// same watermark. Idempotency receipts, secrets, and credentials are never
// exported.
func (s *Service) ExportSnapshot(ctx context.Context, req *horizonv1.ExportSnapshotRequest) (*horizonv1.ExportSnapshotResponse, error) {
	pg, err := paging(req, req.GetPageSize(), req.GetPageToken(), func() (int64, error) { return s.head(ctx) })
	if err != nil {
		return nil, err
	}
	var pos exportPosition
	if len(pg.after) > 0 {
		if err := json.Unmarshal(pg.after, &pos); err != nil || pos.Category < 0 || pos.Category > changesetCategory {
			return nil, newError(horizonv1.ErrorReason_ERROR_REASON_INVALID_PAGE_TOKEN, "the page token is not one horizon issued").at("page_token")
		}
	}
	r, err := s.reader(ctx)
	if err != nil {
		return nil, err
	}
	res := &horizonv1.ExportSnapshotResponse{}
	if req.GetPageToken() == "" {
		res.Manifest = &horizonv1.ExportManifest{
			FormatVersion: ExportFormat,
			ExportId:      ulid.New(),
			InstanceId:    r.instance,
			Snapshot:      pg.snapshot,
			ExportedAt:    timestamppb.Now(),
			Excluded:      exportExcluded,
		}
		for _, c := range exportCategories {
			res.Manifest.Included = append(res.Manifest.Included, c.name)
		}
	}

	room := pg.size
	if pos.Category < changesetCategory {
		rows, err := r.q.ListExportVersions(ctx, store.ListExportVersionsParams{
			Snapshot: pg.snapshot, AfterCategory: pos.Category, AfterID: pos.ID, AfterRevision: pos.Revision, PageSize: int64(room) + 1,
		})
		if err != nil {
			return nil, err
		}
		more := len(rows) > room
		if more {
			rows = rows[:room]
		}
		for _, row := range rows {
			c := exportCategories[row.Category-1]
			got, err := kinds[c.typ].get(ctx, r, row.ID, pg.snapshot, row.Revision)
			if err != nil {
				return nil, err
			}
			res.Items = append(res.Items, &horizonv1.ExportItem{Item: &horizonv1.ExportItem_Resource{Resource: got}})
			pos = exportPosition{Category: row.Category, ID: row.ID, Revision: row.Revision}
		}
		if more {
			res.NextPageToken = pg.nextAfter(pos)
			return res, nil
		}
		room -= len(rows)
		pos = exportPosition{Category: changesetCategory}
	}

	if room > 0 {
		rows, err := r.q.ListChangeSetsAfter(ctx, store.ListChangeSetsAfterParams{After: pos.Seq, Head: pg.snapshot, PageSize: int64(room) + 1})
		if err != nil {
			return nil, err
		}
		more := len(rows) > room
		if more {
			rows = rows[:room]
		}
		for _, row := range rows {
			r.changesets[row.Seq] = row
			cs, err := r.changeSet(ctx, row.Seq)
			if err != nil {
				return nil, err
			}
			res.Items = append(res.Items, &horizonv1.ExportItem{Item: &horizonv1.ExportItem_Changeset{Changeset: cs}})
			pos.Seq = row.Seq
		}
		if more {
			res.NextPageToken = pg.nextAfter(pos)
			return res, nil
		}
	} else {
		// The page filled exactly as the resources ended; whether any
		// ChangeSet follows is the next page's to say.
		res.NextPageToken = pg.nextAfter(pos)
		return res, nil
	}

	counts, err := r.q.CountExportVersions(ctx, pg.snapshot)
	if err != nil {
		return nil, err
	}
	res.Completion = &horizonv1.ExportCompletion{Counts: map[string]int64{}}
	for _, c := range counts {
		res.Completion.Counts[exportCategories[c.Category-1].name] = c.N
		res.Completion.Total += c.N
	}
	return res, nil
}
