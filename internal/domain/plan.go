package domain

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/timestamppb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/store"
	"github.com/steading-ai/horizon/internal/ulid"
)

// The ChangeSet engine (docs/api.md §4). Every mutation, standalone or
// inside ApplyChangeSet, runs here: under the writer lock, the receipt is
// checked first, then each mutation stages its change against the initial
// committed state, the resource types' validators judge the final state,
// and only then is anything written: one new revision per changed
// resource, the ChangeSet, and the receipt, in one transaction.

// kind is what the engine and the generic reads need of one resource type.
// Each type registers one in kinds.
type kind interface {
	// load stages the current committed version of id and its revision;
	// found is false when there is none.
	load(ctx context.Context, p *plan, id string) (msg proto.Message, revision int64, found bool, err error)
	// identity writes what never changes of a resource this ChangeSet
	// creates. Every created identity is written before any version, so a
	// version may refer to a resource created later in the same ChangeSet.
	identity(ctx context.Context, p *plan, s *staged) error
	// write persists the staged resource's new revision at the plan's
	// sequence.
	write(ctx context.Context, p *plan, s *staged) error
	// get reads the canonical resource as of seq, or at revision rev when
	// rev is positive.
	get(ctx context.Context, r *reader, id string, seq, rev int64) (*horizonv1.Resource, error)
	// revisions lists the revisions committed at or below seq, newest
	// first.
	revisions(ctx context.Context, r *reader, id string, seq int64) ([]revisionAt, error)
	// links are the resource's structural links as of seq.
	links(ctx context.Context, r *reader, res *horizonv1.Resource, seq int64) ([]*horizonv1.Link, error)
}

// revisionAt is one revision and the changeset that wrote it.
type revisionAt struct {
	revision int64
	seq      int64
}

var kinds = map[horizonv1.ResourceType]kind{}

// operation is one kind of Mutation.
type operation struct {
	// creates is the resource type an alias on this operation names, or
	// unspecified for an operation that declares none.
	creates horizonv1.ResourceType
	// apply stages the mutation.
	apply func(ctx context.Context, p *plan, msg proto.Message) error
}

var operations = map[protoreflect.Name]operation{}

// validator judges the final staged state of a ChangeSet.
type validator func(ctx context.Context, p *plan) error

// validators run in registration order, after every mutation is staged.
var validators []validator

type resKey struct {
	t  horizonv1.ResourceType
	id string
}

// staged is one resource a ChangeSet touches: its committed state before
// the ChangeSet, and the state the ChangeSet would leave it in.
type staged struct {
	ref *horizonv1.ResourceRef
	// initial is the committed state; nil for a resource this ChangeSet
	// creates.
	initial proto.Message
	// current is the state after the mutations so far.
	current proto.Message
	// revision is the committed revision; 0 for a created resource.
	revision int64
	created  bool
	touched  bool
	// indexes are the mutations that touched it, in order, and names
	// their operations.
	indexes []int32
	names   []string
	// operation is the name of the first mutation that touched it.
	operation string
	// reason is why a mutation that touched it says it was made, kept on
	// the revision's ChangeSet entry.
	reason string
	// claims are the aspects mutations set, and to what, so two mutations
	// of one ChangeSet cannot set one aspect differently.
	claims map[string]string
	// keys are the external keys a created resource is given.
	keys []*horizonv1.ExternalKey
}

func (s *staged) changed() bool {
	return s.touched && (s.created || !proto.Equal(s.initial, s.current))
}

// plan is one ChangeSet being applied or validated.
type plan struct {
	svc    *Service
	tx     store.Tx
	caller Caller
	// seq is the sequence the ChangeSet will commit at; head is the last
	// committed one, which the initial state is read at.
	seq, head int64

	aliases map[string]*horizonv1.ResourceRef
	// allocationKeys are the external keys this ChangeSet gives allocations,
	// to the allocation each names, since allocations are not staged.
	allocationKeys map[[2]string]string
	// scopesLoaded are the placement scopes whose committed placements are
	// staged, by scope key.
	scopesLoaded map[string]bool
	// links are the source links the commit writes once every version is.
	links []store.InsertSourceLinkParams
	// swapped are the relates_to relations stored with their endpoints
	// reversed, as their canonical pair, so errors name the caller's sides.
	swapped     map[string]bool
	aliasOrder  []string
	staged      map[resKey]*staged
	order       []resKey
	index       int
	opName      string
	areasLoaded bool
}

