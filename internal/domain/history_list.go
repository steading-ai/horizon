package domain

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/store"
)

// historyPosition is where a page of a historical list ends.
type historyPosition struct {
	ID         string    `json:"i"`
	CreatedSeq int64     `json:"c,omitempty"`
	AsOf       time.Time `json:"a,omitzero"`
}

// afterPosition reads a page token's keyset position.
func afterPosition(pg page) (*historyPosition, error) {
	if pg.after == nil {
		return nil, nil
	}
	var at historyPosition
	if err := json.Unmarshal(pg.after, &at); err != nil || at.ID == "" {
		return nil, newError(horizonv1.ErrorReason_ERROR_REASON_INVALID_PAGE_TOKEN, "the page token is not one horizon issued").at("page_token")
	}
	return &at, nil
}

// scopeAreas is the area filter a scope selects records by: nil for
// global, and unassigned for the records in no area.
func (r *reader) scopeAreas(ctx context.Context, scope *horizonv1.Scope, seq int64) (areas []string, unassigned bool, err error) {
	switch sc := scope.GetScope().(type) {
	case *horizonv1.Scope_Unassigned:
		return nil, true, nil
	case *horizonv1.Scope_Area:
		areas, err := r.areaScope(ctx, sc.Area.GetAreaId(), sc.Area.GetIncludeDescendants(), seq)
		return areas, false, err
	}
	return nil, false, nil
}

func timeOf(ts interface{ AsTime() time.Time }, present bool) *time.Time {
	if !present {
		return nil
	}
	t := ts.AsTime()
	return &t
}

// ListContributions lists contributions by primary record, scope, kind,
// tags, and cited source time, oldest first, as of one snapshot. A
// replaced contribution is left out unless asked for.
func (s *Service) ListContributions(ctx context.Context, req *horizonv1.ListContributionsRequest) (*horizonv1.ListContributionsResponse, error) {
	pg, err := paging(req, req.GetPageSize(), req.GetPageToken(), func() (int64, error) { return s.head(ctx) })
	if err != nil {
		return nil, err
	}
	r, err := s.reader(ctx)
	if err != nil {
		return nil, err
	}
	params := store.ListContributionKeysParams{Seq: pg.snapshot, IncludeSuperseded: req.GetIncludeSuperseded()}
	if req.GetRecordId() != "" {
		id := req.GetRecordId()
		params.RecordID = &id
	}
	if params.AreaIds, params.Unassigned, err = r.scopeAreas(ctx, req.GetScope(), pg.snapshot); err != nil {
		return nil, err
	}
	for i, k := range req.GetKinds() {
		if k == horizonv1.ContributionKind_CONTRIBUTION_KIND_UNSPECIFIED {
			return nil, invalidField(fmt.Sprintf("kinds[%d]", i), "name a contribution kind")
		}
		params.Kinds = append(params.Kinds, codec.EnumName(k))
	}
	if len(req.GetTags()) > 0 {
		params.Tags = dedupe(req.GetTags())
	}
	params.SourceAfter = timeOf(req.GetSourceAfter(), req.SourceAfter != nil)
	params.SourceBefore = timeOf(req.GetSourceBefore(), req.SourceBefore != nil)
	if params.SourceAfter != nil && params.SourceBefore != nil && !params.SourceBefore.After(*params.SourceAfter) {
		return nil, invalidField("source_before", "source_before must be later than source_after")
	}
	at, err := afterPosition(pg)
	if err != nil {
		return nil, err
	}
	if at != nil {
		params.AfterID, params.AfterSeq = &at.ID, &at.CreatedSeq
	}
	res := &horizonv1.ListContributionsResponse{Snapshot: snapshotOf(pg.snapshot), Contributions: []*horizonv1.Contribution{}}
	if !req.GetIncludeSuperseded() {
		hidden := params
		hidden.IncludeSuperseded, hidden.OnlySuperseded, hidden.AfterID, hidden.AfterSeq, hidden.PageLimit = true, true, nil, nil, 1
		rows, err := r.q.ListContributionKeys(ctx, hidden)
		if err != nil {
			return nil, err
		}
		res.SupersededExcluded = len(rows) > 0
	}
	params.PageLimit = int64(pg.size) + 1
	keys, err := r.q.ListContributionKeys(ctx, params)
	if err != nil {
		return nil, err
	}
	if len(keys) > pg.size {
		keys = keys[:pg.size]
		last := keys[len(keys)-1]
		res.NextPageToken = pg.nextAfter(historyPosition{ID: last.ID, CreatedSeq: last.CreatedSeq})
	}
	for _, k := range keys {
		got, err := contributionKind{}.get(ctx, r, k.ID, pg.snapshot, 0)
		if err != nil {
			return nil, err
		}
		res.Contributions = append(res.Contributions, got.GetContribution())
	}
	return res, nil
}

