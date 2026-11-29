package domain

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"google.golang.org/protobuf/reflect/protoreflect"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/store"
)

// DefaultExcerptChars is an excerpt's length when a search names none.
const DefaultExcerptChars = 240

// searchable are the resource types Search covers.
var searchable = []horizonv1.ResourceType{recordType, contributionType, decisionType, assessmentType, referenceType}

// Search finds resources whose written text matches a full-text query, as
// of one snapshot, ranked by lexical relevance and nothing else, with the
// fields that matched and a bounded excerpt of each. It is PostgreSQL's
// full-text search: no embedding or model is involved.
func (s *Service) Search(ctx context.Context, req *horizonv1.SearchRequest) (*horizonv1.SearchResponse, error) {
	if strings.TrimSpace(req.GetQuery()) == "" {
		return nil, invalidField("query", "give a query to search for")
	}
	excerpt := int(req.GetExcerptChars())
	switch {
	case excerpt < 0:
		return nil, invalidField("excerpt_chars", "excerpt_chars %d is negative", excerpt)
	case excerpt == 0:
		excerpt = DefaultExcerptChars
	case excerpt > MaxExcerptChars:
		return nil, limitExceeded("max_excerpt_chars", MaxExcerptChars, "excerpt_chars %d is above the longest excerpt a search returns, %d", excerpt, MaxExcerptChars).at("excerpt_chars")
	}
	pg, err := paging(req, req.GetPageSize(), req.GetPageToken(), func() (int64, error) { return s.head(ctx) })
	if err != nil {
		return nil, err
	}
	r, err := s.reader(ctx)
	if err != nil {
		return nil, err
	}
	terms, err := r.q.SearchQueryTerms(ctx, req.GetQuery())
	if err != nil {
		return nil, err
	}
	if terms == "T" || terms == "" {
		return nil, invalidField("query", "the query has no words to search for, only stop words or exclusions")
	}
	params := store.SearchParams{Query: req.GetQuery(), Seq: pg.snapshot}
	switch sc := req.GetScope().GetScope().(type) {
	case *horizonv1.Scope_Unassigned:
		params.Scoped = true
	case *horizonv1.Scope_Area:
		params.Scoped = true
		if params.AreaIDs, err = r.areaScope(ctx, sc.Area.GetAreaId(), sc.Area.GetIncludeDescendants(), pg.snapshot); err != nil {
			return nil, err
		}
	}
	for i, t := range req.GetTypes() {
		if !slices.Contains(searchable, t) {
			return nil, invalidField(fmt.Sprintf("types[%d]", i), "search covers records, contributions, decisions, assessments, and references, not %s", typeName(t))
		}
		params.Types = append(params.Types, typeName(t))
	}
	for i, k := range req.GetKinds() {
		if k == horizonv1.RecordKind_RECORD_KIND_UNSPECIFIED {
			return nil, invalidField(fmt.Sprintf("kinds[%d]", i), "name a record kind")
		}
		params.Kinds = append(params.Kinds, codec.EnumName(k))
	}
	for i, st := range req.GetStates() {
		m := st.ProtoReflect()
		f := m.WhichOneof(m.Descriptor().Oneofs().ByName("state"))
		if f == nil || m.Get(f).Enum() == 0 {
			return nil, invalidField(fmt.Sprintf("states[%d]", i), "name a state of a record kind")
		}
		params.StateKinds, params.StateNames = append(params.StateKinds, string(f.Name())), append(params.StateNames, stateName(f, m.Get(f).Enum()))
	}
	// Kinds and states describe records, so asking for them searches records.
	if len(params.Kinds) > 0 || len(params.StateKinds) > 0 {
		if len(params.Types) == 0 {
			params.Types = []string{typeName(recordType)}
		} else if slices.ContainsFunc(params.Types, func(t string) bool { return t != typeName(recordType) }) {
			return nil, invalidField("types", "kinds and states filter records, so they cannot be combined with other resource types")
		}
	}
	res := &horizonv1.SearchResponse{Snapshot: snapshotOf(pg.snapshot), Hits: []*horizonv1.SearchHit{}}
	switch req.GetArchive() {
	case horizonv1.ArchiveFilter_ARCHIVE_FILTER_INCLUDE:
	case horizonv1.ArchiveFilter_ARCHIVE_FILTER_ONLY:
		params.Archived = new(true)
	default:
		params.Archived = new(false)
		hidden := params
		hidden.Archived, hidden.Limit = new(true), 1
		rows, err := r.q.Search(ctx, hidden)
		if err != nil {
			return nil, err
		}
		res.ArchivedExcluded = len(rows) > 0
	}
	params.Limit, params.Offset = int64(pg.size)+1, int64(pg.offset)
	rows, err := r.q.Search(ctx, params)
	if err != nil {
		return nil, err
	}
	if len(rows) > pg.size {
		rows = rows[:pg.size]
		res.NextPageToken = pg.next(pg.offset + pg.size + 1)
	}
	for _, row := range rows {
		hit := &horizonv1.SearchHit{Resource: ref(typeOf(row.ResourceType), row.ID), Title: row.Title, Rank: row.Rank}
		if row.ResourceType == "record" {
			hit.Kind = recordKindEnum(row.Kind)
			hit.State = recordStateOf(row.Kind, row.State)
		}
		for _, m := range row.Matches {
			hit.Matches = append(hit.Matches, &horizonv1.SearchMatch{Field: m.Field, Excerpt: clip(m.Excerpt, excerpt)})
		}
		res.Hits = append(res.Hits, hit)
	}
	return res, nil
}

// recordStateOf is a RecordState for a kind's state, by their stored names.
func recordStateOf(kind, state string) *horizonv1.RecordState {
	s := &horizonv1.RecordState{}
	m := s.ProtoReflect()
	f := m.Descriptor().Fields().ByName(protoreflect.Name(kind))
	if f == nil {
		return s
	}
	if v, ok := codec.Value(f.Enum(), state); ok {
		m.Set(f, protoreflect.ValueOfEnum(v.Number()))
	}
	return s
}

// clip shortens text to at most n characters, marking a cut with an
// ellipsis inside the bound.
func clip(text string, n int) string {
	if utf8.RuneCountInString(text) <= n {
		return text
	}
	runes := []rune(text)
	if n <= 1 {
		return string(runes[:n])
	}
	return strings.TrimRight(string(runes[:n-1]), " ") + "…"
}