// ChangeRequest is one mutation request, standalone or a ChangeSet.
type ChangeRequest struct {
	// Procedure is the RPC, such as CreateArea; receipts are scoped to it.
	Procedure string
	// Key is the idempotency key.
	Key string
	// Request is the whole request message, which the receipt is bound to.
	Request proto.Message
	// Rationale and Sources are recorded on the ChangeSet.
	Rationale     string
	Sources       []*horizonv1.SourceAssociation
	Preconditions []*horizonv1.Precondition
	Mutations     []*horizonv1.Mutation
	// Response returns a new, empty response message, whose result field
	// the engine fills.
	Response func() proto.Message
}

// Mutate applies a mutation request: an exact replay returns the stored
// response, a request that changes nothing returns changed false, and
// anything else commits atomically or not at all.
func (s *Service) Mutate(ctx context.Context, caller Caller, r ChangeRequest) (proto.Message, error) {
	if r.Key == "" {
		return nil, invalidField("idempotency_key", "an idempotency key is required: mint one per intended action, and reuse it to retry")
	}
	if err := checkSize(r.Mutations); err != nil {
		return nil, err
	}
	hash, err := requestHash(r.Procedure, r.Request)
	if err != nil {
		return nil, err
	}
	if err := s.loadInstance(ctx); err != nil {
		return nil, err
	}
	var out proto.Message
	err = s.store.WithWriteTx(ctx, func(ctx context.Context, tx store.Tx, seq int64) error {
		receipt, err := tx.GetReceipt(ctx, store.GetReceiptParams{PrincipalID: caller.PrincipalID, Procedure: r.Procedure, Key: r.Key})
		switch {
		case err == nil:
			if string(receipt.RequestHash) != string(hash) {
				return newError(horizonv1.ErrorReason_ERROR_REASON_IDEMPOTENCY_KEY_REUSED,
					"idempotency key %q was already used for a different %s request; mint a new key for a new intended action", r.Key, r.Procedure).at("idempotency_key")
			}
			out, err = decodeResponse(r.Response, receipt.Response)
			return err
		case !errors.Is(err, store.ErrNoRows):
			return err
		}

		p, err := s.newPlan(ctx, tx, caller, seq)
		if err != nil {
			return err
		}
		if err := p.run(ctx, r); err != nil {
			return err
		}
		result, err := p.commit(ctx, r)
		if err != nil {
			return err
		}
		res := r.Response()
		setResult(res, result)
		encoded, err := proto.MarshalOptions{Deterministic: true}.Marshal(res)
		if err != nil {
			return err
		}
		var receiptSeq *int64
		if result.GetChanged() {
			receiptSeq = &seq
		}
		if err := tx.InsertReceipt(ctx, store.InsertReceiptParams{
			PrincipalID: caller.PrincipalID, Procedure: r.Procedure, Key: r.Key,
			RequestHash: hash, Response: encoded, Seq: receiptSeq,
		}); err != nil {
			return err
		}
		out, err = decodeResponse(r.Response, encoded)
		return err
	})
	return out, err
}

// Validate runs a ChangeSet's checks without writing anything, taking the
// writer lock, or claiming a key. It returns the first violation, exactly
// as Mutate would report it, or nil when the ChangeSet would apply now.
func (s *Service) Validate(ctx context.Context, caller Caller, r ChangeRequest) (*horizonv1.ErrorDetail, error) {
	if err := checkSize(r.Mutations); err != nil {
		return violationOf(err)
	}
	if err := s.loadInstance(ctx); err != nil {
		return nil, err
	}
	var violation *horizonv1.ErrorDetail
	err := s.store.WithTx(ctx, func(ctx context.Context, tx store.Tx) error {
		head, err := tx.HeadSeq(ctx)
		if err != nil {
			return err
		}
		p, err := s.newPlan(ctx, tx, caller, head+1)
		if err != nil {
			return err
		}
		violation, err = violationOf(p.run(ctx, r))
		return err
	})
	return violation, err
}

