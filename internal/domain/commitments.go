package domain

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/store"
	"github.com/steading-ai/horizon/internal/ulid"
)

// Commitments (docs/domain-model.md §4 and §6) are investments: a proposed
// one is potential, an active or paused one needs an attributable authority
// basis, and fulfilled and withdrawn are terminal. Allocations are the
// declared amounts, never reservations, enforcement, or measured usage.

const allocationType = horizonv1.ResourceType_RESOURCE_TYPE_ALLOCATION

func init() {
	commitmentGuards = guardCommitment
}

// investing are the states in which a commitment invests, and so needs its
// authority basis.
var investing = []string{"active", "paused"}

// guardCommitment checks a commitment's final state: an active or paused
// one has a complete authority basis and a decision-maker; revising the
// target, scope, or allocations of one supplies its basis again; and a
// fulfilled or withdrawn one is history.
func guardCommitment(_ context.Context, _ *plan, s *staged, c *horizonv1.Commitment, state string) error {
	var before *horizonv1.Commitment
	beforeState := ""
	if s.initial != nil {
		r := s.initial.(*horizonv1.Record)
		before, beforeState = r.GetCommitment(), stateOf(r)
	}
	revised := before != nil && (before.GetTargetId() != c.GetTargetId() || before.GetScope() != c.GetScope() ||
		!allocationsEqual(before.GetAllocations(), c.GetAllocations()))

	terminal := func(st string) bool { return st == "fulfilled" || st == "withdrawn" }
	// A proposed commitment is edited freely, even as it is withdrawn; an
	// investment is not revised as it ends, nor after.
	if revised && (terminal(beforeState) || terminal(state) && slices.Contains(investing, beforeState)) {
		ended := beforeState
		if !terminal(ended) {
			ended = state
		}
		return newError(horizonv1.ErrorReason_ERROR_REASON_INVARIANT_VIOLATED,
			"a %s commitment is history and its investment is not revised; a renewed investment is a new commitment", ended).at("commitment").on(s.ref)
	}
	if !slices.Contains(investing, state) {
		return nil
	}
	missing := func(format string, args ...any) error {
		return newError(horizonv1.ErrorReason_ERROR_REASON_MISSING_AUTHORITY_BASIS, format, args...).at("commitment.authority_basis").on(s.ref)
	}
	basis := c.GetAuthorityBasis()
	switch {
	case basis == nil:
		return missing("an %s commitment needs an authority basis: a direct decision or an existing delegation, an explanation, and a cited decision or reference", state)
	case basis.GetKind() == horizonv1.AuthorityKind_AUTHORITY_KIND_UNSPECIFIED:
		return missing("the authority basis must say whether it is a direct decision or an existing delegation")
	case strings.TrimSpace(basis.GetExplanation()) == "":
		return missing("the authority basis needs an explanation")
	case len(basis.GetDecisionIds()) == 0 && len(basis.GetReferenceIds()) == 0:
		return missing("the authority basis must cite at least one decision or reference")
	}
	if c.GetDecisionMaker() == nil || strings.TrimSpace(c.GetDecisionMaker().GetName()) == "" {
		return newError(horizonv1.ErrorReason_ERROR_REASON_MISSING_AUTHORITY_BASIS,
			"an %s commitment names who decided it", state).at("commitment.decision_maker").on(s.ref)
	}
	if revised && slices.Contains(investing, beforeState) {
		if _, supplied := s.claims["commitment.authority_basis"]; !supplied {
			return missing("revising the target, scope, or allocations of an %s commitment supplies its authority basis again, even when it is unchanged", beforeState)
		}
	}
	return nil
}

// allocationsEqual reports whether two lists declare the same investment:
// the same allocations, amounts, units, intents, and periods. Keys identify
// an allocation; adding one revises nothing invested.
func allocationsEqual(a, b []*horizonv1.Allocation) bool {
	return slices.EqualFunc(a, b, func(x, y *horizonv1.Allocation) bool {
		x, y = proto.Clone(x).(*horizonv1.Allocation), proto.Clone(y).(*horizonv1.Allocation)
		x.ExternalKeys, y.ExternalKeys = nil, nil
		return proto.Equal(x, y)
	})
}

// nonNegativeDecimal is a finite, nonnegative decimal string.
var nonNegativeDecimal = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

