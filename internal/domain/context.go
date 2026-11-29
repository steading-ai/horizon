package domain

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/store"
)

// Context budgets when a request names none.
const (
	DefaultContextItems    = 20
	DefaultContextItemChar = 2000
)

// sectionRecords are the record sections: the kind each lists and the
// states it keeps, most recently changed first by commit sequence.
var sectionRecords = map[horizonv1.ContextSection]struct {
	kind   string
	states []string
}{
	horizonv1.ContextSection_CONTEXT_SECTION_OUTCOMES:      {kindOutcome, []string{"pursuing", "proposed", "paused"}},
	horizonv1.ContextSection_CONTEXT_SECTION_STRATEGIES:    {kindStrategy, []string{"selected"}},
	horizonv1.ContextSection_CONTEXT_SECTION_COMMITMENTS:   {kindCommitment, []string{"active", "paused"}},
	horizonv1.ContextSection_CONTEXT_SECTION_INQUIRIES:     {kindInquiry, []string{"open", "paused"}},
	horizonv1.ContextSection_CONTEXT_SECTION_POSSIBILITIES: {kindPossibility, []string{"open", "set_aside"}},
	horizonv1.ContextSection_CONTEXT_SECTION_INTERESTS:     {kindInterest, []string{"active", "dormant"}},
}

// defaultSections are the sections a request naming none gets, in order.
var defaultSections = []horizonv1.ContextSection{
	horizonv1.ContextSection_CONTEXT_SECTION_OUTCOMES,
	horizonv1.ContextSection_CONTEXT_SECTION_STRATEGIES,
	horizonv1.ContextSection_CONTEXT_SECTION_COMMITMENTS,
	horizonv1.ContextSection_CONTEXT_SECTION_INQUIRIES,
	horizonv1.ContextSection_CONTEXT_SECTION_POSSIBILITIES,
	horizonv1.ContextSection_CONTEXT_SECTION_INTERESTS,
	horizonv1.ContextSection_CONTEXT_SECTION_DECISIONS,
	horizonv1.ContextSection_CONTEXT_SECTION_ASSESSMENTS,
	horizonv1.ContextSection_CONTEXT_SECTION_SYNTHESES,
	horizonv1.ContextSection_CONTEXT_SECTION_REFERENCES,
}

