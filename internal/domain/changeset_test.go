package domain_test

import (
	"context"
	"errors"
	"slices"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/domain"
	"github.com/steading-ai/horizon/internal/testsupport"
	"github.com/steading-ai/horizon/internal/ulid"
)

var _ = Describe("A stale expected revision", Label(testsupport.DBLabel), func() {
	It("fails with revision_conflict, naming the expected and current revisions, and changes nothing", func(ctx SpecContext) {
		w := newWorld(ctx)
		a := w.area(ctx, "Writing")
		w.must(ctx, updateArea(&horizonv1.UpdateAreaMutation{AreaId: a.GetId(), ExpectedRevision: 1,
			Patch: &horizonv1.AreaPatch{Name: "Writing, edited"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}}))

		_, err := w.apply(ctx, updateArea(&horizonv1.UpdateAreaMutation{AreaId: a.GetId(), ExpectedRevision: 1,
			Patch: &horizonv1.AreaPatch{Name: "Stale"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}}))
		d := detail(err)
		Expect(d.GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_REVISION_CONFLICT))
		Expect(d.GetExpectedRevision()).To(Equal(int64(1)))
		Expect(d.GetCurrentRevision()).To(Equal(int64(2)))
		Expect(d.GetResource().GetId()).To(Equal(a.GetId()))
		Expect(d.GetMutationIndex()).To(Equal(int32(0)))
		Expect(w.get(ctx, a.GetId()).GetName()).To(Equal("Writing, edited"))
	})
})

var _ = Describe("A ChangeSet whose last mutation fails", Label(testsupport.DBLabel), func() {
	It("leaves no resource, revision, ChangeSet, or receipt behind", func(ctx SpecContext) {
		w := newWorld(ctx)
		a := w.area(ctx, "Existing")
		tables := []string{"areas", "area_versions", "changesets", "changeset_entries", "idempotency_receipts", "external_keys"}
		before := map[string]int64{}
		for _, t := range tables {
			before[t] = w.count(ctx, t)
		}

		_, err := w.apply(ctx,
			createArea(&horizonv1.CreateAreaMutation{Name: "New", ExternalKeys: []*horizonv1.ExternalKey{{Namespace: "spec", Key: "new"}}}),
			updateArea(&horizonv1.UpdateAreaMutation{AreaId: a.GetId(), ExpectedRevision: 1,
				Patch: &horizonv1.AreaPatch{Description: "changed"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"description"}}}),
			updateArea(&horizonv1.UpdateAreaMutation{AreaId: a.GetId(), ExpectedRevision: 7,
				Patch: &horizonv1.AreaPatch{Name: "late"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}}),
		)
		Expect(detail(err).GetMutationIndex()).To(Equal(int32(2)))
		for _, t := range tables {
			Expect(w.count(ctx, t)).To(Equal(before[t]), t)
		}
	})
})

var _ = Describe("A ChangeSet that fails after its rows are written", Label(testsupport.DBLabel), func() {
	It("rolls every one of them back", func(ctx SpecContext) {
		w := newWorld(ctx)
		a := w.area(ctx, "Existing")
		tables := []string{"areas", "area_versions", "changesets", "changeset_entries", "idempotency_receipts", "external_keys"}
		before := map[string]int64{}
		for _, t := range tables {
			before[t] = w.count(ctx, t)
		}
		writes := 0
		DeferCleanup(domain.SetCommitHook(func(context.Context) error {
			writes++
			if writes == 2 {
				return errors.New("the database went away mid-commit")
			}
			return nil
		}))
		_, err := w.apply(ctx,
			createArea(&horizonv1.CreateAreaMutation{Name: "New", ExternalKeys: []*horizonv1.ExternalKey{{Namespace: "spec", Key: "new"}}}),
			archiveArea(a.GetId(), 1),
		)
		Expect(err).To(MatchError(ContainSubstring("went away mid-commit")))
		Expect(writes).To(Equal(2), "the first version was written before the failure")
		for _, t := range tables {
			Expect(w.count(ctx, t)).To(Equal(before[t]), t)
		}
	})
})