// normalizeAllocations checks the allocations of commitment id against
// the ones it had: every allocation gives a resource, unit, and intent, and
// a finite, nonnegative amount when it gives one; a new allocation gets an
// ID; a given ID must be one the commitment has, or once had and dropped,
// whose external keys stay attached.
func (p *plan) normalizeAllocations(ctx context.Context, id string, c *horizonv1.Commitment, prior []*horizonv1.Allocation, path string) error {
	had := map[string]*horizonv1.Allocation{}
	for _, a := range prior {
		had[a.GetId()] = a
	}
	seen := map[string]bool{}
	if p.allocationKeys == nil {
		p.allocationKeys = map[[2]string]string{}
	}
	for i, a := range c.GetAllocations() {
		at := fmt.Sprintf("%s.commitment.allocations[%d]", path, i)
		var before *horizonv1.Allocation
		if a.GetId() == "" {
			a.Id = ulid.New()
		} else if before = had[a.GetId()]; before == nil {
			dropped, err := p.droppedAllocation(ctx, id, a.GetId())
			if err != nil {
				return err
			}
			if dropped == nil {
				return invalidField(at+".id", "allocation %s is not one of this commitment's; omit the ID to add an allocation", a.GetId())
			}
			before = dropped
		}
		if seen[a.GetId()] {
			return invalidField(at+".id", "allocation %s is given twice", a.GetId())
		}
		seen[a.GetId()] = true
		a.CommitmentId = ""
		switch {
		case strings.TrimSpace(a.GetResource()) == "":
			return invalidField(at+".resource", "an allocation names the resource invested")
		case strings.TrimSpace(a.GetUnit()) == "":
			return invalidField(at+".unit", "an allocation names its unit")
		case a.GetIntent() == horizonv1.AllocationIntent_ALLOCATION_INTENT_UNSPECIFIED:
			return invalidField(at+".intent", "an allocation is a target or a limit")
		case a.Amount != nil && !nonNegativeDecimal.MatchString(a.GetAmount()):
			return invalidField(at+".amount", "%q is not a finite, nonnegative decimal number; omit the amount to leave it unspecified", a.GetAmount())
		}
		if err := normalizePeriod(&a.Period, at+".period"); err != nil {
			return err
		}
		// Keys stay attached once given: an allocation keeps its earlier
		// keys and may gain new ones.
		merged := slices.Clone(before.GetExternalKeys())
		for j, k := range a.GetExternalKeys() {
			kat := fmt.Sprintf("%s.external_keys[%d]", at, j)
			if k.GetNamespace() == "" || k.GetKey() == "" {
				return invalidField(kat, "an external key needs a namespace and a key")
			}
			if slices.ContainsFunc(merged, func(m *horizonv1.ExternalKey) bool { return proto.Equal(m, k) }) {
				continue
			}
			pair := [2]string{k.GetNamespace(), k.GetKey()}
			holder, err := p.externalKeyHolder(ctx, allocationType, k)
			if err != nil {
				return err
			}
			if staged, ok := p.allocationKeys[pair]; ok {
				holder = staged
			}
			if holder != "" && holder != a.GetId() {
				return duplicateKey(allocationType, k, holder).at(kat)
			}
			p.allocationKeys[pair] = a.GetId()
			merged = append(merged, proto.Clone(k).(*horizonv1.ExternalKey))
		}
		// Bytewise, as the store lists them, so a reread compares equal.
		slices.SortFunc(merged, func(x, y *horizonv1.ExternalKey) int {
			if c := strings.Compare(x.GetNamespace(), y.GetNamespace()); c != 0 {
				return c
			}
			return strings.Compare(x.GetKey(), y.GetKey())
		})
		a.ExternalKeys = merged
	}
	return nil
}

