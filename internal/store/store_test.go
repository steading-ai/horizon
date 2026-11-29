package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/steading-ai/horizon/internal/store"
	"github.com/steading-ai/horizon/internal/testsupport"
	"github.com/steading-ai/horizon/internal/ulid"
)

// fixture is a store over a fresh spec database with one principal, which
// every changeset needs as its writer.
type fixture struct {
	store     *store.Store
	principal string
}

func newFixture(ctx context.Context) fixture {
	GinkgoHelper()
	s := testsupport.Store(pg.Database(ctx))
	p, err := s.Queries().CreatePrincipal(ctx, store.CreatePrincipalParams{ID: ulid.New(), Kind: "user", DisplayName: "Spec person"})
	Expect(err).NotTo(HaveOccurred())
	return fixture{store: s, principal: p.ID}
}

// write runs fn as a mutation, as every domain write does: under the
// writer lock, in a changeset whose sequence fn receives.
func (f fixture) write(ctx context.Context, fn func(ctx context.Context, tx store.Tx, seq int64) error) error {
	return f.store.WithWriteTx(ctx, func(ctx context.Context, tx store.Tx, seq int64) error {
		if _, err := tx.InsertChangeSet(ctx, store.InsertChangeSetParams{
			Seq: seq, ID: ulid.New(), PrincipalID: f.principal, IdentityScheme: "unix", Procedure: "spec",
		}); err != nil {
			return err
		}
		return fn(ctx, tx, seq)
	})
}

// constraint is the name of the constraint a write violated, or empty.
func constraint(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.ConstraintName
	}
	return ""
}

// interest is a minimal interest version with the given title.
func interest(id string, revision, seq int64, title string) store.InsertRecordVersionParams {
	return store.InsertRecordVersionParams{
		RecordID: id, Revision: revision, ValidFrom: seq, Kind: "interest", Title: title,
		State: "active", Tags: []string{}, Provenance: json.RawMessage(`{}`), Payload: json.RawMessage(`{}`),
	}
}