// ListDecisions lists decisions by affected record, scope, and
// decision-maker, newest first, as of one snapshot. A replaced decision is
// left out unless asked for.
func (s *Service) ListDecisions(ctx context.Context, req *horizonv1.ListDecisionsRequest) (*horizonv1.ListDecisionsResponse, error) {
	pg, err := paging(req, req.GetPageSize(), req.GetPageToken(), func() (int64, error) { return s.head(ctx) })
	if err != nil {
		return nil, err
	}
	r, err := s.reader(ctx)
	if err != nil {
		return nil, err
	}
	params := store.ListDecisionKeysParams{Seq: pg.snapshot, IncludeSuperseded: req.GetIncludeSuperseded()}
	if v := req.GetAffectedRecordId(); v != "" {
		params.AffectedRecordID = &v
	}
	if v := req.GetDecisionMakerName(); v != "" {
		params.DecisionMakerName = &v
	}
	if params.AreaIds, params.Unassigned, err = r.scopeAreas(ctx, req.GetScope(), pg.snapshot); err != nil {
		return nil, err
	}
	at, err := afterPosition(pg)
	if err != nil {
		return nil, err
	}
	if at != nil {
		params.AfterID, params.AfterSeq = &at.ID, &at.CreatedSeq
	}
	res := &horizonv1.ListDecisionsResponse{Snapshot: snapshotOf(pg.snapshot), Decisions: []*horizonv1.Decision{}}
	if !req.GetIncludeSuperseded() {
		hidden := params
		hidden.IncludeSuperseded, hidden.OnlySuperseded, hidden.AfterID, hidden.AfterSeq, hidden.PageLimit = true, true, nil, nil, 1
		rows, err := r.q.ListDecisionKeys(ctx, hidden)
		if err != nil {
			return nil, err
		}
		res.SupersededExcluded = len(rows) > 0
	}
	params.PageLimit = int64(pg.size) + 1
	keys, err := r.q.ListDecisionKeys(ctx, params)
	if err != nil {
		return nil, err
	}
	if len(keys) > pg.size {
		keys = keys[:pg.size]
		last := keys[len(keys)-1]
		res.NextPageToken = pg.nextAfter(historyPosition{ID: last.ID, CreatedSeq: last.CreatedSeq})
	}
	for _, k := range keys {
		got, err := decisionKind{}.get(ctx, r, k.ID, pg.snapshot, 0)
		if err != nil {
			return nil, err
		}
		res.Decisions = append(res.Decisions, got.GetDecision())
	}
	return res, nil
}

// ListAssessments lists assessments by outcome and as-of range, the latest
// as-of first, as of one snapshot. A replaced assessment is left out unless
// asked for.
func (s *Service) ListAssessments(ctx context.Context, req *horizonv1.ListAssessmentsRequest) (*horizonv1.ListAssessmentsResponse, error) {
	pg, err := paging(req, req.GetPageSize(), req.GetPageToken(), func() (int64, error) { return s.head(ctx) })
	if err != nil {
		return nil, err
	}
	r, err := s.reader(ctx)
	if err != nil {
		return nil, err
	}
	params := store.ListAssessmentKeysParams{Seq: pg.snapshot, IncludeSuperseded: req.GetIncludeSuperseded()}
	if v := req.GetOutcomeId(); v != "" {
		params.OutcomeID = &v
	}
	params.AsOfAfter = timeOf(req.GetAsOfAfter(), req.AsOfAfter != nil)
	params.AsOfBefore = timeOf(req.GetAsOfBefore(), req.AsOfBefore != nil)
	if params.AsOfAfter != nil && params.AsOfBefore != nil && !params.AsOfBefore.After(*params.AsOfAfter) {
		return nil, invalidField("as_of_before", "as_of_before must be later than as_of_after")
	}
	at, err := afterPosition(pg)
	if err != nil {
		return nil, err
	}
	if at != nil {
		params.AfterID, params.AfterAsOf = &at.ID, &at.AsOf
	}
	res := &horizonv1.ListAssessmentsResponse{Snapshot: snapshotOf(pg.snapshot), Assessments: []*horizonv1.Assessment{}}
	if !req.GetIncludeSuperseded() {
		hidden := params
		hidden.IncludeSuperseded, hidden.OnlySuperseded, hidden.AfterID, hidden.AfterAsOf, hidden.PageLimit = true, true, nil, nil, 1
		rows, err := r.q.ListAssessmentKeys(ctx, hidden)
		if err != nil {
			return nil, err
		}
		res.SupersededExcluded = len(rows) > 0
	}
	params.PageLimit = int64(pg.size) + 1
	keys, err := r.q.ListAssessmentKeys(ctx, params)
	if err != nil {
		return nil, err
	}
	if len(keys) > pg.size {
		keys = keys[:pg.size]
		last := keys[len(keys)-1]
		res.NextPageToken = pg.nextAfter(historyPosition{ID: last.ID, AsOf: last.AsOf})
	}
	for _, k := range keys {
		got, err := assessmentKind{}.get(ctx, r, k.ID, pg.snapshot, 0)
		if err != nil {
			return nil, err
		}
		res.Assessments = append(res.Assessments, got.GetAssessment())
	}
	return res, nil
}
