package fixtures

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/gen/horizon/v1/horizonv1connect"
	"github.com/steading-ai/horizon/internal/codec"
)

// Summary is what a seed did: the aliases it created, those already
// present as the fixture describes them, and those present but changed
// since, which it leaves as they are.
type Summary struct {
	Created        []string `json:"created"`
	AlreadyPresent []string `json:"already_present"`
	Diverged       []string `json:"diverged"`
}

// item is one fixture resource: its alias, type, the mutation creating it,
// and the content it should have once seeded.
type item struct {
	alias  string
	rtype  horizonv1.ResourceType
	create func(r *resolver) []map[string]any
	expect func(r *resolver) (expectation, error)
	// earlier is the content a story's record has before its story runs,
	// which also counts as unchanged while the record is as created.
	earlier func(r *resolver) (expectation, error)
}

// expectation is the content a fixture gives a resource: the message, and
// the fixture's own keys, which say which of its fields the fixture sets,
// zero values included.
type expectation struct {
	msg  proto.Message
	keys map[string]any
}

// want decodes a fixture-shaped object as the message it describes.
func want(m map[string]any, msg proto.Message) (expectation, error) {
	decoded, err := decode(m, msg)
	if err != nil {
		return expectation{}, err
	}
	// The keys are walked as JSON values, so nested lists are []any
	// whatever Go type built them.
	raw, err := json.Marshal(m)
	if err != nil {
		return expectation{}, err
	}
	var keys map[string]any
	if err := json.Unmarshal(raw, &keys); err != nil {
		return expectation{}, err
	}
	return expectation{msg: decoded, keys: keys}, nil
}

// story is a revision story: a record created in an earlier state, then
// changed by the story's mutations.
type story struct {
	name    string
	record  string
	initial string
	final   string
	items   []item
	// change is the mutation that moves the record to its final state.
	change func(r *resolver, revision int64) map[string]any
}

// resolver maps fixture aliases to server IDs. An alias with no ID yet is
// one the request being built declares, so it is passed through.
type resolver struct {
	ids map[string]string
}

func (r *resolver) id(alias string) string {
	if id, ok := r.ids[alias]; ok {
		return id
	}
	return alias
}

func (r *resolver) all(aliases []string) []string {
	out := make([]string, len(aliases))
	for i, a := range aliases {
		out[i] = r.id(a)
	}
	return out
}

// Seeder seeds a fixture into one instance.
type Seeder struct {
	f   *Fixture
	svc horizonv1connect.HorizonServiceClient
	res *resolver
}

// Seed applies the fixture through ApplyChangeSet in bounded atomic groups.
// It looks every alias up by its external key first, creates only what is
// missing, and reports what it found changed; it never modifies a resource
// without a key in the fixture's namespace, nor one that has one.
func Seed(ctx context.Context, f *Fixture, svc horizonv1connect.HorizonServiceClient) (*Summary, error) {
	s := &Seeder{f: f, svc: svc, res: &resolver{ids: map[string]string{}}}
	sum := &Summary{Created: []string{}, AlreadyPresent: []string{}, Diverged: []string{}}
	groups, stories := s.plan()
	for _, g := range groups {
		if err := s.lookup(ctx, g.items); err != nil {
			return nil, err
		}
	}
	for _, st := range stories {
		if err := s.lookup(ctx, st.items); err != nil {
			return nil, err
		}
	}
	for _, g := range groups {
		if err := s.apply(ctx, g.name, g.items, nil, sum); err != nil {
			return nil, fmt.Errorf("group %s: %w", g.name, err)
		}
	}
	for _, st := range stories {
		if err := s.tell(ctx, st, sum); err != nil {
			return nil, fmt.Errorf("revision story %s: %w", st.name, err)
		}
	}
	for _, l := range []*[]string{&sum.Created, &sum.AlreadyPresent, &sum.Diverged} {
		sort.Strings(*l)
		*l = slices.Compact(*l)
	}
	return sum, nil
}

// lookup finds the server IDs of the items already seeded.
func (s *Seeder) lookup(ctx context.Context, items []item) error {
	for _, it := range items {
		if _, ok := s.res.ids[it.alias]; ok {
			continue
		}
		res, err := s.svc.LookupExternalKey(ctx, &horizonv1.LookupExternalKeyRequest{Type: it.rtype, Namespace: s.f.Namespace, Key: it.alias})
		if connect.CodeOf(err) == connect.CodeNotFound {
			continue
		}
		if err != nil {
			return fmt.Errorf("look up %s: %w", it.alias, err)
		}
		s.res.ids[it.alias] = resourceID(res.GetResource())
	}
	return nil
}

