package fixtures

import (
	"slices"
	"strings"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
)

// group is one atomic ChangeSet of the seed.
type group struct {
	name  string
	items []item
}

// plan is the fixture as ordered groups and revision stories. A group
// creates what later groups refer to; aliases inside a group resolve in
// its own request. A record's revision story takes the resources that only
// make sense with its change: a supersedes relation into it, a decision
// that supersedes another about it, and contributions on it.
func (s *Seeder) plan() ([]group, []story) {
	f := s.f
	storyOf := map[string]*RevisionStory{}
	for i := range f.RevisionStories {
		storyOf[f.RevisionStories[i].RecordID] = &f.RevisionStories[i]
	}
	inStory := map[string]string{}
	for _, rel := range f.Relations {
		if rel.Kind == "supersedes" && storyOf[rel.Target.ID] != nil {
			inStory[rel.ID] = rel.Target.ID
		}
	}
	for _, d := range f.Decisions {
		if d.Supersedes == "" {
			continue
		}
		for _, rec := range d.AffectedRecordIDs {
			if storyOf[rec] != nil && inStory[d.ID] == "" {
				inStory[d.ID] = rec
			}
		}
	}
	for _, c := range f.Contributions {
		if storyOf[c.RecordID] != nil {
			inStory[c.ID] = c.RecordID
		}
	}
	storyItems := map[string][]item{}
	keep := func(it item, owner string) bool {
		if rec, ok := inStory[owner]; ok {
			storyItems[rec] = append(storyItems[rec], it)
			return false
		}
		return true
	}

	var areas, refs, records, contributions, corrections, relations, assessments, placements []item
	for _, a := range f.Areas {
		areas = append(areas, s.area(a))
	}
	for _, r := range f.References {
		refs = append(refs, s.reference(r))
	}
	for _, r := range f.Records {
		records = append(records, s.record(r, storyOf[str(r["id"])]))
	}
	for _, d := range f.Decisions {
		if it := s.decision(d); keep(it, d.ID) {
			records = append(records, it)
		}
	}
	for _, c := range f.Contributions {
		it := s.contribution(c)
		if !keep(it, c.ID) {
			continue
		}
		if c.SupersedesID != "" {
			corrections = append(corrections, it)
		} else {
			contributions = append(contributions, it)
		}
	}
	for _, rel := range f.Relations {
		if it := s.relation(rel); keep(it, rel.ID) {
			relations = append(relations, it)
		}
	}
	for _, a := range f.Assessments {
		assessments = append(assessments, s.assessment(a))
	}
	ordered := slices.Clone(f.Placements)
	slices.SortStableFunc(ordered, func(a, b Placement) int {
		if c := strings.Compare(scopeName(a.Scope), scopeName(b.Scope)); c != 0 {
			return c
		}
		return strings.Compare(a.Rank, b.Rank)
	})
	for _, p := range ordered {
		placements = append(placements, s.placement(p))
	}

	groups := []group{
		{"areas", areas}, {"references", refs}, {"records", records}, {"contributions", contributions},
		{"corrections", corrections}, {"relations", relations}, {"assessments", assessments}, {"placements", placements},
	}
	var stories []story
	for _, st := range f.RevisionStories {
		rec := s.recordByID(st.RecordID)
		kind := str(rec["kind"])
		final := str(rec[kind].(map[string]any)["state"])
		initial := st.InitialOverrides[kind+".state"]
		reason := st.Description
		stories = append(stories, story{
			name: "story-" + st.RecordID, record: st.RecordID, initial: initial, final: final, items: storyItems[st.RecordID],
			change: func(r *resolver, revision int64) map[string]any {
				return map[string]any{"transition_record": map[string]any{
					"record_id": r.id(st.RecordID), "expected_revision": revision, "to": map[string]any{kind: final}, "reason": reason,
				}}
			},
		})
	}
	return groups, stories
}

func (s *Seeder) recordByID(id string) map[string]any {
	for _, r := range s.f.Records {
		if str(r["id"]) == id {
			return r
		}
	}
	return nil
}

func (s *Seeder) keys(alias string) []map[string]any {
	return []map[string]any{{"namespace": s.f.Namespace, "key": alias}}
}

// actor is a fixture attribution as an asserted actor: the fixture names
// people and agents by alias, and the alias is the name shown.
func actor(alias string) map[string]any {
	kind := "person"
	if strings.Contains(alias, "agent") {
		kind = "agent"
	}
	return map[string]any{"kind": kind, "name": alias}
}