var _ = Describe("Idempotency", Label(testsupport.DBLabel), func() {
	It("returns the original response byte for byte on an exact replay, and makes no ChangeSet", func(ctx SpecContext) {
		w := newWorld(ctx)
		req := &horizonv1.ApplyChangeSetRequest{IdempotencyKey: "replay-me", Mutations: []*horizonv1.Mutation{
			createArea(&horizonv1.CreateAreaMutation{Name: "Once", Alias: "once"}),
		}}
		first, err := w.applyRequest(ctx, req)
		Expect(err).NotTo(HaveOccurred())
		changesets := w.count(ctx, "changesets")

		again, err := w.applyRequest(ctx, proto.Clone(req).(*horizonv1.ApplyChangeSetRequest))
		Expect(err).NotTo(HaveOccurred())
		a, err := proto.MarshalOptions{Deterministic: true}.Marshal(first)
		Expect(err).NotTo(HaveOccurred())
		b, err := proto.MarshalOptions{Deterministic: true}.Marshal(again)
		Expect(err).NotTo(HaveOccurred())
		Expect(b).To(Equal(a))
		Expect(w.count(ctx, "changesets")).To(Equal(changesets))
		Expect(w.count(ctx, "areas")).To(Equal(int64(1)))
	})

	It("replays the original result even after the resource has moved on, before checking its revision", func(ctx SpecContext) {
		w := newWorld(ctx)
		a := w.area(ctx, "A")
		req := &horizonv1.ApplyChangeSetRequest{IdempotencyKey: "rename-once", Mutations: []*horizonv1.Mutation{
			updateArea(&horizonv1.UpdateAreaMutation{AreaId: a.GetId(), ExpectedRevision: 1, Patch: &horizonv1.AreaPatch{Name: "B"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}}),
		}}
		first, err := w.applyRequest(ctx, req)
		Expect(err).NotTo(HaveOccurred())
		w.must(ctx, archiveArea(a.GetId(), 2))

		again, err := w.applyRequest(ctx, proto.Clone(req).(*horizonv1.ApplyChangeSetRequest))
		Expect(err).NotTo(HaveOccurred(), "the replay is not judged against the now-stale revision")
		Expect(proto.Equal(again, first)).To(BeTrue())
		Expect(w.get(ctx, a.GetId()).GetMeta().GetRevision()).To(Equal(int64(3)))
	})

	It("refuses the same key with a different request as idempotency_key_reused", func(ctx SpecContext) {
		w := newWorld(ctx)
		_, err := w.applyKeyed(ctx, "one-key", createArea(&horizonv1.CreateAreaMutation{Name: "First"}))
		Expect(err).NotTo(HaveOccurred())
		_, err = w.applyKeyed(ctx, "one-key", createArea(&horizonv1.CreateAreaMutation{Name: "Second"}))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_IDEMPOTENCY_KEY_REUSED))
		Expect(w.count(ctx, "areas")).To(Equal(int64(1)))
	})

	It("counts field presence: two requests differing only in whether a field is set are different", func(ctx SpecContext) {
		w := newWorld(ctx)
		empty := ""
		_, err := w.applyKeyed(ctx, "presence", createArea(&horizonv1.CreateAreaMutation{Name: "A"}))
		Expect(err).NotTo(HaveOccurred())
		_, err = w.applyKeyed(ctx, "presence", createArea(&horizonv1.CreateAreaMutation{Name: "A", ParentId: &empty}))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_IDEMPOTENCY_KEY_REUSED))
	})

	It("scopes keys to the procedure: one key for two procedures is two requests", func(ctx SpecContext) {
		w := newWorld(ctx)
		_, err := w.applyKeyed(ctx, "shared", createArea(&horizonv1.CreateAreaMutation{Name: "A"}))
		Expect(err).NotTo(HaveOccurred())
		other := &horizonv1.CreateAreaRequest{IdempotencyKey: "shared", Mutation: &horizonv1.CreateAreaMutation{Name: "B"}}
		_, err = w.svc.Mutate(ctx, w.caller, changeOf("CreateArea", other, createArea(other.GetMutation())))
		Expect(err).NotTo(HaveOccurred())
		Expect(w.count(ctx, "areas")).To(Equal(int64(2)))
	})
})