// GetContext assembles stored facts and attributed interpretations for a
// scope, every section read at one snapshot, within budgets of items and
// characters. It writes no narrative, ranks nothing by importance, and
// counts every item a budget leaves out. The same snapshot and request give
// the same sections.
func (s *Service) GetContext(ctx context.Context, req *horizonv1.GetContextRequest) (*horizonv1.GetContextResponse, error) {
	items, itemChars, total, err := contextBudget(req.GetBudget())
	if err != nil {
		return nil, err
	}
	sections := req.GetSections()
	if len(sections) == 0 {
		sections = slices.Clone(defaultSections)
		if req.SinceCursor != nil {
			sections = append(sections, horizonv1.ContextSection_CONTEXT_SECTION_CHANGES)
		}
	}
	for i, sec := range sections {
		if sec == horizonv1.ContextSection_CONTEXT_SECTION_UNSPECIFIED || horizonv1.ContextSection_name[int32(sec)] == "" {
			return nil, invalidField(fmt.Sprintf("sections[%d]", i), "name a context section")
		}
		if slices.Index(sections, sec) != i {
			return nil, invalidField(fmt.Sprintf("sections[%d]", i), "section %s is asked for twice", sec)
		}
		if sec == horizonv1.ContextSection_CONTEXT_SECTION_CHANGES && req.SinceCursor == nil {
			return nil, invalidField("since_cursor", "the changes section lists what changed after since_cursor; give one")
		}
	}
	r, err := s.reader(ctx)
	if err != nil {
		return nil, err
	}
	seq, err := s.head(ctx)
	if err != nil {
		return nil, err
	}
	if req.SinceCursor != nil && (req.GetSinceCursor() < 0 || req.GetSinceCursor() > seq) {
		return nil, invalidField("since_cursor", "cursor %d is not a committed position; the head is %d", req.GetSinceCursor(), seq)
	}
	areas, unassigned, err := r.scopeAreas(ctx, req.GetScope(), seq)
	if err != nil {
		return nil, err
	}
	scope := req.GetScope()
	if scope.GetScope() == nil {
		scope = &horizonv1.Scope{Scope: &horizonv1.Scope_Global{Global: &horizonv1.Unit{}}}
	}
	res := &horizonv1.GetContextResponse{Snapshot: snapshotOf(seq), Scope: scope, Truncation: &horizonv1.Truncation{}, Sections: []*horizonv1.ContextSectionResult{}}
	a := &assembler{r: r, seq: seq, items: items, itemChars: itemChars, left: total, truncation: res.Truncation}

	for i, f := range req.GetFocus() {
		k, err := kindOf(f)
		if err != nil {
			return nil, err
		}
		got, err := k.get(ctx, r, f.GetId(), seq, 0)
		if err != nil {
			if e, ok := err.(*Error); ok {
				return nil, e.at(fmt.Sprintf("focus[%d]", i))
			}
			return nil, err
		}
		res.Focus = append(res.Focus, got)
		// Focus resources come whole, but their text counts against the
		// total budget the sections share.
		if a.left -= textSize(got.ProtoReflect()); a.left < 0 {
			a.left = 0
			a.limit("max_total_chars")
		}
	}

	recordFilter := func(kind string, states []string) store.ListRecordKeysParams {
		p := store.ListRecordKeysParams{Seq: seq, AreaIds: areas, Unassigned: unassigned, Kinds: []string{kind}, Archived: new(false), Sort: "updated", PageLimit: int64(MaxPageSize)}
		for _, st := range states {
			p.StateKinds, p.StateNames = append(p.StateKinds, kind), append(p.StateNames, st)
		}
		return p
	}
	var cited []string
	for _, sec := range sections {
		var found []candidate
		switch sec {
		case horizonv1.ContextSection_CONTEXT_SECTION_DECISIONS:
			found, err = a.decisions(ctx, areas, unassigned)
		case horizonv1.ContextSection_CONTEXT_SECTION_ASSESSMENTS:
			found, err = a.assessments(ctx, recordFilter(kindOutcome, nil))
		case horizonv1.ContextSection_CONTEXT_SECTION_SYNTHESES:
			found, err = a.syntheses(ctx, areas, unassigned)
		case horizonv1.ContextSection_CONTEXT_SECTION_REFERENCES:
			found = a.references(cited)
		case horizonv1.ContextSection_CONTEXT_SECTION_CHANGES:
			if err := a.changes(ctx, res, req.GetSinceCursor()); err != nil {
				return nil, err
			}
			continue
		default:
			spec := sectionRecords[sec]
			p := recordFilter(spec.kind, spec.states)
			if sec == horizonv1.ContextSection_CONTEXT_SECTION_COMMITMENTS {
				// Archiving only hides: an archived active commitment still
				// counts (docs/domain-model.md §5), so it is not left out.
				p.Archived = nil
			}
			found, err = a.records(ctx, p)
		}
		if err != nil {
			return nil, err
		}
		result, kept, err := a.section(ctx, sec, found)
		if err != nil {
			return nil, err
		}
		for _, r := range kept {
			cited = appendCited(cited, r)
		}
		res.Sections = append(res.Sections, result)
	}
	return res, nil
}