func violationOf(err error) (*horizonv1.ErrorDetail, error) {
	var e *Error
	if errors.As(err, &e) {
		return e.Detail, nil
	}
	return nil, err
}

func checkSize(mutations []*horizonv1.Mutation) error {
	if len(mutations) == 0 {
		return invalidField("mutations", "a ChangeSet needs at least one mutation")
	}
	if len(mutations) > MaxChangeSetMutations {
		return limitExceeded("max_changeset_mutations", MaxChangeSetMutations,
			"a ChangeSet holds at most %d mutations, not %d; split independent work into several", MaxChangeSetMutations, len(mutations)).at("mutations")
	}
	return nil
}

// requestHash binds a receipt to the canonical request: its deterministic
// encoding, in which field presence, mask paths, operation order, and
// source references all count.
func requestHash(procedure string, req proto.Message) ([]byte, error) {
	raw, err := proto.MarshalOptions{Deterministic: true}.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("domain: encode request: %w", err)
	}
	h := sha256.New()
	h.Write([]byte(procedure))
	h.Write([]byte{0})
	h.Write(raw)
	return h.Sum(nil), nil
}

func decodeResponse(newResponse func() proto.Message, raw []byte) (proto.Message, error) {
	res := newResponse()
	if err := proto.Unmarshal(raw, res); err != nil {
		return nil, fmt.Errorf("domain: decode stored response: %w", err)
	}
	return res, nil
}

// setResult fills a response's result field.
func setResult(res proto.Message, result *horizonv1.MutationResult) {
	r := res.ProtoReflect()
	r.Set(r.Descriptor().Fields().ByName("result"), protoreflect.ValueOfMessage(result.ProtoReflect()))
}

func (s *Service) newPlan(ctx context.Context, tx store.Tx, caller Caller, seq int64) (*plan, error) {
	head, err := tx.HeadSeq(ctx)
	if err != nil {
		return nil, err
	}
	return &plan{
		svc: s, tx: tx, caller: caller, seq: seq, head: head,
		aliases: map[string]*horizonv1.ResourceRef{}, staged: map[resKey]*staged{},
	}, nil
}

// run stages every mutation and validates the final state.
func (p *plan) run(ctx context.Context, r ChangeRequest) error {
	if err := p.declareAliases(r.Mutations); err != nil {
		return err
	}
	for i, m := range r.Mutations {
		name, msg, op, err := operationOf(m)
		if err != nil {
			return atMutation(err, i, "")
		}
		p.index, p.opName = i, string(name)
		if err := op.apply(ctx, p, msg); err != nil {
			return atMutation(err, i, string(name))
		}
	}
	p.index, p.opName = -1, ""
	if err := p.checkPreconditions(ctx, r.Preconditions); err != nil {
		return err
	}
	for _, v := range validators {
		if err := v(ctx, p); err != nil {
			return err
		}
	}
	return p.checkSources(ctx, r.Sources, "sources")
}

func operationOf(m *horizonv1.Mutation) (protoreflect.Name, proto.Message, operation, error) {
	r := m.ProtoReflect()
	field := r.WhichOneof(r.Descriptor().Oneofs().ByName("operation"))
	if field == nil {
		return "", nil, operation{}, invalidField("operation", "the mutation names no operation")
	}
	op, ok := operations[field.Name()]
	if !ok {
		return "", nil, operation{}, newError(horizonv1.ErrorReason_ERROR_REASON_INVALID_FIELD,
			"%s is not available on this server yet", field.Name()).at(string(field.Name()))
	}
	return field.Name(), r.Get(field).Message().Interface(), op, nil
}