var _ = Describe("A request that changes nothing", Label(testsupport.DBLabel), func() {
	It("returns changed false with the existing revision, and makes no ChangeSet", func(ctx SpecContext) {
		w := newWorld(ctx)
		a := w.area(ctx, "Archived already")
		w.must(ctx, archiveArea(a.GetId(), 1))
		changesets := w.count(ctx, "changesets")

		res := w.must(ctx, archiveArea(a.GetId(), 2))
		Expect(res.GetChanged()).To(BeFalse())
		Expect(res.GetChangesetId()).To(BeEmpty())
		Expect(res.GetResources()).To(HaveLen(1))
		Expect(res.GetResources()[0].GetResource().GetArea().GetMeta().GetRevision()).To(Equal(int64(2)))
		Expect(w.count(ctx, "changesets")).To(Equal(changesets))
		head, err := w.svc.GetChangeHead(ctx, &horizonv1.GetChangeHeadRequest{})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.GetCursor()).To(Equal(head.GetCursor()))
	})
})

var _ = Describe("Concurrent moves that would jointly form a cycle", Label(testsupport.DBLabel), func() {
	It("let one succeed and refuse the other with cycle", func(ctx SpecContext) {
		for range 5 {
			w := newWorld(ctx)
			a, b := w.area(ctx, "A"), w.area(ctx, "B")
			start := make(chan struct{})
			var wg sync.WaitGroup
			errs := make([]error, 2)
			moves := []*horizonv1.Mutation{
				moveArea(&horizonv1.MoveAreaMutation{AreaId: a.GetId(), ExpectedRevision: 1, Destination: under(b.GetId())}),
				moveArea(&horizonv1.MoveAreaMutation{AreaId: b.GetId(), ExpectedRevision: 1, Destination: under(a.GetId())}),
			}
			for i := range 2 {
				wg.Go(func() {
					<-start
					_, errs[i] = w.apply(ctx, moves[i])
				})
			}
			close(start)
			wg.Wait()
			var failed []error
			for _, err := range errs {
				if err != nil {
					failed = append(failed, err)
				}
			}
			Expect(failed).To(HaveLen(1), "exactly one move commits")
			Expect(detail(failed[0]).GetMutationIndex()).To(Equal(int32(0)), "each ChangeSet holds one move")
			Expect(detail(failed[0]).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_CYCLE))
			Expect(detail(failed[0]).GetAffected()).To(HaveLen(3))
		}
	})
})

