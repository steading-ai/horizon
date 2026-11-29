package domain

import (
	"context"
	"errors"
	"fmt"
	"math"

	"google.golang.org/protobuf/types/known/timestamppb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/store"
)

// reader assembles canonical resources and ChangeSets from the versioned
// tables, caching the ChangeSets and principals one read refers to many
// times.
type reader struct {
	q          *store.Queries
	instance   string
	changesets map[int64]store.Changeset
	principals map[string]store.Principal
}

func (s *Service) readerOn(q *store.Queries) *reader {
	return &reader{q: q, instance: s.instanceID, changesets: map[int64]store.Changeset{}, principals: map[string]store.Principal{}}
}

// reader returns a reader over the pool, for reads outside a transaction.
func (s *Service) reader(ctx context.Context) (*reader, error) {
	if err := s.loadInstance(ctx); err != nil {
		return nil, err
	}
	return s.readerOn(s.store.Queries()), nil
}

// loadInstance reads the instance's ID once; it never changes.
func (s *Service) loadInstance(ctx context.Context) error {
	s.instanceMu.Lock()
	defer s.instanceMu.Unlock()
	if s.instanceID != "" {
		return nil
	}
	instance, err := s.store.Queries().GetInstance(ctx)
	if err != nil {
		return fmt.Errorf("domain: read instance: %w", err)
	}
	s.instanceID = instance.ID
	return nil
}

func (r *reader) changesetRow(ctx context.Context, seq int64) (store.Changeset, error) {
	if c, ok := r.changesets[seq]; ok {
		return c, nil
	}
	c, err := r.q.GetChangeSetBySeq(ctx, seq)
	if err != nil {
		return store.Changeset{}, err
	}
	r.changesets[seq] = c
	return c, nil
}

func (r *reader) principal(ctx context.Context, id string) (*horizonv1.Principal, error) {
	p, ok := r.principals[id]
	if !ok {
		var err error
		if p, err = r.q.GetPrincipal(ctx, id); err != nil {
			return nil, err
		}
		r.principals[id] = p
	}
	kind, _ := codec.Value(horizonv1.PrincipalKind(0).Descriptor(), p.Kind)
	return &horizonv1.Principal{Id: p.ID, Kind: horizonv1.PrincipalKind(kind.Number()), DisplayName: p.DisplayName}, nil
}

// meta is a version's revision metadata: its URI and revision, when the
// resource was created and this revision written, by whom, and in which
// ChangeSet.
func (r *reader) meta(ctx context.Context, t horizonv1.ResourceType, id string, createdSeq, revision, validFrom int64) (*horizonv1.ResourceMeta, error) {
	created, err := r.changesetRow(ctx, createdSeq)
	if err != nil {
		return nil, err
	}
	written, err := r.changesetRow(ctx, validFrom)
	if err != nil {
		return nil, err
	}
	writer, err := r.principal(ctx, written.PrincipalID)
	if err != nil {
		return nil, err
	}
	return &horizonv1.ResourceMeta{
		Uri:         URI(r.instance, t, id),
		Revision:    revision,
		CreatedAt:   timestamppb.New(created.CommittedAt),
		UpdatedAt:   timestamppb.New(written.CommittedAt),
		Writer:      writer,
		ChangesetId: written.ID,
	}, nil
}

// externalKeys are the keys a resource holds. Keys are written with the
// resource's creation and never change, so every version of it holds the
// same ones.
func (r *reader) externalKeys(ctx context.Context, t horizonv1.ResourceType, id string) ([]*horizonv1.ExternalKey, error) {
	rows, err := r.q.ListExternalKeys(ctx, store.ListExternalKeysParams{ResourceType: typeName(t), ResourceID: id, Seq: math.MaxInt64})
	if err != nil {
		return nil, err
	}
	keys := make([]*horizonv1.ExternalKey, 0, len(rows))
	for _, row := range rows {
		keys = append(keys, &horizonv1.ExternalKey{Namespace: row.Namespace, Key: row.Key})
	}
	return keys, nil
}

// sources are the source associations an owner's revision recorded.
func (r *reader) sources(ctx context.Context, ownerType, ownerID string, revision int64, role string) ([]*horizonv1.SourceAssociation, error) {
	rows, err := r.q.ListSourceLinks(ctx, store.ListSourceLinksParams{OwnerType: ownerType, OwnerID: ownerID, OwnerRevision: revision, Role: role})
	if err != nil {
		return nil, err
	}
	out := make([]*horizonv1.SourceAssociation, 0, len(rows))
	for _, row := range rows {
		src := &horizonv1.SourceAssociation{ReferenceId: row.RefID, ReferenceRevision: row.RefRevision, Locator: row.Locator}
		if row.SourceTime != nil {
			src.SourceTime = timestamppb.New(*row.SourceTime)
		}
		out = append(out, src)
	}
	return out, nil
}

// changeSet is the ChangeSet committed at seq, with its entries.
func (r *reader) changeSet(ctx context.Context, seq int64) (*horizonv1.ChangeSet, error) {
	c, err := r.changesetRow(ctx, seq)
	if err != nil {
		return nil, err
	}
	writer, err := r.principal(ctx, c.PrincipalID)
	if err != nil {
		return nil, err
	}
	sources, err := r.sources(ctx, "changeset", c.ID, 0, "provenance")
	if err != nil {
		return nil, err
	}
	client := &horizonv1.ClientInfo{Label: c.ClientLabel}
	if v, ok := codec.Value(horizonv1.ClientKind(0).Descriptor(), c.ClientKind); ok {
		client.Kind = horizonv1.ClientKind(v.Number())
	}
	out := &horizonv1.ChangeSet{
		Id: c.ID, Sequence: c.Seq, CommittedAt: timestamppb.New(c.CommittedAt), Writer: writer, Client: client,
		Rationale: c.Rationale, Sources: sources, Procedure: c.Procedure, IdentityScheme: c.IdentityScheme,
	}
	entries, err := r.q.ListChangeSetEntries(ctx, seq)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		t, _ := codec.Value(horizonv1.ResourceType(0).Descriptor(), e.ResourceType)
		out.Entries = append(out.Entries, &horizonv1.ChangeEntry{
			MutationIndex: int32(e.MutationIndex), Mutation: e.Mutation,
			Resource: ref(horizonv1.ResourceType(t.Number()), e.ResourceID), Revision: e.Revision,
			Reason: e.Reason,
		})
	}
	return out, nil
}

// head is the watermark a read binds to.
func (s *Service) head(ctx context.Context) (int64, error) {
	return s.store.Queries().HeadSeq(ctx)
}

// kindOf is the registered kind of a resource type, or not found.
func kindOf(r *horizonv1.ResourceRef) (kind, error) {
	k := kinds[r.GetType()]
	if k == nil {
		return nil, notFound(r)
	}
	return k, nil
}

// noRows maps a missing row to not found.
func noRows(err error, r *horizonv1.ResourceRef) error {
	if errors.Is(err, store.ErrNoRows) {
		return notFound(r)
	}
	return err
}
