package domain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/timestamppb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/store"
)

// References (docs/domain-model.md §7) name external sources by an opaque
// URI and locator, which never change. Nothing in the server dereferences
// the URI: a reference to something gone stays readable, and an external
// outage never touches horizon.

const referenceType = horizonv1.ResourceType_RESOURCE_TYPE_REFERENCE

type referenceKind struct{}

func init() {
	kinds[referenceType] = referenceKind{}
	operations["create_reference"] = operation{creates: referenceType, apply: createReference}
	operations["update_reference"] = operation{apply: updateReference}
	operations["archive_reference"] = operation{apply: func(ctx context.Context, p *plan, msg proto.Message) error {
		m := msg.(*horizonv1.ArchiveReferenceMutation)
		return setReferenceArchived(ctx, p, m.GetReferenceId(), m.GetExpectedRevision(), true)
	}}
	operations["restore_reference"] = operation{apply: func(ctx context.Context, p *plan, msg proto.Message) error {
		m := msg.(*horizonv1.RestoreReferenceMutation)
		return setReferenceArchived(ctx, p, m.GetReferenceId(), m.GetExpectedRevision(), false)
	}}
}

// referenceVersion is a stored reference version: every column but the
// search document.
type referenceVersion = store.GetRefVersionAtRow

func (referenceKind) load(ctx context.Context, p *plan, id string) (proto.Message, int64, bool, error) {
	v, err := p.tx.GetCurrentRefVersion(ctx, id)
	if errors.Is(err, store.ErrNoRows) {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	ident, err := p.tx.GetRef(ctx, id)
	if err != nil {
		return nil, 0, false, err
	}
	r, err := referenceFromRows(ctx, p.tx.Queries, referenceVersion(v), ident.Locator)
	if err != nil {
		return nil, 0, false, err
	}
	for _, s := range r.GetProvenance().GetSources() {
		s.ReferenceRevision = 0
	}
	return r, v.Revision, true, nil
}

func referenceFromRows(ctx context.Context, q *store.Queries, v referenceVersion, locator string) (*horizonv1.Reference, error) {
	r := &horizonv1.Reference{
		Id: v.RefID, Uri: v.Uri, Locator: locator, Label: v.Label, TypeHint: v.TypeHint, Excerpt: v.Excerpt,
		PinnedVersion: v.PinnedVersion, Archived: v.Archived,
	}
	if v.SourceTime != nil {
		r.SourceTime = timestamppb.New(*v.SourceTime)
	}
	prov, err := provenanceFromRows(ctx, q, "reference", v.RefID, v.Revision, v.Provenance)
	if err != nil {
		return nil, err
	}
	r.Provenance = prov
	return r, nil
}

// provenanceFromRows reads a stored provenance and its source links back,
// or nil when nothing was asserted.
func provenanceFromRows(ctx context.Context, q *store.Queries, ownerType, ownerID string, revision int64, stored json.RawMessage) (*horizonv1.Provenance, error) {
	prov := &horizonv1.Provenance{}
	if err := loadJSON.Unmarshal(stored, prov); err != nil {
		return nil, fmt.Errorf("domain: stored provenance of %s %s: %w", ownerType, ownerID, err)
	}
	sources, err := sourcesOf(ctx, q, ownerType, ownerID, revision, "provenance")
	if err != nil {
		return nil, err
	}
	prov.Sources = sources
	if proto.Equal(prov, &horizonv1.Provenance{}) {
		return nil, nil
	}
	return prov, nil
}

// provenanceToRows is a provenance's stored JSON, without the sources,
// which are source links.
func provenanceToRows(prov *horizonv1.Provenance) (json.RawMessage, []*horizonv1.SourceAssociation, error) {
	if prov == nil {
		return json.RawMessage(`{}`), nil, nil
	}
	rest := proto.Clone(prov).(*horizonv1.Provenance)
	sources := prov.GetSources()
	rest.Sources = nil
	raw, err := storeJSON.Marshal(rest)
	return raw, sources, err
}

func (referenceKind) identity(ctx context.Context, p *plan, s *staged) error {
	r := s.current.(*horizonv1.Reference)
	return p.tx.InsertRef(ctx, store.InsertRefParams{ID: r.GetId(), Uri: r.GetUri(), Locator: r.GetLocator(), CreatedSeq: p.seq})
}

func (referenceKind) write(ctx context.Context, p *plan, s *staged) error {
	r := s.current.(*horizonv1.Reference)
	if !s.created {
		closed, err := p.tx.CloseRefVersion(ctx, store.CloseRefVersionParams{ValidTo: p.seq, RefID: r.GetId()})
		if err != nil {
			return err
		}
		if closed != 1 {
			return fmt.Errorf("domain: reference %s had %d current versions, not 1", r.GetId(), closed)
		}
	}
	prov, sources, err := provenanceToRows(r.GetProvenance())
	if err != nil {
		return err
	}
	var at *time.Time
	if r.SourceTime != nil {
		t := r.GetSourceTime().AsTime()
		at = &t
	}
	revision := s.revision + 1
	if err := p.tx.InsertRefVersion(ctx, store.InsertRefVersionParams{
		RefID: r.GetId(), Revision: revision, ValidFrom: p.seq, Uri: r.GetUri(), Label: r.GetLabel(), TypeHint: r.GetTypeHint(),
		Excerpt: r.GetExcerpt(), SourceTime: at, PinnedVersion: r.GetPinnedVersion(), Archived: r.GetArchived(), Provenance: prov,
	}); err != nil {
		return err
	}
	return p.writeSources(ctx, "reference", r.GetId(), revision, "provenance", sources)
}

func (referenceKind) get(ctx context.Context, r *reader, id string, seq, rev int64) (*horizonv1.Resource, error) {
	ref, err := r.reference(ctx, id, seq, rev)
	if err != nil {
		return nil, err
	}
	return &horizonv1.Resource{Resource: &horizonv1.Resource_Reference{Reference: ref}}, nil
}

func (r *reader) reference(ctx context.Context, id string, seq, rev int64) (*horizonv1.Reference, error) {
	var v referenceVersion
	var err error
	if rev > 0 {
		var row store.GetRefVersionRow
		row, err = r.q.GetRefVersion(ctx, store.GetRefVersionParams{RefID: id, Revision: rev})
		v = referenceVersion(row)
	} else {
		v, err = r.q.GetRefVersionAt(ctx, store.GetRefVersionAtParams{RefID: id, Seq: seq})
	}
	if err != nil {
		return nil, noRows(err, ref(referenceType, id))
	}
	ident, err := r.q.GetRef(ctx, id)
	if err != nil {
		return nil, err
	}
	out, err := referenceFromRows(ctx, r.q, v, ident.Locator)
	if err != nil {
		return nil, err
	}
	if out.Meta, err = r.meta(ctx, referenceType, id, ident.CreatedSeq, v.Revision, v.ValidFrom); err != nil {
		return nil, err
	}
	if out.ExternalKeys, err = r.externalKeys(ctx, referenceType, id); err != nil {
		return nil, err
	}
	return out, nil
}

func (referenceKind) revisions(ctx context.Context, r *reader, id string, seq int64) ([]revisionAt, error) {
	rows, err := r.q.ListRefRevisions(ctx, store.ListRefRevisionsParams{RefID: id, Seq: seq})
	if err != nil {
		return nil, err
	}
	out := make([]revisionAt, len(rows))
	for i, row := range rows {
		out[i] = revisionAt{revision: row.Revision, seq: row.ValidFrom}
	}
	return out, nil
}

func (referenceKind) links(_ context.Context, _ *reader, res *horizonv1.Resource, _ int64) ([]*horizonv1.Link, error) {
	r := res.GetReference()
	var links []*horizonv1.Link
	for _, src := range r.GetProvenance().GetSources() {
		links = append(links, &horizonv1.Link{
			Kind: &horizonv1.Link_Structural{Structural: horizonv1.StructuralKind_STRUCTURAL_KIND_SOURCE},
			From: ref(referenceType, r.GetId()), To: ref(referenceType, src.GetReferenceId()),
		})
	}
	return links, nil
}

// normalizeReference checks a reference's descriptive fields.
func normalizeReference(r *horizonv1.Reference, path string) error {
	if n := utf8.RuneCountInString(r.GetExcerpt()); n > MaxExcerptChars {
		return limitExceeded("max_excerpt_chars", MaxExcerptChars, "the excerpt is %d characters; a reference keeps at most %d", n, MaxExcerptChars).at(path + ".excerpt")
	}
	if !utf8.ValidString(r.GetUri()) || strings.ContainsAny(r.GetUri(), "\x00") {
		return invalidField(path+".uri", "the URI is not valid text")
	}
	return nil
}

func createReference(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.CreateReferenceMutation)
	in := m.GetReference()
	if in == nil {
		return invalidField("reference", "the mutation carries no reference")
	}
	if strings.TrimSpace(in.GetUri()) == "" {
		return invalidField("reference.uri", "a reference needs a URI")
	}
	if in.GetArchived() {
		return invalidField("reference.archived", "a reference is created visible; archive it once it exists")
	}
	r := &horizonv1.Reference{
		Uri: in.GetUri(), Locator: in.GetLocator(), Label: in.GetLabel(), TypeHint: in.GetTypeHint(), Excerpt: in.GetExcerpt(),
		PinnedVersion: in.GetPinnedVersion(),
	}
	if in.SourceTime != nil {
		r.SourceTime = timestamppb.New(in.GetSourceTime().AsTime().Truncate(time.Microsecond))
	}
	if in.GetProvenance() != nil {
		r.Provenance = proto.Clone(in.GetProvenance()).(*horizonv1.Provenance)
	}
	if err := normalizeReference(r, "reference"); err != nil {
		return err
	}
	if err := p.resolveSources(r.GetProvenance(), "reference.provenance.sources"); err != nil {
		return err
	}
	if err := p.checkSources(ctx, r.GetProvenance().GetSources(), "reference.provenance.sources"); err != nil {
		return err
	}
	if err := p.checkKeys(ctx, referenceType, in.GetExternalKeys(), "reference.external_keys"); err != nil {
		return err
	}
	r.Id = p.newID(referenceType, m.GetAlias())
	p.create(referenceType, r.GetId(), r, in.GetExternalKeys())
	return nil
}