var _ = Describe("The change log under concurrent writers", Label(testsupport.DBLabel), func() {
	It("returns every committed ChangeSet exactly once, in commit order, from any cursor, across failed writers' gaps", func(ctx SpecContext) {
		w := newWorld(ctx)
		victim := w.area(ctx, "Victim")
		const writers, each = 6, 8
		var wg sync.WaitGroup
		done := make(chan struct{})
		var mu sync.Mutex
		var seen []int64
		var readErr error
		reader := make(chan struct{})
		go func() {
			defer GinkgoRecover()
			defer close(reader)
			cursor := int64(0)
			for {
				select {
				case <-done:
					return
				default:
				}
				res, err := w.svc.ListChanges(ctx, &horizonv1.ListChangesRequest{AfterCursor: cursor, PageSize: 3})
				mu.Lock()
				if err != nil {
					readErr = err
					mu.Unlock()
					return
				}
				for _, cs := range res.GetChangesets() {
					seen = append(seen, cs.GetSequence())
				}
				mu.Unlock()
				cursor = res.GetNextCursor()
			}
		}()
		for i := range writers {
			wg.Go(func() {
				defer GinkgoRecover()
				for j := range each {
					_, err := w.apply(ctx, createArea(&horizonv1.CreateAreaMutation{Name: "w" + string(rune('a'+i)) + string(rune('a'+j))}))
					Expect(err).NotTo(HaveOccurred())
					// A writer that draws a sequence and rolls back, which
					// leaves a gap the log must step over.
					_, err = w.apply(ctx, archiveArea(victim.GetId(), 99))
					Expect(err).To(HaveOccurred())
				}
			})
		}
		wg.Wait()
		Eventually(func() int { mu.Lock(); defer mu.Unlock(); return len(seen) }).Should(BeNumerically(">=", writers*each+1))
		close(done)
		<-reader
		Expect(readErr).NotTo(HaveOccurred())

		all := fullLog(ctx, w, 0)
		Expect(all).To(HaveLen(writers*each + 1))
		Expect(slices.IsSorted(all)).To(BeTrue())
		Expect(seen).To(Equal(all), "the reader polling during the writes saw every ChangeSet once, in order")
		Expect(all[len(all)-1]-all[0]).To(BeNumerically(">", int64(len(all)-1)), "the failed writers left sequence gaps")
		for _, from := range []int64{all[0], all[len(all)/2], all[len(all)-1]} {
			Expect(fullLog(ctx, w, from)).To(Equal(all[slices.Index(all, from)+1:]))
		}
	})
})

var _ = Describe("A ChangeSet held open mid-commit", Label(testsupport.DBLabel), func() {
	It("is invisible to the log until it commits, and is then seen after everything before it", func(ctx SpecContext) {
		w := newWorld(ctx)
		w.area(ctx, "Before")
		head, err := w.svc.GetChangeHead(ctx, &horizonv1.GetChangeHeadRequest{})
		Expect(err).NotTo(HaveOccurred())

		holding, release := make(chan struct{}), make(chan struct{})
		var once sync.Once
		unblock := func() { once.Do(func() { close(release) }) }
		// A failure before the release below must not leave the writer
		// blocked inside its commit, holding the lock for later specs.
		DeferCleanup(unblock)
		DeferCleanup(domain.SetCommitHook(func(context.Context) error {
			close(holding)
			<-release
			return nil
		}))
		committed := make(chan error, 1)
		go func() {
			_, err := w.apply(ctx, createArea(&horizonv1.CreateAreaMutation{Name: "Held"}))
			committed <- err
		}()
		<-holding

		By("while it is held, the head and the log stop at what was committed before it")
		Consistently(func() []int64 { return fullLog(ctx, w, head.GetCursor()) }, "300ms").Should(BeEmpty())
		now, err := w.svc.GetChangeHead(ctx, &horizonv1.GetChangeHeadRequest{})
		Expect(err).NotTo(HaveOccurred())
		Expect(now.GetCursor()).To(Equal(head.GetCursor()))

		By("once it commits, the log returns it next")
		unblock()
		Expect(<-committed).To(Succeed())
		Expect(fullLog(ctx, w, head.GetCursor())).To(HaveLen(1))
	})
})

// fullLog pages ListChanges from a cursor to the head.
func fullLog(ctx context.Context, w world, after int64) []int64 {
	GinkgoHelper()
	out := []int64{}
	for {
		res, err := w.svc.ListChanges(ctx, &horizonv1.ListChangesRequest{AfterCursor: after, PageSize: 7})
		Expect(err).NotTo(HaveOccurred())
		for _, cs := range res.GetChangesets() {
			out = append(out, cs.GetSequence())
		}
		after = res.GetNextCursor()
		if !res.GetHasMore() {
			return out
		}
	}
}