// apply creates a group's missing items in one ChangeSet, with extra
// mutations after them, and checks the present ones against the fixture.
func (s *Seeder) apply(ctx context.Context, name string, items []item, extra []map[string]any, sum *Summary) error {
	var missing []item
	for _, it := range items {
		if _, ok := s.res.ids[it.alias]; !ok {
			missing = append(missing, it)
			continue
		}
		same, err := s.matches(ctx, it)
		if err != nil {
			return err
		}
		if same {
			sum.AlreadyPresent = append(sum.AlreadyPresent, it.alias)
		} else {
			sum.Diverged = append(sum.Diverged, it.alias)
		}
	}
	if len(missing) == 0 && len(extra) == 0 {
		return nil
	}
	var mutations []map[string]any
	var aliases []string
	for _, it := range missing {
		mutations = append(mutations, it.create(s.res)...)
		aliases = append(aliases, it.alias)
	}
	mutations = append(mutations, extra...)
	// The key names the group, and, when only part of it is missing, what
	// this request creates, so a rerun replays exactly the same request.
	key := fmt.Sprintf("%s/v%d/%s", s.f.Namespace, s.f.Version, name)
	if len(missing) < len(items) {
		sum := sha256.Sum256([]byte(strings.Join(aliases, "\x00")))
		key += "/" + hex.EncodeToString(sum[:8])
	}
	raw, err := json.Marshal(map[string]any{"idempotency_key": key, "rationale": "Seed the fictional demo: " + name + ".", "mutations": mutations})
	if err != nil {
		return err
	}
	req := &horizonv1.ApplyChangeSetRequest{}
	if err := codec.Unmarshal(raw, req); err != nil {
		return fmt.Errorf("build the request: %w", err)
	}
	res, err := s.svc.ApplyChangeSet(ctx, req)
	if err != nil {
		return err
	}
	for _, m := range res.GetResult().GetAliases() {
		s.res.ids[m.GetAlias()] = m.GetResource().GetId()
	}
	sum.Created = append(sum.Created, aliases...)
	return nil
}

// tell performs a revision story while its record is still as the seed
// created it, in its earlier state at its first revision; a record already
// in its final state is present, and any other has diverged.
func (s *Seeder) tell(ctx context.Context, st story, sum *Summary) error {
	id, ok := s.res.ids[st.record]
	if !ok {
		return fmt.Errorf("record %s was not seeded", st.record)
	}
	got, err := s.svc.GetResource(ctx, &horizonv1.GetResourceRequest{Selector: &horizonv1.GetResourceRequest_Ref{Ref: &horizonv1.ResourceRef{Type: horizonv1.ResourceType_RESOURCE_TYPE_RECORD, Id: id}}})
	if err != nil {
		return err
	}
	rec := got.GetResource().GetRecord()
	untold := stateOf(rec) == st.initial && rec.GetMeta().GetRevision() == 1
	for _, it := range st.items {
		if _, present := s.res.ids[it.alias]; present && untold {
			untold = false
		}
	}
	switch {
	case untold:
		if err := s.apply(ctx, st.name, st.items, []map[string]any{st.change(s.res, rec.GetMeta().GetRevision())}, sum); err != nil {
			return err
		}
		sum.Created = append(sum.Created, st.name)
		return nil
	case stateOf(rec) == st.final:
		sum.AlreadyPresent = append(sum.AlreadyPresent, st.name)
		return s.apply(ctx, st.name, st.items, nil, sum)
	}
	sum.Diverged = append(sum.Diverged, st.record)
	return nil
}