// declareAliases assigns an ID to every alias a creation declares, before
// any mutation runs, so any mutation may name any alias.
func (p *plan) declareAliases(mutations []*horizonv1.Mutation) error {
	for i, m := range mutations {
		name, msg, op, err := operationOf(m)
		if err != nil {
			return atMutation(err, i, "")
		}
		f := msg.ProtoReflect().Descriptor().Fields().ByName("alias")
		if f == nil || op.creates == horizonv1.ResourceType_RESOURCE_TYPE_UNSPECIFIED {
			continue
		}
		alias := msg.ProtoReflect().Get(f).String()
		if alias == "" {
			continue
		}
		const path = "alias"
		switch {
		case ulid.Valid(alias):
			return atMutation(invalidAlias(path, "alias %q has the shape of an ID; an alias names a resource this request creates", alias), i, string(name))
		case !aliasPattern.MatchString(alias):
			return atMutation(invalidAlias(path, "alias %q is not 1 to 64 letters, digits, dots, colons, underscores, or hyphens", alias), i, string(name))
		case p.aliases[alias] != nil:
			return atMutation(invalidAlias(path, "alias %q is declared twice", alias), i, string(name))
		}
		p.aliases[alias] = ref(op.creates, ulid.New())
		p.aliasOrder = append(p.aliasOrder, alias)
	}
	return nil
}

// newID is the ID a creation's resource gets: its alias's, or a fresh one.
func (p *plan) newID(t horizonv1.ResourceType, alias string) string {
	if a := p.aliases[alias]; alias != "" && a != nil && a.GetType() == t {
		return a.GetId()
	}
	return ulid.New()
}

// resolve reads an ID field: a declared alias of the expected type, or an
// ID.
func (p *plan) resolve(id string, t horizonv1.ResourceType, path string) (string, error) {
	if a := p.aliases[id]; a != nil {
		if t != horizonv1.ResourceType_RESOURCE_TYPE_UNSPECIFIED && a.GetType() != t {
			return "", invalidAlias(path, "alias %q names a %s, not a %s", id, typeName(a.GetType()), typeName(t))
		}
		return a.GetId(), nil
	}
	if ulid.Valid(id) {
		return id, nil
	}
	if id == "" {
		return "", invalidField(path, "an ID is required")
	}
	return "", invalidAlias(path, "%q is neither an ID nor an alias this request declares", id)
}

// stage returns the resource's staged entry, loading its committed state
// the first time.
func (p *plan) stage(ctx context.Context, t horizonv1.ResourceType, id string) (*staged, error) {
	k := resKey{t, id}
	if s := p.staged[k]; s != nil {
		return s, nil
	}
	msg, revision, found, err := kinds[t].load(ctx, p, id)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, notFound(ref(t, id))
	}
	s := &staged{ref: ref(t, id), initial: msg, current: proto.Clone(msg), revision: revision, claims: map[string]string{}}
	p.staged[k] = s
	return s, nil
}

// put stages a loaded resource without touching it, for a validator that
// needs to see it, such as an area's siblings.
func (p *plan) put(t horizonv1.ResourceType, id string, msg proto.Message, revision int64) {
	k := resKey{t, id}
	if p.staged[k] == nil {
		p.staged[k] = &staged{ref: ref(t, id), initial: msg, current: proto.Clone(msg), revision: revision, claims: map[string]string{}}
	}
}

// create stages a resource this ChangeSet creates.
func (p *plan) create(t horizonv1.ResourceType, id string, msg proto.Message, keys []*horizonv1.ExternalKey) *staged {
	s := &staged{ref: ref(t, id), current: msg, created: true, claims: map[string]string{}, keys: keys}
	p.staged[resKey{t, id}] = s
	p.touch(s)
	return s
}

// touch records that the current mutation changes s.
func (p *plan) touch(s *staged) {
	if !s.touched {
		s.touched = true
		s.operation = p.opName
		p.order = append(p.order, resKey{s.ref.GetType(), s.ref.GetId()})
	}
	if i := int32(p.index); !slices.Contains(s.indexes, i) {
		s.indexes = append(s.indexes, i)
		s.names = append(s.names, p.opName)
	}
}

// first is the mutation that first touched s, as for its creation: its
// index and operation name.
func (s *staged) first() (int, string) {
	return int(s.indexes[0]), s.names[0]
}