// resolveSources resolves the references a provenance cites, by ID or
// alias.
func (p *plan) resolveSources(prov *horizonv1.Provenance, path string) error {
	for i, src := range prov.GetSources() {
		id, err := p.resolve(src.GetReferenceId(), referenceType, fmt.Sprintf("%s[%d].reference_id", path, i))
		if err != nil {
			return err
		}
		src.ReferenceId, src.ReferenceRevision = id, 0
	}
	return nil
}

// referencePatchFields are the fields an update may name: the descriptive
// ones only, since the URI and locator never change.
var referencePatchFields = map[string]bool{
	"label": false, "type_hint": false, "excerpt": false, "source_time": false, "pinned_version": false, "provenance": false,
}

func updateReference(ctx context.Context, p *plan, msg proto.Message) error {
	m := msg.(*horizonv1.UpdateReferenceMutation)
	s, r, err := p.stageReference(ctx, m.GetReferenceId(), "reference_id")
	if err != nil {
		return err
	}
	if err := p.expect(s, m.GetExpectedRevision()); err != nil {
		return err
	}
	update, clear, err := masks(m.GetUpdateMask().GetPaths(), m.GetClearMask().GetPaths(), referencePatchFields)
	if err != nil {
		return err
	}
	patch := m.GetPatch()
	for _, path := range update {
		switch path {
		case "label":
			r.Label = patch.GetLabel()
		case "type_hint":
			r.TypeHint = patch.GetTypeHint()
		case "excerpt":
			r.Excerpt = patch.GetExcerpt()
		case "pinned_version":
			r.PinnedVersion = patch.GetPinnedVersion()
		case "source_time":
			if patch.SourceTime == nil {
				return invalidField("patch.source_time", "source_time is in update_mask but the patch leaves it unset; name it in clear_mask to clear it")
			}
			r.SourceTime = timestamppb.New(patch.GetSourceTime().AsTime().Truncate(time.Microsecond))
		case "provenance":
			if patch.Provenance == nil {
				return invalidField("patch.provenance", "provenance is in update_mask but the patch leaves it unset; name it in clear_mask to clear it")
			}
			r.Provenance = proto.Clone(patch.GetProvenance()).(*horizonv1.Provenance)
		}
	}
	for _, path := range clear {
		switch path {
		case "label":
			r.Label = ""
		case "type_hint":
			r.TypeHint = ""
		case "excerpt":
			r.Excerpt = ""
		case "pinned_version":
			r.PinnedVersion = ""
		case "source_time":
			r.SourceTime = nil
		case "provenance":
			r.Provenance = nil
		}
	}
	if err := normalizeReference(r, "patch"); err != nil {
		return err
	}
	if err := p.resolveSources(r.GetProvenance(), "patch.provenance.sources"); err != nil {
		return err
	}
	if err := p.checkSources(ctx, r.GetProvenance().GetSources(), "patch.provenance.sources"); err != nil {
		return err
	}
	for _, path := range append(update, clear...) {
		if err := p.claim(s, path, referenceFieldText(r, path)); err != nil {
			return err
		}
	}
	p.touch(s)
	return nil
}