var _ = Describe("A forward alias", Label(testsupport.DBLabel), func() {
	It(`resolves inside one ChangeSet: a move under alias "parent" before "parent" is created commits with it`, func(ctx SpecContext) {
		By("given a ChangeSet that moves an existing area under alias \"parent\" and then creates \"parent\"")
		w := newWorld(ctx)
		child := w.area(ctx, "Child")

		By("when it is applied")
		res := w.must(ctx,
			moveArea(&horizonv1.MoveAreaMutation{AreaId: child.GetId(), ExpectedRevision: 1, Destination: under("parent")}),
			createArea(&horizonv1.CreateAreaMutation{Name: "Parent", Alias: "parent"}),
		)

		By("then both commit together and the response maps \"parent\" to its new ID")
		Expect(res.GetChanged()).To(BeTrue())
		Expect(res.GetAliases()).To(HaveLen(1))
		Expect(res.GetAliases()[0].GetAlias()).To(Equal("parent"))
		parentID := res.GetAliases()[0].GetResource().GetId()
		Expect(ulid.Valid(parentID)).To(BeTrue())
		Expect(w.get(ctx, child.GetId()).GetParentId()).To(Equal(parentID))
		Expect(w.get(ctx, parentID).GetName()).To(Equal("Parent"))
		cs, err := w.svc.GetChangeSet(ctx, &horizonv1.GetChangeSetRequest{Id: res.GetChangesetId()})
		Expect(err).NotTo(HaveOccurred())
		Expect(cs.GetChangeset().GetEntries()).To(HaveLen(2))
	})

	It("is refused when no mutation declares it", func(ctx SpecContext) {
		w := newWorld(ctx)
		child := w.area(ctx, "Child")
		_, err := w.apply(ctx, moveArea(&horizonv1.MoveAreaMutation{AreaId: child.GetId(), ExpectedRevision: 1, Destination: under("nowhere")}))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_ALIAS))
	})

	It("is refused when two creations declare it, or it has an ID's shape", func(ctx SpecContext) {
		w := newWorld(ctx)
		_, err := w.apply(ctx, createArea(&horizonv1.CreateAreaMutation{Name: "A", Alias: "x"}), createArea(&horizonv1.CreateAreaMutation{Name: "B", Alias: "x"}))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_ALIAS))
		_, err = w.apply(ctx, createArea(&horizonv1.CreateAreaMutation{Name: "A", Alias: ulid.New()}))
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_ALIAS))
	})

	It("takes expected revision 0 for the resource it creates", func(ctx SpecContext) {
		w := newWorld(ctx)
		res := w.must(ctx,
			createArea(&horizonv1.CreateAreaMutation{Name: "New", Alias: "new"}),
			archiveArea("new", 0),
		)
		Expect(res.GetResources()).To(HaveLen(1))
		Expect(res.GetResources()[0].GetMutationIndexes()).To(Equal([]int32{0, 1}))
		a := res.GetResources()[0].GetResource().GetArea()
		Expect(a.GetArchived()).To(BeTrue())
		Expect(a.GetMeta().GetRevision()).To(Equal(int64(1)), "one ChangeSet writes one revision of a resource")
	})
})

var _ = Describe("Two mutations of one ChangeSet", Label(testsupport.DBLabel), func() {
	It("conflict when a later one sets a field its resource's creation set differently", func(ctx SpecContext) {
		w := newWorld(ctx)
		_, err := w.apply(ctx,
			createArea(&horizonv1.CreateAreaMutation{Name: "One", Alias: "a"}),
			updateArea(&horizonv1.UpdateAreaMutation{AreaId: "a", Patch: &horizonv1.AreaPatch{Name: "Two"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}}),
		)
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_CONFLICTING_MUTATIONS))
		Expect(detail(err).GetMutationIndex()).To(Equal(int32(1)))
	})

	It("may not set one field of one resource differently", func(ctx SpecContext) {
		w := newWorld(ctx)
		a := w.area(ctx, "A")
		_, err := w.apply(ctx,
			updateArea(&horizonv1.UpdateAreaMutation{AreaId: a.GetId(), ExpectedRevision: 1, Patch: &horizonv1.AreaPatch{Name: "One"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}}),
			updateArea(&horizonv1.UpdateAreaMutation{AreaId: a.GetId(), ExpectedRevision: 1, Patch: &horizonv1.AreaPatch{Name: "Two"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}}),
		)
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_CONFLICTING_MUTATIONS))
	})

	It("compose disjoint changes into one revision", func(ctx SpecContext) {
		w := newWorld(ctx)
		a := w.area(ctx, "A")
		res := w.must(ctx,
			updateArea(&horizonv1.UpdateAreaMutation{AreaId: a.GetId(), ExpectedRevision: 1, Patch: &horizonv1.AreaPatch{Name: "Renamed"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}}),
			archiveArea(a.GetId(), 1),
		)
		got := res.GetResources()[0].GetResource().GetArea()
		Expect(got.GetName()).To(Equal("Renamed"))
		Expect(got.GetArchived()).To(BeTrue())
		Expect(got.GetMeta().GetRevision()).To(Equal(int64(2)))
	})
})