// last is the latest mutation to touch s, for an error about its final
// state: its index and operation name.
func (s *staged) last() (int, string) {
	n := len(s.indexes) - 1
	return int(s.indexes[n]), s.names[n]
}

// expect checks a mutation's expected revision against the resource's
// committed revision before the ChangeSet: 0 for one it creates.
func (p *plan) expect(s *staged, expected int64) error {
	if s.revision != expected {
		return revisionConflict(s.ref, expected, s.revision).at("expected_revision")
	}
	return nil
}

// claim records that the current mutation sets an aspect of s to value; a
// second mutation setting it to something else is a conflict.
func (p *plan) claim(s *staged, aspect, value string) error {
	if prior, ok := s.claims[aspect]; ok && prior != value {
		return newError(horizonv1.ErrorReason_ERROR_REASON_CONFLICTING_MUTATIONS,
			"two mutations set the %s of %s %s differently", aspect, typeName(s.ref.GetType()), s.ref.GetId()).on(s.ref)
	}
	s.claims[aspect] = value
	return nil
}

// checkPreconditions checks facts about resources the ChangeSet does not
// write, against the committed state.
func (p *plan) checkPreconditions(ctx context.Context, preconditions []*horizonv1.Precondition) error {
	for i, pc := range preconditions {
		path := fmt.Sprintf("preconditions[%d]", i)
		switch c := pc.GetCondition().(type) {
		case *horizonv1.Precondition_Revision:
			r := c.Revision.GetResource()
			if kinds[r.GetType()] == nil {
				return invalidField(path+".revision.resource.type", "%s is not a resource type this server holds yet", typeName(r.GetType()))
			}
			id, err := p.resolve(r.GetId(), r.GetType(), path+".revision.resource.id")
			if err != nil {
				return err
			}
			s, err := p.stage(ctx, r.GetType(), id)
			if err != nil {
				return err
			}
			if err := p.expect(s, c.Revision.GetRevision()); err != nil {
				return err.(*Error).at(path + ".revision.revision")
			}
		case *horizonv1.Precondition_ExternalKeyAbsent:
			k := c.ExternalKeyAbsent
			if held, err := p.externalKeyHolder(ctx, k.GetType(), k.GetKey()); err != nil {
				return err
			} else if held != "" {
				return duplicateKey(k.GetType(), k.GetKey(), held).at(path)
			}
		default:
			return invalidField(path, "the precondition names no condition")
		}
	}
	return nil
}

func duplicateKey(t horizonv1.ResourceType, k *horizonv1.ExternalKey, holder string) *Error {
	return newError(horizonv1.ErrorReason_ERROR_REASON_DUPLICATE_EXTERNAL_KEY,
		"external key %s/%s is already held by %s %s", k.GetNamespace(), k.GetKey(), typeName(t), holder).on(ref(t, holder))
}

