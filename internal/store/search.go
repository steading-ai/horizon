package store

import (
	"context"
	_ "embed"
	"encoding/json"
)

//go:embed sql/search.sql
var searchSQL string

// SearchParams selects full-text matches as of a snapshot. A nil list or
// pointer selects everything; Scoped with nil AreaIDs selects unassigned
// records and what is attached to them.
type SearchParams struct {
	Query   string
	Seq     int64
	Scoped  bool
	AreaIDs []string
	Types   []string
	Kinds   []string
	// StateKinds and StateNames are record states as kind and state pairs.
	StateKinds, StateNames []string
	Archived               *bool
	Limit                  int64
	Offset                 int64
}

// SearchMatch is one field a query matched, with its excerpt.
type SearchMatch struct {
	Field   string `json:"field"`
	Excerpt string `json:"excerpt"`
}

// SearchRow is one matching resource.
type SearchRow struct {
	ResourceType string
	ID           string
	Title        string
	Kind         string
	State        string
	Archived     bool
	Rank         float64
	Matches      []SearchMatch
}

// Search runs the full-text query.
func (q *Queries) Search(ctx context.Context, p SearchParams) ([]SearchRow, error) {
	rows, err := q.db.Query(ctx, searchSQL, p.Query, p.Seq, p.Scoped, p.AreaIDs, p.Types, p.Kinds, p.StateKinds, p.StateNames, p.Archived, p.Limit, p.Offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SearchRow
	for rows.Next() {
		var r SearchRow
		var matches []byte
		if err := rows.Scan(&r.ResourceType, &r.ID, &r.Title, &r.Kind, &r.State, &r.Archived, &r.Rank, &matches); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(matches, &r.Matches); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