// matches reports whether a present item still has the content the fixture
// gives it. Only the fields the fixture sets are compared, so defaults the
// server fills, and what it owns, never count as a change.
func (s *Seeder) matches(ctx context.Context, it item) (bool, error) {
	w, err := it.expect(s.res)
	if err != nil {
		return false, err
	}
	got, err := s.svc.GetResource(ctx, &horizonv1.GetResourceRequest{Selector: &horizonv1.GetResourceRequest_Ref{Ref: &horizonv1.ResourceRef{Type: it.rtype, Id: s.res.ids[it.alias]}}})
	if err != nil {
		return false, err
	}
	actual := inner(got.GetResource())
	if w.msg.ProtoReflect().Descriptor() != actual.ProtoReflect().Descriptor() {
		return false, fmt.Errorf("%s is a %s, not a %s", it.alias, actual.ProtoReflect().Descriptor().Name(), w.msg.ProtoReflect().Descriptor().Name())
	}
	if rel, ok := w.msg.(*horizonv1.Relation); ok && rel.GetKind() == horizonv1.RelationKind_RELATION_KIND_RELATES_TO {
		// A symmetric link is stored as its canonical pair.
		a := actual.(*horizonv1.Relation)
		if proto.Equal(rel.GetSource(), a.GetTarget()) && proto.Equal(rel.GetTarget(), a.GetSource()) {
			rel.Source, rel.Target = rel.Target, rel.Source
			w.keys["source"], w.keys["target"] = w.keys["target"], w.keys["source"]
		}
	}
	if covers(w.keys, w.msg.ProtoReflect(), actual.ProtoReflect()) {
		return true, nil
	}
	if it.earlier != nil && got.GetResource().GetRecord().GetMeta().GetRevision() == 1 {
		before, err := it.earlier(s.res)
		if err != nil {
			return false, err
		}
		return covers(before.keys, before.msg.ProtoReflect(), actual.ProtoReflect()), nil
	}
	return false, nil
}

// covers reports whether got has every field the fixture's keys name as
// want has it: zero values, empty lists, and absences included. Fields the
// fixture does not name, which the server fills or owns, are not compared.
func covers(keys map[string]any, want, got protoreflect.Message) bool {
	for key, v := range keys {
		f := want.Descriptor().Fields().ByName(protoreflect.Name(key))
		if f == nil {
			// want decoded these keys strictly, so this cannot happen;
			// never let a key go uncompared.
			return false
		}
		switch {
		case v == nil:
			if got.Has(f) {
				return false
			}
		case f.IsList():
			wl, gl := want.Get(f).List(), got.Get(f).List()
			if wl.Len() != gl.Len() {
				return false
			}
			items, _ := v.([]any)
			for i := range wl.Len() {
				if f.Message() == nil {
					if !wl.Get(i).Equal(gl.Get(i)) {
						return false
					}
					continue
				}
				sub, ok := itemAt(items, i).(map[string]any)
				if !ok {
					if !proto.Equal(wl.Get(i).Message().Interface(), gl.Get(i).Message().Interface()) {
						return false
					}
					continue
				}
				if !covers(sub, wl.Get(i).Message(), gl.Get(i).Message()) {
					return false
				}
			}
		case f.Message() != nil:
			if want.Has(f) != got.Has(f) {
				return false
			}
			if sub, ok := v.(map[string]any); ok {
				if !covers(sub, want.Get(f).Message(), got.Get(f).Message()) {
					return false
				}
			} else if !proto.Equal(want.Get(f).Message().Interface(), got.Get(f).Message().Interface()) {
				return false
			}
		default:
			if !want.Get(f).Equal(got.Get(f)) {
				return false
			}
		}
	}
	return true
}

func itemAt(items []any, i int) any {
	if i < len(items) {
		return items[i]
	}
	return nil
}

// inner is the resource a Resource holds.
func inner(r *horizonv1.Resource) proto.Message {
	m := r.ProtoReflect()
	f := m.WhichOneof(m.Descriptor().Oneofs().ByName("resource"))
	if f == nil {
		return r
	}
	return m.Get(f).Message().Interface()
}

func resourceID(r *horizonv1.Resource) string {
	m := inner(r).ProtoReflect()
	return m.Get(m.Descriptor().Fields().ByName("id")).String()
}

// stateOf is a record's state, by its short name.
func stateOf(r *horizonv1.Record) string {
	m := r.ProtoReflect()
	f := m.WhichOneof(m.Descriptor().Oneofs().ByName("payload"))
	if f == nil {
		return ""
	}
	p := m.Get(f).Message()
	sf := p.Descriptor().Fields().ByName("state")
	return codec.Short(sf.Enum(), string(sf.Enum().Values().ByNumber(p.Get(sf).Enum()).Name()))
}

// decode is a fixture-shaped JSON object as a contract message.
func decode[M proto.Message](v any, m M) (M, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return m, err
	}
	if err := codec.Unmarshal(raw, m); err != nil {
		return m, err
	}
	return m, nil
}

// clone deep-copies a fixture JSON object.
func clone(v map[string]any) map[string]any {
	raw, _ := json.Marshal(v)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func sorted(ids []string) []string {
	out := slices.Clone(ids)
	slices.Sort(out)
	return out
}