func contextBudget(b *horizonv1.ContextBudget) (items, itemChars, total int, err error) {
	bound := func(v int32, def, limit int, field, name string) (int, error) {
		switch {
		case v < 0:
			return 0, invalidField(field, "%s %d is negative", field, v)
		case v == 0:
			return def, nil
		case int(v) > limit:
			return 0, limitExceeded(name, int64(limit), "%s %d is above the most a context read allows, %d", field, v, limit).at(field)
		}
		return int(v), nil
	}
	if items, err = bound(b.GetMaxItemsPerSection(), DefaultContextItems, MaxPageSize, "budget.max_items_per_section", "max_page_size"); err != nil {
		return
	}
	if itemChars, err = bound(b.GetMaxCharsPerItem(), DefaultContextItemChar, MaxContextChars, "budget.max_chars_per_item", "max_context_chars"); err != nil {
		return
	}
	total, err = bound(b.GetMaxTotalChars(), MaxContextChars, MaxContextChars, "budget.max_total_chars", "max_context_chars")
	return
}

// assembler reads and budgets the sections of one context response.
type assembler struct {
	r          *reader
	seq        int64
	items      int
	itemChars  int
	left       int
	truncation *horizonv1.Truncation
}

func (a *assembler) limit(name string) {
	a.truncation.Truncated = true
	if !slices.Contains(a.truncation.LimitsReached, name) {
		a.truncation.LimitsReached = append(a.truncation.LimitsReached, name)
	}
}

// candidate is one item a section may hold, read only if it is kept.
type candidate func(context.Context) (*horizonv1.Resource, error)

// section budgets candidates into a section: each item's long prose
// clipped to the per-item bound, at most the per-section count, and no more
// than the characters left in the whole response. It reads only the items
// it keeps, counts the rest, and returns the kept resources unclipped.
func (a *assembler) section(ctx context.Context, sec horizonv1.ContextSection, found []candidate) (*horizonv1.ContextSectionResult, []*horizonv1.Resource, error) {
	out := &horizonv1.ContextSectionResult{Section: sec, Items: []*horizonv1.ContextItem{}}
	var kept []*horizonv1.Resource
	for i, load := range found {
		if i == a.items {
			out.Omitted = int32(len(found) - i)
			a.limit("max_items_per_section")
			break
		}
		res, err := load(ctx)
		if err != nil {
			return nil, nil, err
		}
		item := &horizonv1.ContextItem{Resource: proto.Clone(res).(*horizonv1.Resource)}
		item.Clipped = clipStrings(item.Resource.ProtoReflect(), "", a.itemChars)
		if len(item.Clipped) > 0 {
			a.limit("max_chars_per_item")
		}
		size := textSize(item.Resource.ProtoReflect())
		if size > a.left {
			out.Omitted = int32(len(found) - i)
			a.limit("max_total_chars")
			a.left = 0
			break
		}
		a.left -= size
		out.Items = append(out.Items, item)
		kept = append(kept, res)
	}
	return out, kept, nil
}

func (a *assembler) records(ctx context.Context, p store.ListRecordKeysParams) ([]candidate, error) {
	var out []candidate
	for {
		keys, err := a.r.q.ListRecordKeys(ctx, p)
		if err != nil {
			return nil, err
		}
		for _, k := range keys {
			id := k.RecordID
			out = append(out, func(ctx context.Context) (*horizonv1.Resource, error) {
				rec, err := a.r.record(ctx, id, a.seq, 0)
				if err != nil {
					return nil, err
				}
				return &horizonv1.Resource{Resource: &horizonv1.Resource_Record{Record: rec}}, nil
			})
		}
		if len(keys) < int(p.PageLimit) {
			return out, nil
		}
		last := keys[len(keys)-1]
		p.AfterID, p.AfterSeq = &last.RecordID, &last.ValidFrom
	}
}

// getter reads one resource of a kind when a section keeps it.
func (a *assembler) getter(k kind, id string) candidate {
	return func(ctx context.Context) (*horizonv1.Resource, error) { return k.get(ctx, a.r, id, a.seq, 0) }
}