// referenceFieldText is one of a reference's fields as text, for claims.
func referenceFieldText(r *horizonv1.Reference, path string) string {
	m := r.ProtoReflect()
	f := m.Descriptor().Fields().ByName(protoreflect.Name(path))
	if !m.Has(f) {
		return ""
	}
	if f.Message() != nil {
		raw, _ := proto.MarshalOptions{Deterministic: true}.Marshal(m.Get(f).Message().Interface())
		return string(raw)
	}
	return fmt.Sprint(m.Get(f).Interface())
}

func setReferenceArchived(ctx context.Context, p *plan, id string, expected int64, archived bool) error {
	s, r, err := p.stageReference(ctx, id, "reference_id")
	if err != nil {
		return err
	}
	if err := p.expect(s, expected); err != nil {
		return err
	}
	if err := p.claim(s, "archived", fmt.Sprint(archived)); err != nil {
		return err
	}
	r.Archived = archived
	p.touch(s)
	return nil
}

// stageReference stages the reference id names, by ID or alias.
func (p *plan) stageReference(ctx context.Context, id, path string) (*staged, *horizonv1.Reference, error) {
	resolved, err := p.resolve(id, referenceType, path)
	if err != nil {
		return nil, nil, err
	}
	s, err := p.stage(ctx, referenceType, resolved)
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			return nil, nil, e.at(path)
		}
		return nil, nil, err
	}
	return s, s.current.(*horizonv1.Reference), nil
}