var _ = Describe("Versioned records", Label(testsupport.DBLabel), func() {
	It("A spec writes three revisions of one record, and the as-of reads return each at its sequence and the newest at the head", func(ctx SpecContext) {
		f := newFixture(ctx)
		id := ulid.New()
		var seqs []int64

		By("given three revisions of one record, each written by its own changeset")
		for revision, title := range []string{"First", "Second", "Third"} {
			Expect(f.write(ctx, func(ctx context.Context, tx store.Tx, seq int64) error {
				if revision == 0 {
					Expect(tx.InsertRecord(ctx, store.InsertRecordParams{ID: id, Kind: "interest", CreatedSeq: seq})).To(Succeed())
				} else {
					closed, err := tx.CloseRecordVersion(ctx, store.CloseRecordVersionParams{ValidTo: seq, RecordID: id})
					Expect(err).NotTo(HaveOccurred())
					Expect(closed).To(Equal(int64(1)), "exactly one current version is closed")
				}
				seqs = append(seqs, seq)
				return tx.InsertRecordVersion(ctx, interest(id, int64(revision+1), seq, title))
			})).To(Succeed())
		}

		By("when the record is read as of each changeset's sequence")
		q := f.store.Queries()
		for i, seq := range seqs {
			v, err := q.GetRecordVersionAt(ctx, store.GetRecordVersionAtParams{RecordID: id, Seq: seq})
			Expect(err).NotTo(HaveOccurred())

			By("then each read returns the revision that changeset wrote")
			Expect(v.Revision).To(Equal(int64(i + 1)))
			Expect(v.Title).To(Equal([]string{"First", "Second", "Third"}[i]))
		}

		By("and before the first, the record does not exist")
		_, err := q.GetRecordVersionAt(ctx, store.GetRecordVersionAtParams{RecordID: id, Seq: seqs[0] - 1})
		Expect(err).To(MatchError(pgx.ErrNoRows))

		By("and at the head, the read returns the newest revision")
		head, err := q.HeadSeq(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(head).To(Equal(seqs[2]))
		v, err := q.GetRecordVersionAt(ctx, store.GetRecordVersionAtParams{RecordID: id, Seq: head})
		Expect(err).NotTo(HaveOccurred())
		Expect(v.Title).To(Equal("Third"))

		By("and the schema's own as-of function agrees at every sequence")
		var titles []string
		for _, seq := range seqs {
			var title string
			Expect(f.store.Pool().QueryRow(ctx, `SELECT title FROM record_versions_at($1) WHERE record_id = $2`, seq, id).Scan(&title)).To(Succeed())
			titles = append(titles, title)
		}
		Expect(titles).To(Equal([]string{"First", "Second", "Third"}))

		By("and every revision stays readable in full")
		versions, err := q.ListRecordVersions(ctx, id)
		Expect(err).NotTo(HaveOccurred())
		Expect(versions).To(HaveLen(3))
		Expect(versions[0].ValidTo).To(HaveValue(Equal(seqs[1])))
		Expect(versions[2].ValidTo).To(BeNil())
	})

	It("A record can have only one current version", func(ctx SpecContext) {
		f := newFixture(ctx)
		id := ulid.New()
		err := f.write(ctx, func(ctx context.Context, tx store.Tx, seq int64) error {
			Expect(tx.InsertRecord(ctx, store.InsertRecordParams{ID: id, Kind: "interest", CreatedSeq: seq})).To(Succeed())
			Expect(tx.InsertRecordVersion(ctx, interest(id, 1, seq, "One"))).To(Succeed())
			return tx.InsertRecordVersion(ctx, interest(id, 2, seq, "Two"))
		})
		Expect(constraint(err)).To(BeElementOf("record_versions_current", "record_versions_no_overlap"))
	})

	It("A maintenance outcome cannot be stored as achieved, beneath the domain's own check", func(ctx SpecContext) {
		f := newFixture(ctx)
		id := ulid.New()
		err := f.write(ctx, func(ctx context.Context, tx store.Tx, seq int64) error {
			Expect(tx.InsertRecord(ctx, store.InsertRecordParams{ID: id, Kind: "outcome", CreatedSeq: seq})).To(Succeed())
			v := interest(id, 1, seq, "Recoverable records")
			v.Kind, v.State = "outcome", "achieved"
			mode := "maintain"
			v.OutcomeMode = &mode
			return tx.InsertRecordVersion(ctx, v)
		})
		Expect(constraint(err)).To(Equal("record_versions_maintain_never_achieved"))
	})
})

var _ = Describe("The writer lock", Label(testsupport.DBLabel), func() {
	It("serializes writers, so sequence order is commit order", func(ctx SpecContext) {
		f := newFixture(ctx)
		holding := make(chan struct{})
		release := make(chan struct{})
		var wg sync.WaitGroup
		var first, second atomic.Int64
		var firstCommitted atomic.Bool

		By("given a writer that holds the lock without committing")
		wg.Go(func() {
			defer GinkgoRecover()
			Expect(f.write(ctx, func(_ context.Context, _ store.Tx, seq int64) error {
				first.Store(seq)
				close(holding)
				<-release
				return nil
			})).To(Succeed())
			firstCommitted.Store(true)
		})
		<-holding

		By("when a second writer starts")
		wg.Go(func() {
			defer GinkgoRecover()
			Expect(f.write(ctx, func(_ context.Context, _ store.Tx, seq int64) error {
				Expect(firstCommitted.Load()).To(BeTrue(), "the second writer ran before the first committed")
				second.Store(seq)
				return nil
			})).To(Succeed())
		})

		By("then it waits for the first to commit, and draws the later sequence")
		Consistently(second.Load, "300ms").Should(BeZero())
		close(release)
		wg.Wait()
		Expect(second.Load()).To(BeNumerically(">", first.Load()))
	})
})

var _ = Describe("Allocation amounts", Label(testsupport.DBLabel), func() {
	It("keep their decimal precision as strings, and absent stays absent", func(ctx SpecContext) {
		f := newFixture(ctx)
		commitment, target := ulid.New(), ulid.New()
		var rows []store.CommitmentAllocation
		Expect(f.write(ctx, func(ctx context.Context, tx store.Tx, seq int64) error {
			Expect(tx.InsertRecord(ctx, store.InsertRecordParams{ID: target, Kind: "interest", CreatedSeq: seq})).To(Succeed())
			Expect(tx.InsertRecordVersion(ctx, interest(target, 1, seq, "Target"))).To(Succeed())
			Expect(tx.InsertRecord(ctx, store.InsertRecordParams{ID: commitment, Kind: "commitment", CreatedSeq: seq})).To(Succeed())
			v := interest(commitment, 1, seq, "Spend")
			v.Kind, v.State, v.CommitmentTargetID = "commitment", "proposed", &target
			Expect(tx.InsertRecordVersion(ctx, v)).To(Succeed())
			for i, amount := range []*string{ptr("30.50"), ptr("0"), nil} {
				id := ulid.New()
				Expect(tx.InsertAllocation(ctx, store.InsertAllocationParams{ID: id, CommitmentID: commitment, CreatedSeq: seq})).To(Succeed())
				Expect(tx.InsertCommitmentAllocation(ctx, store.InsertCommitmentAllocationParams{
					RecordID: commitment, Revision: 1, AllocationID: id, Ordinal: int64(i),
					Resource: "hosting-spend", Amount: amount, Unit: "USD", Intent: "limit",
				})).To(Succeed())
			}
			var err error
			rows, err = tx.ListCommitmentAllocations(ctx, store.ListCommitmentAllocationsParams{RecordID: commitment, Revision: 1})
			return err
		})).To(Succeed())
		Expect(rows).To(HaveLen(3))
		Expect(rows[0].Amount).To(HaveValue(Equal("30.50")))
		Expect(rows[1].Amount).To(HaveValue(Equal("0")), "an explicit zero is not an absent amount")
		Expect(rows[2].Amount).To(BeNil())
	})
})

var _ = Describe("The instance", Label(testsupport.DBLabel), func() {
	It("has a ULID minted by the first migration", func(ctx SpecContext) {
		instance, err := testsupport.Store(pg.Database(ctx)).Queries().GetInstance(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(ulid.Valid(instance.ID)).To(BeTrue(), instance.ID)
	})
})

var _ = Describe("The committed schema dump", Label(testsupport.DBLabel), func() {
	It("is the schema a fresh migration produces", func(ctx SpecContext) {
		By("given an empty database migrated by this build")
		url := pg.EmptyDatabase(ctx)
		Expect(testsupport.MigrateHorizon(ctx, url)).To(Succeed())

		By("when its schema is dumped")
		dump, err := testsupport.DumpSchema(ctx, url)
		Expect(err).NotTo(HaveOccurred())

		By("then it is internal/store/schema.sql exactly")
		committed, err := os.ReadFile("schema.sql")
		Expect(err).NotTo(HaveOccurred())
		Expect(dump).To(Equal(string(committed)), "internal/store/schema.sql is stale; run make generate")
	})
})

func ptr[T any](v T) *T { return &v }