// decisions are the scope's current decisions, newest first by commit
// sequence.
func (a *assembler) decisions(ctx context.Context, areas []string, unassigned bool) ([]candidate, error) {
	p := store.ListDecisionKeysParams{Seq: a.seq, AreaIds: areas, Unassigned: unassigned, PageLimit: int64(MaxPageSize)}
	var out []candidate
	for {
		keys, err := a.r.q.ListDecisionKeys(ctx, p)
		if err != nil {
			return nil, err
		}
		for _, k := range keys {
			out = append(out, a.getter(decisionKind{}, k.ID))
		}
		if len(keys) < int(p.PageLimit) {
			return out, nil
		}
		last := keys[len(keys)-1]
		p.AfterID, p.AfterSeq = &last.ID, &last.CreatedSeq
	}
}

// assessments are the latest current assessment, by as-of time, of each
// outcome in the scope, the most recently changed outcome first.
func (a *assembler) assessments(ctx context.Context, outcomes store.ListRecordKeysParams) ([]candidate, error) {
	outcomes.Archived = nil
	var out []candidate
	for {
		keys, err := a.r.q.ListRecordKeys(ctx, outcomes)
		if err != nil {
			return nil, err
		}
		for _, rk := range keys {
			id := rk.RecordID
			latest, err := a.r.q.ListAssessmentKeys(ctx, store.ListAssessmentKeysParams{Seq: a.seq, OutcomeID: &id, PageLimit: 1})
			if err != nil {
				return nil, err
			}
			for _, k := range latest {
				out = append(out, a.getter(assessmentKind{}, k.ID))
			}
		}
		if len(keys) < int(outcomes.PageLimit) {
			return out, nil
		}
		last := keys[len(keys)-1]
		outcomes.AfterID, outcomes.AfterSeq = &last.RecordID, &last.ValidFrom
	}
}

// syntheses are the scope's current synthesis contributions, newest first
// by commit sequence, with their attribution, sources, and what they
// replaced.
func (a *assembler) syntheses(ctx context.Context, areas []string, unassigned bool) ([]candidate, error) {
	p := store.ListContributionKeysParams{Seq: a.seq, AreaIds: areas, Unassigned: unassigned, Kinds: []string{"synthesis"}, PageLimit: int64(MaxPageSize)}
	var out []candidate
	for {
		keys, err := a.r.q.ListContributionKeys(ctx, p)
		if err != nil {
			return nil, err
		}
		for _, k := range keys {
			out = append(out, a.getter(contributionKind{}, k.ID))
		}
		if len(keys) < int(p.PageLimit) {
			break
		}
		last := keys[len(keys)-1]
		p.AfterID, p.AfterSeq = &last.ID, &last.CreatedSeq
	}
	slices.Reverse(out)
	return out, nil
}

// references are the references the sections before cite, in the order
// first cited.
func (a *assembler) references(cited []string) []candidate {
	out := make([]candidate, len(cited))
	for i, id := range cited {
		out[i] = a.getter(referenceKind{}, id)
	}
	return out
}

// changes are the ChangeSets after a cursor up to the snapshot, oldest
// first, as many as a section holds, with the rest counted.
func (a *assembler) changes(ctx context.Context, res *horizonv1.GetContextResponse, after int64) error {
	total, err := a.r.q.CountChangeSetsBetween(ctx, store.CountChangeSetsBetweenParams{After: after, Upto: a.seq})
	if err != nil {
		return err
	}
	rows, err := a.r.q.ListChangeSetsAfter(ctx, store.ListChangeSetsAfterParams{After: after, Head: a.seq, PageSize: int64(a.items)})
	if err != nil {
		return err
	}
	result := &horizonv1.ContextSectionResult{Section: horizonv1.ContextSection_CONTEXT_SECTION_CHANGES, Items: []*horizonv1.ContextItem{}}
	for _, row := range rows {
		cs, err := a.r.changeSet(ctx, row.Seq)
		if err != nil {
			return err
		}
		size := textSize(cs.ProtoReflect())
		if size > a.left {
			a.limit("max_total_chars")
			a.left = 0
			break
		}
		a.left -= size
		res.Changes = append(res.Changes, cs)
	}
	if omitted := int(total) - len(res.Changes); omitted > 0 {
		result.Omitted = int32(omitted)
		if len(res.Changes) == len(rows) {
			a.limit("max_items_per_section")
		}
	}
	res.Sections = append(res.Sections, result)
	return nil
}