// externalKeyHolder is the resource holding a key, committed or created in
// this ChangeSet, or empty.
func (p *plan) externalKeyHolder(ctx context.Context, t horizonv1.ResourceType, k *horizonv1.ExternalKey) (string, error) {
	for _, s := range p.staged {
		if s.created && s.ref.GetType() == t {
			for _, own := range s.keys {
				if own.GetNamespace() == k.GetNamespace() && own.GetKey() == k.GetKey() {
					return s.ref.GetId(), nil
				}
			}
		}
	}
	row, err := p.tx.LookupExternalKey(ctx, store.LookupExternalKeyParams{
		ResourceType: typeName(t), Namespace: k.GetNamespace(), Key: k.GetKey(), Seq: p.head,
	})
	if errors.Is(err, store.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return row.ResourceID, nil
}

// checkKeys validates a creation's external keys: well formed, unique in
// the request, and held by nothing else of the type.
func (p *plan) checkKeys(ctx context.Context, t horizonv1.ResourceType, keys []*horizonv1.ExternalKey, path string) error {
	seen := map[[2]string]bool{}
	for i, k := range keys {
		at := fmt.Sprintf("%s[%d]", path, i)
		if k.GetNamespace() == "" || k.GetKey() == "" {
			return invalidField(at, "an external key needs a namespace and a key")
		}
		pair := [2]string{k.GetNamespace(), k.GetKey()}
		if seen[pair] {
			return invalidField(at, "external key %s/%s is given twice", k.GetNamespace(), k.GetKey())
		}
		seen[pair] = true
		holder, err := p.externalKeyHolder(ctx, t, k)
		if err != nil {
			return err
		}
		if holder != "" {
			return duplicateKey(t, k, holder).at(at)
		}
	}
	return nil
}

// checkSources checks that every cited reference exists.
func (p *plan) checkSources(ctx context.Context, sources []*horizonv1.SourceAssociation, path string) error {
	for i, src := range sources {
		at := fmt.Sprintf("%s[%d].reference_id", path, i)
		id, err := p.resolve(src.GetReferenceId(), horizonv1.ResourceType_RESOURCE_TYPE_REFERENCE, at)
		if err != nil {
			return err
		}
		if _, err := p.referenceRevision(ctx, id); err != nil {
			var e *Error
			if errors.As(err, &e) {
				return e.at(at)
			}
			return err
		}
	}
	return nil
}

// referenceRevision is the revision a reference will have once this
// ChangeSet commits: its committed revision, or its new one when this
// ChangeSet creates or revises it.
func (p *plan) referenceRevision(ctx context.Context, id string) (int64, error) {
	if s := p.staged[resKey{horizonv1.ResourceType_RESOURCE_TYPE_REFERENCE, id}]; s != nil {
		if s.changed() {
			return s.revision + 1, nil
		}
		return s.revision, nil
	}
	// A reference a later mutation creates, by an alias the request
	// declared, exists once the ChangeSet applies, at its first revision.
	for _, declared := range p.aliases {
		if declared.GetType() == horizonv1.ResourceType_RESOURCE_TYPE_REFERENCE && declared.GetId() == id {
			return 1, nil
		}
	}
	rev, err := p.tx.CurrentRefRevision(ctx, id)
	if errors.Is(err, store.ErrNoRows) {
		return 0, notFound(ref(horizonv1.ResourceType_RESOURCE_TYPE_REFERENCE, id))
	}
	return rev, err
}

// writeSources records source associations for an owner's revision.
func (p *plan) writeSources(ctx context.Context, ownerType, ownerID string, revision int64, role string, sources []*horizonv1.SourceAssociation) error {
	for i, src := range sources {
		id, err := p.resolve(src.GetReferenceId(), horizonv1.ResourceType_RESOURCE_TYPE_REFERENCE, "sources")
		if err != nil {
			return err
		}
		rev, err := p.referenceRevision(ctx, id)
		if err != nil {
			return err
		}
		var at *time.Time
		if src.SourceTime != nil {
			t := src.GetSourceTime().AsTime()
			at = &t
		}
		// The cited reference version may be one this ChangeSet writes
		// later, so the link waits until every version is written.
		p.links = append(p.links, store.InsertSourceLinkParams{
			OwnerType: ownerType, OwnerID: ownerID, OwnerRevision: revision, Role: role, Ordinal: int64(i),
			RefID: id, RefRevision: rev, Locator: src.GetLocator(), SourceTime: at,
		})
	}
	return nil
}

// commit writes every changed resource, the ChangeSet, and its entries, and
// returns the result. A ChangeSet that changes nothing writes nothing.
func (p *plan) commit(ctx context.Context, r ChangeRequest) (*horizonv1.MutationResult, error) {
	var changed []*staged
	for _, k := range p.order {
		if s := p.staged[k]; s.changed() {
			changed = append(changed, s)
		}
	}
	result := &horizonv1.MutationResult{Changed: len(changed) > 0}
	readAt := p.head
	if result.Changed {
		id := ulid.New()
		client := p.caller.Client
		kind := ""
		if client.GetKind() != horizonv1.ClientKind_CLIENT_KIND_UNSPECIFIED {
			kind = codec.EnumName(client.GetKind())
		}
		if _, err := p.tx.InsertChangeSet(ctx, store.InsertChangeSetParams{
			Seq: p.seq, ID: id, PrincipalID: p.caller.PrincipalID, IdentityScheme: p.caller.IdentityScheme,
			ClientKind: kind, ClientLabel: client.GetLabel(), Rationale: r.Rationale, Procedure: r.Procedure,
		}); err != nil {
			return nil, err
		}
		if err := p.writeSources(ctx, "changeset", id, 0, "provenance", r.Sources); err != nil {
			return nil, err
		}
		// A type in writtenLast cites what other created resources write,
		// so its rows come after theirs, identities and versions alike.
		created := slices.Concat(
			slices.DeleteFunc(slices.Clone(changed), func(s *staged) bool { return !s.created || writtenLast[s.ref.GetType()] }),
			slices.DeleteFunc(slices.Clone(changed), func(s *staged) bool { return !s.created || !writtenLast[s.ref.GetType()] }),
		)
		for _, s := range created {
			if err := kinds[s.ref.GetType()].identity(ctx, p, s); err != nil {
				return nil, atMutation(err, int(s.indexes[0]), s.operation)
			}
			if err := p.writeKeys(ctx, s); err != nil {
				return nil, atMutation(err, int(s.indexes[0]), s.operation)
			}
		}
		// New versions of existing resources go first, so a version a
		// ChangeSet closes is closed before any created resource takes its
		// place: a link removed and added again, in either order, never
		// holds two active versions at once.
		writes := slices.Concat(slices.DeleteFunc(slices.Clone(changed), func(s *staged) bool { return s.created }), created)
		for _, s := range writes {
			if err := kinds[s.ref.GetType()].write(ctx, p, s); err != nil {
				return nil, atMutation(err, int(s.indexes[0]), s.operation)
			}
			if commitHook != nil {
				if err := commitHook(ctx); err != nil {
					return nil, err
				}
			}
		}
		for _, link := range p.links {
			if err := p.tx.InsertSourceLink(ctx, link); err != nil {
				return nil, err
			}
		}
		for ordinal, s := range changed {
			if err := p.tx.InsertChangeSetEntry(ctx, store.InsertChangeSetEntryParams{
				Seq: p.seq, Ordinal: int64(ordinal), MutationIndex: int64(s.indexes[0]), Mutation: s.operation,
				ResourceType: typeName(s.ref.GetType()), ResourceID: s.ref.GetId(), Revision: s.revision + 1,
				Reason: s.reason,
			}); err != nil {
				return nil, err
			}
		}
		result.ChangesetId = id
		result.Cursor = p.seq
		readAt = p.seq
	} else {
		result.Cursor = p.head
	}
	rd := p.svc.readerOn(p.tx.Queries)
	for _, k := range p.order {
		s := p.staged[k]
		res, err := kinds[k.t].get(ctx, rd, k.id, readAt, 0)
		if err != nil {
			return nil, err
		}
		result.Resources = append(result.Resources, &horizonv1.MutatedResource{MutationIndexes: s.indexes, Resource: res})
	}
	for _, alias := range p.aliasOrder {
		result.Aliases = append(result.Aliases, &horizonv1.AliasMapping{Alias: alias, Resource: p.aliases[alias]})
	}
	return result, nil
}

// writtenLast are the resource types whose created versions the commit
// writes after every other created resource's.
var writtenLast = map[horizonv1.ResourceType]bool{}

// commitHook, when set, runs after each version a commit writes. Specs set
// it to fail or hold a commit midway; it is nil in a running server.
var commitHook func(context.Context) error

// writeKeys records a created resource's external keys at the plan's
// sequence.
func (p *plan) writeKeys(ctx context.Context, s *staged) error {
	for _, k := range s.keys {
		if err := p.tx.InsertExternalKey(ctx, store.InsertExternalKeyParams{
			ResourceType: typeName(s.ref.GetType()), Namespace: k.GetNamespace(), Key: k.GetKey(),
			ResourceID: s.ref.GetId(), CreatedSeq: p.seq,
		}); err != nil {
			return err
		}
	}
	return nil
}

func nowStamp() *timestamppb.Timestamp { return timestamppb.Now() }