// droppedAllocation is an allocation commitment id once declared and no
// longer does, with the keys it keeps, or nil when id was never its own.
func (p *plan) droppedAllocation(ctx context.Context, commitment, id string) (*horizonv1.Allocation, error) {
	ident, err := p.tx.GetAllocation(ctx, id)
	if errors.Is(err, store.ErrNoRows) || err == nil && ident.CommitmentID != commitment {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	keys, err := (&reader{q: p.tx.Queries}).externalKeys(ctx, allocationType, id)
	if err != nil {
		return nil, err
	}
	return &horizonv1.Allocation{Id: id, ExternalKeys: keys}, nil
}

// normalizePeriod drops an unbounded period, refuses one that ends before it
// starts, and stores its instants in UTC at the database's precision.
func normalizePeriod(per **horizonv1.Period, path string) error {
	p := *per
	if p == nil {
		return nil
	}
	if p.Start == nil && p.End == nil {
		*per = nil
		return nil
	}
	if p.Start != nil {
		p.Start = timestamppb.New(p.GetStart().AsTime().UTC().Truncate(time.Microsecond))
	}
	if p.End != nil {
		p.End = timestamppb.New(p.GetEnd().AsTime().UTC().Truncate(time.Microsecond))
	}
	if p.Start != nil && p.End != nil && !p.GetEnd().AsTime().After(p.GetStart().AsTime()) {
		return invalidField(path, "a period's end must be later than its start")
	}
	return nil
}

// writeAllocations writes a commitment revision's allocations, giving a new
// allocation its identity and a new key its row.
func (p *plan) writeAllocations(ctx context.Context, s *staged, revision int64) error {
	r := s.current.(*horizonv1.Record)
	had := map[string]*horizonv1.Allocation{}
	if s.initial != nil {
		for _, a := range s.initial.(*horizonv1.Record).GetCommitment().GetAllocations() {
			had[a.GetId()] = a
		}
	}
	for i, a := range r.GetCommitment().GetAllocations() {
		before, existed := had[a.GetId()]
		if !existed {
			// New, or reinstated after being dropped: its identity and
			// keys may already be stored.
			dropped, err := p.droppedAllocation(ctx, r.GetId(), a.GetId())
			if err != nil {
				return err
			}
			if dropped == nil {
				if err := p.tx.InsertAllocation(ctx, store.InsertAllocationParams{ID: a.GetId(), CommitmentID: r.GetId(), CreatedSeq: p.seq}); err != nil {
					return err
				}
			}
			before = dropped
		}
		for _, k := range a.GetExternalKeys() {
			if slices.ContainsFunc(before.GetExternalKeys(), func(b *horizonv1.ExternalKey) bool { return proto.Equal(b, k) }) {
				continue
			}
			if err := p.tx.InsertExternalKey(ctx, store.InsertExternalKeyParams{
				ResourceType: typeName(allocationType), Namespace: k.GetNamespace(), Key: k.GetKey(), ResourceID: a.GetId(), CreatedSeq: p.seq,
			}); err != nil {
				return err
			}
		}
		row := store.InsertCommitmentAllocationParams{
			RecordID: r.GetId(), Revision: revision, AllocationID: a.GetId(), Ordinal: int64(i),
			Resource: a.GetResource(), Amount: a.Amount, Unit: a.GetUnit(), Intent: codec.EnumName(a.GetIntent()),
		}
		if a.GetPeriod().GetStart() != nil {
			t := a.GetPeriod().GetStart().AsTime()
			row.PeriodStart = &t
		}
		if a.GetPeriod().GetEnd() != nil {
			t := a.GetPeriod().GetEnd().AsTime()
			row.PeriodEnd = &t
		}
		if err := p.tx.InsertCommitmentAllocation(ctx, row); err != nil {
			return err
		}
	}
	return nil
}

// loadAllocations reads a commitment revision's allocations, as staged:
// with their keys, and without the commitment ID a read adds.
func loadAllocations(ctx context.Context, q *store.Queries, id string, revision int64) ([]*horizonv1.Allocation, error) {
	rows, err := q.ListCommitmentAllocations(ctx, store.ListCommitmentAllocationsParams{RecordID: id, Revision: revision})
	if err != nil {
		return nil, err
	}
	r := &reader{q: q}
	var out []*horizonv1.Allocation
	for _, row := range rows {
		intent, _ := codec.Value(horizonv1.AllocationIntent(0).Descriptor(), row.Intent)
		a := &horizonv1.Allocation{Id: row.AllocationID, Resource: row.Resource, Amount: row.Amount, Unit: row.Unit, Intent: horizonv1.AllocationIntent(intent.Number())}
		if row.PeriodStart != nil || row.PeriodEnd != nil {
			a.Period = &horizonv1.Period{}
			if row.PeriodStart != nil {
				a.Period.Start = timestamppb.New(*row.PeriodStart)
			}
			if row.PeriodEnd != nil {
				a.Period.End = timestamppb.New(*row.PeriodEnd)
			}
		}
		if a.ExternalKeys, err = r.externalKeys(ctx, allocationType, row.AllocationID); err != nil {
			return nil, err
		}
		if len(a.ExternalKeys) == 0 {
			a.ExternalKeys = nil
		}
		out = append(out, a)
	}
	return out, nil
}

// lookupAllocation answers an allocation key's lookup: the allocation as its
// commitment currently declares it, and the commitment as its owner.
func (s *Service) lookupAllocation(ctx context.Context, r *reader, id string, head int64) (*horizonv1.LookupExternalKeyResponse, error) {
	ident, err := r.q.GetAllocation(ctx, id)
	if err != nil {
		return nil, noRows(err, ref(allocationType, id))
	}
	owner, err := r.record(ctx, ident.CommitmentID, head, 0)
	if err != nil {
		return nil, err
	}
	res := &horizonv1.LookupExternalKeyResponse{Owner: owner, Snapshot: snapshotOf(head)}
	for _, a := range owner.GetCommitment().GetAllocations() {
		if a.GetId() == id {
			res.Resource = &horizonv1.Resource{Resource: &horizonv1.Resource_Allocation{Allocation: a}}
		}
	}
	if res.Resource == nil {
		return nil, newError(horizonv1.ErrorReason_ERROR_REASON_NOT_FOUND,
			"allocation %s is no longer declared by commitment %s", id, ident.CommitmentID).on(ref(allocationType, id))
	}
	return res, nil
}

// effectivePeriod is an allocation's own period, else its commitment's;
// nil when neither has one.
func effectivePeriod(a *horizonv1.Allocation, c *horizonv1.Commitment) *horizonv1.Period {
	if a.GetPeriod() != nil {
		return a.GetPeriod()
	}
	return c.GetPeriod()
}

// totalKey is a portfolio bucket: amounts sum only within one.
type totalKey struct {
	state, resource, unit, intent string
	start, end                    string
}

func periodKey(p *horizonv1.Period) (string, string) {
	key := func(t interface{ AsTime() time.Time }, ok bool) string {
		if !ok {
			return "-"
		}
		return t.AsTime().UTC().Format(time.RFC3339Nano)
	}
	if p == nil {
		return "", ""
	}
	return key(p.GetStart(), p.Start != nil), key(p.GetEnd(), p.End != nil)
}

// stateOrder orders a portfolio's states as its groups read.
var stateOrder = []string{"proposed", "active", "paused", "fulfilled", "withdrawn"}

// GetPortfolio projects the distinct commitments a scope selects, in the
// states asked for, with their allocations' effective periods, and totals
// the declared amounts by state, resource, unit, intent, and identical
// effective period. Nothing is prorated or converted, an unspecified amount
// adds nothing, and an archived commitment still counts in its state.
func (s *Service) GetPortfolio(ctx context.Context, req *horizonv1.GetPortfolioRequest) (*horizonv1.GetPortfolioResponse, error) {
	pg, err := paging(req, req.GetPageSize(), req.GetPageToken(), func() (int64, error) { return s.head(ctx) })
	if err != nil {
		return nil, err
	}
	r, err := s.reader(ctx)
	if err != nil {
		return nil, err
	}
	params := store.ListRecordKeysParams{Seq: pg.snapshot, Kinds: []string{kindCommitment}, Sort: "created", PageLimit: int64(MaxPageSize)}
	if params.AreaIds, params.Unassigned, err = r.scopeAreas(ctx, req.GetScope(), pg.snapshot); err != nil {
		return nil, err
	}
	states := []string{"proposed", "active", "paused"}
	if len(req.GetStates()) > 0 {
		states = nil
		for i, st := range req.GetStates() {
			if st == horizonv1.CommitmentState_COMMITMENT_STATE_UNSPECIFIED {
				return nil, invalidField(fmt.Sprintf("states[%d]", i), "name a commitment state")
			}
			states = append(states, codec.EnumName(st))
		}
	}
	for _, st := range states {
		params.StateKinds, params.StateNames = append(params.StateKinds, kindCommitment), append(params.StateNames, st)
	}

	// Every selected commitment, once, oldest first: the totals cover them
	// all, and the page is a window onto them at the snapshot.
	var ids []string
	for {
		keys, err := r.q.ListRecordKeys(ctx, params)
		if err != nil {
			return nil, err
		}
		for _, k := range keys {
			ids = append(ids, k.RecordID)
		}
		if len(keys) < int(params.PageLimit) {
			break
		}
		last := keys[len(keys)-1]
		params.AfterID, params.AfterSeq = &last.RecordID, &last.CreatedSeq
	}

	totals := map[totalKey]*horizonv1.AllocationTotal{}
	sums := map[totalKey]*decimalSum{}
	res := &horizonv1.GetPortfolioResponse{Snapshot: snapshotOf(pg.snapshot), Commitments: []*horizonv1.PortfolioCommitment{}, Totals: []*horizonv1.AllocationTotal{}}
	start, stop := pg.window(len(ids))
	for i, id := range ids {
		rec, err := r.record(ctx, id, pg.snapshot, 0)
		if err != nil {
			return nil, err
		}
		c := rec.GetCommitment()
		state := stateOf(rec)
		var entry *horizonv1.PortfolioCommitment
		if i >= start && i < stop {
			target, err := r.record(ctx, c.GetTargetId(), pg.snapshot, 0)
			if err != nil {
				return nil, err
			}
			summarize(target)
			entry = &horizonv1.PortfolioCommitment{Commitment: rec, Target: target}
			res.Commitments = append(res.Commitments, entry)
		}
		for _, a := range c.GetAllocations() {
			period := effectivePeriod(a, c)
			if entry != nil {
				ea := &horizonv1.EffectiveAllocation{Allocation: a}
				if period != nil {
					ea.EffectivePeriod = proto.Clone(period).(*horizonv1.Period)
				}
				entry.Allocations = append(entry.Allocations, ea)
			}
			ps, pe := periodKey(period)
			k := totalKey{state: state, resource: a.GetResource(), unit: a.GetUnit(), intent: codec.EnumName(a.GetIntent()), start: ps, end: pe}
			t := totals[k]
			if t == nil {
				t = &horizonv1.AllocationTotal{Resource: a.GetResource(), Unit: a.GetUnit(), Intent: a.GetIntent()}
				v, _ := codec.Value(horizonv1.CommitmentState(0).Descriptor(), state)
				t.State = horizonv1.CommitmentState(v.Number())
				if period != nil {
					t.EffectivePeriod = proto.Clone(period).(*horizonv1.Period)
				}
				totals[k], sums[k] = t, &decimalSum{}
			}
			if a.Amount == nil {
				t.UnspecifiedCount++
			} else {
				sums[k].add(a.GetAmount())
			}
			if !slices.Contains(t.CommitmentIds, id) {
				t.CommitmentIds = append(t.CommitmentIds, id)
			}
		}
	}
	keys := make([]totalKey, 0, len(totals))
	for k := range totals {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b totalKey) int {
		if c := slices.Index(stateOrder, a.state) - slices.Index(stateOrder, b.state); c != 0 {
			return c
		}
		return strings.Compare(strings.Join([]string{a.resource, a.unit, a.intent, a.start, a.end}, "\x00"),
			strings.Join([]string{b.resource, b.unit, b.intent, b.start, b.end}, "\x00"))
	})
	for _, k := range keys {
		t := totals[k]
		if sums[k].any {
			t.Amount = sums[k].String()
		}
		res.Totals = append(res.Totals, t)
	}
	res.NextPageToken = pg.next(len(ids))
	return res, nil
}

// decimalSum adds decimal strings exactly, keeping the most fractional
// digits any addend had, so "0.10" stays "0.10".
type decimalSum struct {
	value big.Int
	scale int
	// any reports that something was added.
	any bool
}

func (d *decimalSum) add(s string) {
	d.any = true
	whole, frac, _ := strings.Cut(s, ".")
	n, _ := new(big.Int).SetString(whole+frac, 10)
	for len(frac) > d.scale {
		d.value.Mul(&d.value, big.NewInt(10))
		d.scale++
	}
	for i := len(frac); i < d.scale; i++ {
		n.Mul(n, big.NewInt(10))
	}
	d.value.Add(&d.value, n)
}

func (d *decimalSum) String() string {
	digits := d.value.String()
	if d.scale == 0 {
		return digits
	}
	for len(digits) <= d.scale {
		digits = "0" + digits
	}
	return digits[:len(digits)-d.scale] + "." + digits[len(digits)-d.scale:]
}
