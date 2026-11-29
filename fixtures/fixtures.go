// Package fixtures holds the fictional demo and seeds it into an instance
// through the public API (docs/adrs/009-demo-data-through-the-public-api.md).
// The fixture is a logical authoring format: its IDs are aliases, mapped to
// server IDs through external keys in its namespace, so a rerun creates
// only what is missing.
package fixtures

import (
	_ "embed"
	"encoding/json"
)

//go:embed demo-seed.json
var demoSeed []byte

// Fixture is the demo seed's logical form.
type Fixture struct {
	Version          int              `json:"fixture_version"`
	Namespace        string           `json:"namespace"`
	Areas            []Area           `json:"areas"`
	References       []Reference      `json:"references"`
	Records          []map[string]any `json:"records"`
	Contributions    []Contribution   `json:"contributions"`
	Decisions        []Decision       `json:"decisions"`
	Assessments      []Assessment     `json:"assessments"`
	Relations        []Relation       `json:"relations"`
	Placements       []Placement      `json:"placements"`
	RevisionStories  []RevisionStory  `json:"revision_stories"`
	ExpectedBaseline ExpectedBaseline `json:"expected_baseline"`
}

// Area is a fixture area.
type Area struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	ParentID    string `json:"parent_id"`
	Archived    bool   `json:"archived"`
}

// Reference is a fixture reference.
type Reference struct {
	ID              string `json:"id"`
	URI             string `json:"uri"`
	Label           string `json:"label"`
	TypeHint        string `json:"type_hint"`
	SourceTimestamp string `json:"source_timestamp"`
}

// Contribution is a fixture contribution; SupersedesID names the one it
// corrects.
type Contribution struct {
	ID           string   `json:"id"`
	RecordID     string   `json:"record_id"`
	Kind         string   `json:"kind"`
	Body         string   `json:"body"`
	ReferenceIDs []string `json:"reference_ids"`
	AttributedTo string   `json:"attributed_to"`
	SupersedesID string   `json:"supersedes_id"`
	Tags         []string `json:"tags"`
}

// Decision is a fixture decision.
type Decision struct {
	ID                string   `json:"id"`
	Choice            string   `json:"choice"`
	Rationale         string   `json:"rationale"`
	AffectedRecordIDs []string `json:"affected_record_ids"`
	AttributedTo      string   `json:"attributed_to"`
	ReferenceIDs      []string `json:"reference_ids"`
	// Supersedes is the decision this one replaces.
	Supersedes string `json:"supersedes_id"`
}

// Assessment is a fixture assessment.
type Assessment struct {
	ID           string           `json:"id"`
	OutcomeID    string           `json:"outcome_id"`
	AsOf         string           `json:"as_of"`
	Judgment     string           `json:"judgment"`
	Observations []map[string]any `json:"observations"`
	ReferenceIDs []string         `json:"reference_ids"`
	AttributedTo string           `json:"attributed_to"`
}

// Endpoint is a relation endpoint.
type Endpoint struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// Relation is a fixture relation.
type Relation struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"`
	Source    Endpoint `json:"source"`
	Target    Endpoint `json:"target"`
	Rationale string   `json:"rationale"`
}

// Placement is a fixture placement. Rank orders the placements of a scope;
// the server assigns the real rank.
type Placement struct {
	ID        string         `json:"id"`
	SubjectID string         `json:"subject_id"`
	Scope     map[string]any `json:"scope"`
	Rank      string         `json:"rank"`
	Pinned    bool           `json:"pinned"`
	Horizon   *string        `json:"horizon"`
}

// RevisionStory is a record created in an earlier state and then changed
// by real mutations to its fixture state.
type RevisionStory struct {
	RecordID         string            `json:"record_id"`
	InitialOverrides map[string]string `json:"initial_overrides"`
	Description      string            `json:"description"`
}

// ExpectedBaseline is what a freshly seeded instance shows.
type ExpectedBaseline struct {
	UniqueRecords             int                `json:"unique_records"`
	ActiveCommitmentIDs       []string           `json:"active_commitment_ids"`
	PausedCommitmentIDs       []string           `json:"paused_commitment_ids"`
	ActiveDeclaredAllocations []DeclaredBaseline `json:"active_declared_allocations"`
	ImportantCases            []string           `json:"important_cases"`
}

// DeclaredBaseline is one active allocation total.
type DeclaredBaseline struct {
	Resource string `json:"resource"`
	Unit     string `json:"unit"`
	Intent   string `json:"intent"`
	Amount   string `json:"amount"`
}

// Demo is the embedded demo fixture.
func Demo() (*Fixture, error) {
	var f Fixture
	if err := json.Unmarshal(demoSeed, &f); err != nil {
		return nil, err
	}
	return &f, nil
}