// appendCited adds the references a resource cites, once each.
func appendCited(cited []string, res *horizonv1.Resource) []string {
	add := func(id string) {
		if id != "" && !slices.Contains(cited, id) {
			cited = append(cited, id)
		}
	}
	var prov *horizonv1.Provenance
	switch r := res.GetResource().(type) {
	case *horizonv1.Resource_Record:
		prov = r.Record.GetProvenance()
		for _, id := range r.Record.GetCommitment().GetAuthorityBasis().GetReferenceIds() {
			add(id)
		}
	case *horizonv1.Resource_Contribution:
		prov = r.Contribution.GetProvenance()
	case *horizonv1.Resource_Decision:
		prov = r.Decision.GetProvenance()
	case *horizonv1.Resource_Assessment:
		prov = r.Assessment.GetProvenance()
	}
	for _, s := range prov.GetSources() {
		add(s.GetReferenceId())
	}
	return cited
}

// unclippable are the messages a context item never shortens: identity,
// keys, and revision metadata, which are not prose.
var unclippable = map[protoreflect.FullName]bool{
	"horizon.v1.ResourceMeta": true, "horizon.v1.ExternalKey": true, "horizon.v1.ResourceRef": true,
}

// prose reports whether a string field is written text a budget may clip:
// not an ID, a URI, a locator, or a rank.
func prose(f protoreflect.FieldDescriptor) bool {
	name := string(f.Name())
	switch {
	case name == "id" || name == "uri" || name == "rank" || name == "locator" || name == "pinned_version":
		return false
	case strings.HasSuffix(name, "_id") || strings.HasSuffix(name, "_ids"):
		return false
	}
	return true
}

// clipStrings shortens every prose field of m longer than n characters,
// returning the paths it clipped.
func clipStrings(m protoreflect.Message, prefix string, n int) []string {
	if unclippable[m.Descriptor().FullName()] {
		return nil
	}
	var clipped []string
	m.Range(func(f protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if f.Kind() == protoreflect.StringKind && !prose(f) {
			return true
		}
		path := string(f.Name())
		if prefix != "" {
			path = prefix + "." + path
		}
		switch {
		case f.IsList() && f.Message() != nil:
			for i := range v.List().Len() {
				clipped = append(clipped, clipStrings(v.List().Get(i).Message(), fmt.Sprintf("%s[%d]", path, i), n)...)
			}
		case f.IsList() && f.Kind() == protoreflect.StringKind:
			list := m.Mutable(f).List()
			for i := range list.Len() {
				if s := list.Get(i).String(); utf8.RuneCountInString(s) > n {
					list.Set(i, protoreflect.ValueOfString(clip(s, n)))
					clipped = append(clipped, fmt.Sprintf("%s[%d]", path, i))
				}
			}
		case f.Message() != nil && !f.IsMap():
			clipped = append(clipped, clipStrings(m.Mutable(f).Message(), path, n)...)
		case f.Kind() == protoreflect.StringKind:
			if s := v.String(); utf8.RuneCountInString(s) > n {
				m.Set(f, protoreflect.ValueOfString(clip(s, n)))
				clipped = append(clipped, path)
			}
		}
		return true
	})
	slices.Sort(clipped)
	return clipped
}

// textSize is how many characters of text a message carries.
func textSize(m protoreflect.Message) int {
	size := 0
	m.Range(func(f protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case f.IsList() && f.Message() != nil:
			for i := range v.List().Len() {
				size += textSize(v.List().Get(i).Message())
			}
		case f.IsList() && f.Kind() == protoreflect.StringKind:
			for i := range v.List().Len() {
				size += utf8.RuneCountInString(v.List().Get(i).String())
			}
		case f.Message() != nil && !f.IsMap():
			size += textSize(v.Message())
		case f.Kind() == protoreflect.StringKind:
			size += utf8.RuneCountInString(v.String())
		}
		return true
	})
	return size
}