var _ = Describe("ValidateChangeSet", Label(testsupport.DBLabel), func() {
	It("reports the violation apply would, and writes nothing", func(ctx SpecContext) {
		w := newWorld(ctx)
		a := w.area(ctx, "A")
		changesets := w.count(ctx, "changesets")
		violation, err := w.svc.Validate(ctx, w.caller, changeOf("ApplyChangeSet", &horizonv1.ValidateChangeSetRequest{},
			moveArea(&horizonv1.MoveAreaMutation{AreaId: a.GetId(), ExpectedRevision: 1, Destination: under(a.GetId())})))
		Expect(err).NotTo(HaveOccurred())
		Expect(violation.GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_CYCLE))

		violation, err = w.svc.Validate(ctx, w.caller, changeOf("ApplyChangeSet", &horizonv1.ValidateChangeSetRequest{},
			createArea(&horizonv1.CreateAreaMutation{Name: "Fine"})))
		Expect(err).NotTo(HaveOccurred())
		Expect(violation).To(BeNil())
		Expect(w.count(ctx, "changesets")).To(Equal(changesets))
		Expect(w.count(ctx, "areas")).To(Equal(int64(1)))
	})
})

var _ = Describe("Preconditions", Label(testsupport.DBLabel), func() {
	It("fail the whole ChangeSet when a cited resource has moved on, or a key is taken", func(ctx SpecContext) {
		w := newWorld(ctx)
		cited := w.must(ctx, createArea(&horizonv1.CreateAreaMutation{Name: "Cited", ExternalKeys: []*horizonv1.ExternalKey{{Namespace: "spec", Key: "cited"}}})).
			GetResources()[0].GetResource().GetArea()
		w.must(ctx, archiveArea(cited.GetId(), 1))

		_, err := w.applyRequest(ctx, &horizonv1.ApplyChangeSetRequest{IdempotencyKey: ulid.New(),
			Preconditions: []*horizonv1.Precondition{{Condition: &horizonv1.Precondition_Revision{Revision: &horizonv1.RevisionPrecondition{
				Resource: &horizonv1.ResourceRef{Type: horizonv1.ResourceType_RESOURCE_TYPE_AREA, Id: cited.GetId()}, Revision: 1}}}},
			Mutations: []*horizonv1.Mutation{createArea(&horizonv1.CreateAreaMutation{Name: "Depends"})}})
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_REVISION_CONFLICT))

		_, err = w.applyRequest(ctx, &horizonv1.ApplyChangeSetRequest{IdempotencyKey: ulid.New(),
			Preconditions: []*horizonv1.Precondition{{Condition: &horizonv1.Precondition_ExternalKeyAbsent{ExternalKeyAbsent: &horizonv1.ExternalKeyAbsentPrecondition{
				Type: horizonv1.ResourceType_RESOURCE_TYPE_AREA, Key: &horizonv1.ExternalKey{Namespace: "spec", Key: "cited"}}}}},
			Mutations: []*horizonv1.Mutation{createArea(&horizonv1.CreateAreaMutation{Name: "Depends"})}})
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_DUPLICATE_EXTERNAL_KEY))
		Expect(detail(err).GetResource().GetId()).To(Equal(cited.GetId()))
		Expect(w.count(ctx, "areas")).To(Equal(int64(1)))
	})
})