func sources(r *resolver, refs []string) []map[string]any {
	out := []map[string]any{}
	for _, ref := range refs {
		out = append(out, map[string]any{"reference_id": r.id(ref)})
	}
	return out
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func strs(v any) []string {
	var out []string
	for _, x := range anyList(v) {
		out = append(out, str(x))
	}
	return out
}

func anyList(v any) []any {
	l, _ := v.([]any)
	return l
}

func scopeName(scope map[string]any) string {
	if a, ok := scope["area_id"].(string); ok {
		return a
	}
	return ""
}

func (s *Seeder) area(a Area) item {
	content := func(r *resolver) map[string]any {
		m := map[string]any{"name": a.Name, "description": a.Description}
		if a.ParentID != "" {
			m["parent_id"] = r.id(a.ParentID)
		}
		return m
	}
	return item{
		alias: a.ID, rtype: horizonv1.ResourceType_RESOURCE_TYPE_AREA,
		create: func(r *resolver) []map[string]any {
			m := content(r)
			m["alias"], m["external_keys"] = a.ID, s.keys(a.ID)
			out := []map[string]any{{"create_area": m}}
			if a.Archived {
				out = append(out, map[string]any{"archive_area": map[string]any{"area_id": a.ID}})
			}
			return out
		},
		expect: func(r *resolver) (expectation, error) {
			m := content(r)
			m["archived"] = a.Archived
			return want(m, &horizonv1.Area{})
		},
	}
}

func (s *Seeder) reference(ref Reference) item {
	content := func() map[string]any {
		m := map[string]any{"uri": ref.URI, "label": ref.Label, "type_hint": ref.TypeHint}
		if ref.SourceTimestamp != "" {
			m["source_time"] = ref.SourceTimestamp
		}
		return m
	}
	return item{
		alias: ref.ID, rtype: horizonv1.ResourceType_RESOURCE_TYPE_REFERENCE,
		create: func(*resolver) []map[string]any {
			m := content()
			m["external_keys"] = s.keys(ref.ID)
			return []map[string]any{{"create_reference": map[string]any{"alias": ref.ID, "reference": m}}}
		},
		expect: func(*resolver) (expectation, error) { return want(content(), &horizonv1.Reference{}) },
	}
}

// recordContent is a fixture record as the contract's Record, in state when
// it is given, else the fixture's own.
func recordContent(r *resolver, fr map[string]any, state string) map[string]any {
	kind := str(fr["kind"])
	payload := clone(fr[kind].(map[string]any))
	if state != "" {
		payload["state"] = state
	}
	switch kind {
	case "commitment":
		payload["target_id"] = r.id(str(payload["target_id"]))
		if dm := str(payload["decision_maker"]); dm != "" {
			payload["decision_maker"] = actor(dm)
		}
		if basis, ok := payload["authority_basis"].(map[string]any); ok {
			basis["reference_ids"] = r.all(strs(basis["reference_ids"]))
			basis["decision_ids"] = r.all(strs(basis["decision_ids"]))
		}
		for _, a := range anyList(payload["allocations"]) {
			// A fixture allocation's ID is an alias; the server mints its
			// ID, and its external key identifies it.
			delete(a.(map[string]any), "id")
		}
	case "possibility":
		if targets := strs(payload["adoption_target_ids"]); targets != nil {
			payload["adoption_target_ids"] = r.all(targets)
		}
	}
	m := map[string]any{
		"kind": kind, "title": fr["title"], "body": fr["body"], "tags": fr["tags"],
		"area_ids": sorted(r.all(strs(fr["area_ids"]))), kind: payload,
	}
	if p, ok := fr["provenance"].(map[string]any); ok {
		prov := map[string]any{"origin": p["origin"], "explanation": p["explanation"], "sources": sources(r, strs(p["reference_ids"]))}
		if a := str(p["attributed_to"]); a != "" {
			prov["attributed_to"] = actor(a)
		}
		m["provenance"] = prov
	}
	return m
}

func (s *Seeder) record(fr map[string]any, st *RevisionStory) item {
	alias := str(fr["id"])
	initial := ""
	if st != nil {
		initial = st.InitialOverrides[str(fr["kind"])+".state"]
	}
	it := item{
		alias: alias, rtype: horizonv1.ResourceType_RESOURCE_TYPE_RECORD,
		create: func(r *resolver) []map[string]any {
			m := recordContent(r, fr, initial)
			m["external_keys"] = s.keys(alias)
			out := []map[string]any{{"create_record": map[string]any{"alias": alias, "record": m}}}
			if archived, _ := fr["archived"].(bool); archived {
				out = append(out, map[string]any{"archive_record": map[string]any{"record_id": alias}})
			}
			return out
		},
		expect: func(r *resolver) (expectation, error) {
			m := recordContent(r, fr, "")
			m["archived"] = fr["archived"]
			return want(m, &horizonv1.Record{})
		},
	}
	if initial != "" {
		it.earlier = func(r *resolver) (expectation, error) {
			m := recordContent(r, fr, initial)
			m["archived"] = fr["archived"]
			return want(m, &horizonv1.Record{})
		}
	}
	return it
}

func (s *Seeder) decision(d Decision) item {
	content := func(r *resolver) map[string]any {
		m := map[string]any{"choice": d.Choice, "rationale": d.Rationale, "affected_record_ids": sorted(r.all(d.AffectedRecordIDs)),
			"provenance": map[string]any{"sources": sources(r, d.ReferenceIDs)}}
		if d.AttributedTo != "" {
			m["decision_maker"] = actor(d.AttributedTo)
		}
		return m
	}
	return item{
		alias: d.ID, rtype: horizonv1.ResourceType_RESOURCE_TYPE_DECISION,
		create: func(r *resolver) []map[string]any {
			m := content(r)
			m["external_keys"] = s.keys(d.ID)
			if d.Supersedes != "" {
				return []map[string]any{{"supersede_decision": map[string]any{"alias": d.ID, "decision_id": r.id(d.Supersedes), "replacement": m}}}
			}
			return []map[string]any{{"record_decision": map[string]any{"alias": d.ID, "decision": m}}}
		},
		expect: func(r *resolver) (expectation, error) {
			m := content(r)
			if d.Supersedes != "" {
				m["supersedes_id"] = r.id(d.Supersedes)
			}
			return want(m, &horizonv1.Decision{})
		},
	}
}

func (s *Seeder) contribution(c Contribution) item {
	content := func(r *resolver) map[string]any {
		prov := map[string]any{"sources": sources(r, c.ReferenceIDs)}
		if c.AttributedTo != "" {
			prov["attributed_to"] = actor(c.AttributedTo)
		}
		return map[string]any{"kind": c.Kind, "body": c.Body, "tags": c.Tags, "provenance": prov}
	}
	return item{
		alias: c.ID, rtype: horizonv1.ResourceType_RESOURCE_TYPE_CONTRIBUTION,
		create: func(r *resolver) []map[string]any {
			m := content(r)
			m["external_keys"] = s.keys(c.ID)
			if c.SupersedesID != "" {
				return []map[string]any{{"supersede_contribution": map[string]any{"alias": c.ID, "contribution_id": r.id(c.SupersedesID), "replacement": m}}}
			}
			return []map[string]any{{"add_contribution": map[string]any{"alias": c.ID, "record_id": r.id(c.RecordID), "contribution": m}}}
		},
		expect: func(r *resolver) (expectation, error) {
			m := content(r)
			m["record_id"] = r.id(c.RecordID)
			if c.SupersedesID != "" {
				m["supersedes_id"] = r.id(c.SupersedesID)
			}
			return want(m, &horizonv1.Contribution{})
		},
	}
}

func (s *Seeder) relation(rel Relation) item {
	content := func(r *resolver) map[string]any {
		return map[string]any{
			"kind":      rel.Kind,
			"source":    map[string]any{"type": rel.Source.Type, "id": r.id(rel.Source.ID)},
			"target":    map[string]any{"type": rel.Target.Type, "id": r.id(rel.Target.ID)},
			"rationale": rel.Rationale,
		}
	}
	return item{
		alias: rel.ID, rtype: horizonv1.ResourceType_RESOURCE_TYPE_RELATION,
		create: func(r *resolver) []map[string]any {
			m := content(r)
			m["external_keys"] = s.keys(rel.ID)
			return []map[string]any{{"create_relation": map[string]any{"alias": rel.ID, "relation": m}}}
		},
		expect: func(r *resolver) (expectation, error) { return want(content(r), &horizonv1.Relation{}) },
	}
}

func (s *Seeder) assessment(a Assessment) item {
	content := func(r *resolver) map[string]any {
		prov := map[string]any{"sources": sources(r, a.ReferenceIDs)}
		if a.AttributedTo != "" {
			prov["attributed_to"] = actor(a.AttributedTo)
		}
		return map[string]any{"as_of": a.AsOf, "judgment": a.Judgment, "observations": a.Observations, "provenance": prov}
	}
	return item{
		alias: a.ID, rtype: horizonv1.ResourceType_RESOURCE_TYPE_ASSESSMENT,
		create: func(r *resolver) []map[string]any {
			m := content(r)
			m["external_keys"] = s.keys(a.ID)
			return []map[string]any{{"record_assessment": map[string]any{"alias": a.ID, "outcome_id": r.id(a.OutcomeID), "assessment": m}}}
		},
		expect: func(r *resolver) (expectation, error) {
			m := content(r)
			m["outcome_id"] = r.id(a.OutcomeID)
			return want(m, &horizonv1.Assessment{})
		},
	}
}

func (s *Seeder) placement(p Placement) item {
	scope := func(r *resolver) map[string]any {
		if area := scopeName(p.Scope); area != "" {
			return map[string]any{"area_id": r.id(area)}
		}
		return map[string]any{"global": map[string]any{}}
	}
	return item{
		alias: p.ID, rtype: horizonv1.ResourceType_RESOURCE_TYPE_PLACEMENT,
		create: func(r *resolver) []map[string]any {
			m := map[string]any{"alias": p.ID, "subject_id": r.id(p.SubjectID), "scope": scope(r), "create_if_absent": map[string]any{},
				"pinned": p.Pinned, "external_keys": s.keys(p.ID)}
			if p.Horizon != nil {
				m["horizon"] = *p.Horizon
			}
			return []map[string]any{{"set_planning_placement": m}}
		},
		expect: func(r *resolver) (expectation, error) {
			m := map[string]any{"subject_id": r.id(p.SubjectID), "scope": scope(r), "pinned": p.Pinned, "horizon": nil}
			if p.Horizon != nil {
				m["horizon"] = *p.Horizon
			}
			return want(m, &horizonv1.PlanningPlacement{})
		},
	}
}