// referencePosition is where a page of ListReferences ends.
type referencePosition struct {
	ID         string `json:"i"`
	CreatedSeq int64  `json:"c"`
}

// ListReferences lists stored references by URI, locator, type hint, and
// archive status, oldest first, as of one snapshot. It matches what was
// stored and never consults the URIs' targets.
func (s *Service) ListReferences(ctx context.Context, req *horizonv1.ListReferencesRequest) (*horizonv1.ListReferencesResponse, error) {
	pg, err := paging(req, req.GetPageSize(), req.GetPageToken(), func() (int64, error) { return s.head(ctx) })
	if err != nil {
		return nil, err
	}
	r, err := s.reader(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetUri() != "" && req.GetUriPrefix() != "" {
		return nil, invalidField("uri_prefix", "give an exact uri or a uri_prefix, not both")
	}
	params := store.ListRefKeysParams{Seq: pg.snapshot}
	if v := req.GetUri(); v != "" {
		params.Uri = &v
	}
	if v := req.GetUriPrefix(); v != "" {
		params.UriPrefix = &v
	}
	if v := req.GetLocator(); v != "" {
		params.Locator = &v
	}
	if v := req.GetTypeHint(); v != "" {
		params.TypeHint = &v
	}
	if pg.after != nil {
		var at referencePosition
		if err := json.Unmarshal(pg.after, &at); err != nil || at.ID == "" {
			return nil, newError(horizonv1.ErrorReason_ERROR_REASON_INVALID_PAGE_TOKEN, "the page token is not one horizon issued").at("page_token")
		}
		params.AfterID, params.AfterSeq = &at.ID, &at.CreatedSeq
	}
	res := &horizonv1.ListReferencesResponse{Snapshot: snapshotOf(pg.snapshot), References: []*horizonv1.Reference{}}
	switch req.GetArchive() {
	case horizonv1.ArchiveFilter_ARCHIVE_FILTER_INCLUDE:
	case horizonv1.ArchiveFilter_ARCHIVE_FILTER_ONLY:
		params.Archived = new(true)
	default:
		params.Archived = new(false)
		hidden := params
		hidden.Archived, hidden.AfterID, hidden.AfterSeq, hidden.PageLimit = new(true), nil, nil, 1
		rows, err := r.q.ListRefKeys(ctx, hidden)
		if err != nil {
			return nil, err
		}
		res.ArchivedExcluded = len(rows) > 0
	}
	params.PageLimit = int64(pg.size) + 1
	keys, err := r.q.ListRefKeys(ctx, params)
	if err != nil {
		return nil, err
	}
	if len(keys) > pg.size {
		keys = keys[:pg.size]
		last := keys[len(keys)-1]
		res.NextPageToken = pg.nextAfter(referencePosition{ID: last.ID, CreatedSeq: last.CreatedSeq})
	}
	for _, k := range keys {
		ref, err := r.reference(ctx, k.ID, pg.snapshot, 0)
		if err != nil {
			return nil, err
		}
		res.References = append(res.References, ref)
	}
	return res, nil
}
