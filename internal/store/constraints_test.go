package store_test

import (
	"context"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/steading-ai/horizon/internal/store"
	"github.com/steading-ai/horizon/internal/testsupport"
	"github.com/steading-ai/horizon/internal/ulid"
)

// world is a handful of resources laid with SQL, for specs about what the
// schema itself refuses beneath the domain's checks.
type world struct {
	fixture
	interestA, interestB, outcome, commitment, area string
}

func newWorld(ctx context.Context) world {
	GinkgoHelper()
	w := world{fixture: newFixture(ctx), interestA: ulid.New(), interestB: ulid.New(), outcome: ulid.New(), commitment: ulid.New(), area: ulid.New()}
	Expect(w.sql(ctx,
		`INSERT INTO records (id, kind, created_seq) VALUES ($1, 'interest', $6), ($2, 'interest', $6), ($3, 'outcome', $6), ($4, 'commitment', $6)`,
		`INSERT INTO record_versions (record_id, revision, valid_from, kind, title, state, outcome_mode, commitment_target_id) VALUES
		   ($1, 1, $6, 'interest', 'A', 'active', NULL, NULL), ($2, 1, $6, 'interest', 'B', 'active', NULL, NULL),
		   ($3, 1, $6, 'outcome', 'O', 'proposed', 'achieve', NULL), ($4, 1, $6, 'commitment', 'C', 'proposed', NULL, $1)`,
		`INSERT INTO areas (id, created_seq) VALUES ($5, $6)`,
		`INSERT INTO area_versions (area_id, revision, valid_from, name, rank) VALUES ($5, 1, $6, 'Area', 'm')`,
	)).To(Succeed())
	return w
}

// sql runs statements in one changeset, with the world's IDs written in
// for $1–$5 and the changeset's sequence for $6. They are ULIDs and an
// integer, so they are written as literals, which lets a statement use any
// of them, or none, and lets one string hold several statements.
func (w world) sql(ctx context.Context, statements ...string) error {
	return w.write(ctx, func(ctx context.Context, tx store.Tx, seq int64) error {
		ids := []string{w.interestA, w.interestB, w.outcome, w.commitment, w.area}
		for _, statement := range statements {
			statement = strings.ReplaceAll(statement, "$6", strconv.FormatInt(seq, 10))
			for n, id := range ids {
				statement = strings.ReplaceAll(statement, "$"+strconv.Itoa(n+1), "'"+id+"'")
			}
			if _, err := store.Raw(tx).Exec(ctx, statement, pgx.QueryExecModeSimpleProtocol); err != nil {
				return err
			}
		}
		return nil
	})
}

var _ = Describe("The schema's backstops beneath the domain", Label(testsupport.DBLabel), func() {
	DescribeTable("refuse a write the domain should never make",
		func(ctx SpecContext, want string, statements ...string) {
			w := newWorld(ctx)
			Expect(constraint(w.sql(ctx, statements...))).To(Equal(want))
		},
		Entry("an outcome with no mode", "record_versions_outcome_has_mode",
			`INSERT INTO records (id, kind, created_seq) VALUES ('01JDW4Z9X8Y7W6V5T4S3R2Q1P0', 'outcome', $6)`,
			`INSERT INTO record_versions (record_id, revision, valid_from, kind, title, state) VALUES ('01JDW4Z9X8Y7W6V5T4S3R2Q1P0', 1, $6, 'outcome', 'No mode', 'proposed')`),
		Entry("an amount that is not finite", "commitment_allocations_amount",
			`INSERT INTO allocations (id, commitment_id, created_seq) VALUES ('01JDW4Z9X8Y7W6V5T4S3R2Q1P1', $4, $6)`,
			`INSERT INTO commitment_allocations (record_id, revision, allocation_id, ordinal, resource, amount, unit, intent) VALUES ($4, 1, '01JDW4Z9X8Y7W6V5T4S3R2Q1P1', 0, 'r', 'NaN', 'u', 'limit')`),
		Entry("a negative amount", "commitment_allocations_amount",
			`INSERT INTO allocations (id, commitment_id, created_seq) VALUES ('01JDW4Z9X8Y7W6V5T4S3R2Q1P1', $4, $6)`,
			`INSERT INTO commitment_allocations (record_id, revision, allocation_id, ordinal, resource, amount, unit, intent) VALUES ($4, 1, '01JDW4Z9X8Y7W6V5T4S3R2Q1P1', 0, 'r', '-1', 'u', 'limit')`),
		Entry("an allocation of a record that is not a commitment", "allocations_commitment",
			`INSERT INTO allocations (id, commitment_id, created_seq) VALUES ('01JDW4Z9X8Y7W6V5T4S3R2Q1P1', $1, $6)`),
		Entry("a commitment revision holding another commitment's allocation", "commitment_allocations_allocation",
			`INSERT INTO records (id, kind, created_seq) VALUES ('01JDW4Z9X8Y7W6V5T4S3R2Q1P2', 'commitment', $6)`,
			`INSERT INTO allocations (id, commitment_id, created_seq) VALUES ('01JDW4Z9X8Y7W6V5T4S3R2Q1P1', '01JDW4Z9X8Y7W6V5T4S3R2Q1P2', $6)`,
			`INSERT INTO commitment_allocations (record_id, revision, allocation_id, ordinal, resource, unit, intent) VALUES ($4, 1, '01JDW4Z9X8Y7W6V5T4S3R2Q1P1', 0, 'r', 'u', 'limit')`),
		Entry("a version of a relation that repeats another kind", "relation_versions_relation",
			`INSERT INTO relations (id, kind, source_type, source_id, target_type, target_id, created_seq) VALUES ('01JDW4Z9X8Y7W6V5T4S3R2Q1P3', 'informs', 'record', $1, 'record', $2, $6)`,
			`INSERT INTO relation_versions (relation_id, revision, valid_from, kind, source_type, source_id, target_type, target_id) VALUES ('01JDW4Z9X8Y7W6V5T4S3R2Q1P3', 1, $6, 'supports', 'record', $1, 'record', $2)`),
		Entry("a relates_to stored in the non-canonical order", "relations_relates_to_canonical",
			`INSERT INTO relations (id, kind, source_type, source_id, target_type, target_id, created_seq) SELECT '01JDW4Z9X8Y7W6V5T4S3R2Q1P3', 'relates_to', 'record', greatest($1, $2), 'record', least($1, $2), $6`),
		Entry("a placement version of another subject", "placement_versions_placement",
			`INSERT INTO placements (id, subject_id, created_seq) VALUES ('01JDW4Z9X8Y7W6V5T4S3R2Q1P4', $3, $6)`,
			`INSERT INTO placement_versions (placement_id, revision, valid_from, subject_id, rank) VALUES ('01JDW4Z9X8Y7W6V5T4S3R2Q1P4', 1, $6, $1, 'a')`),
		Entry("a placement whose scope is an empty string rather than global", "placements_scope_nonempty",
			`INSERT INTO placements (id, subject_id, scope_area_id, created_seq) VALUES ('01JDW4Z9X8Y7W6V5T4S3R2Q1PA', $3, '', $6)`),
		Entry("two versions of a record valid at once", "record_versions_no_overlap",
			`INSERT INTO changesets (seq, id, principal_id, identity_scheme, procedure) SELECT $6 + 5, '01JDW4Z9X8Y7W6V5T4S3R2Q1P5', principal_id, 'unix', 'spec' FROM changesets WHERE seq = $6`,
			`INSERT INTO changesets (seq, id, principal_id, identity_scheme, procedure) SELECT $6 + 10, '01JDW4Z9X8Y7W6V5T4S3R2Q1P9', principal_id, 'unix', 'spec' FROM changesets WHERE seq = $6`,
			`UPDATE record_versions SET valid_to = $6 + 10 WHERE record_id = $1`,
			`INSERT INTO record_versions (record_id, revision, valid_from, kind, title, state) VALUES ($1, 2, $6 + 5, 'interest', 'Overlapping', 'active')`),
		Entry("a contribution that supersedes itself", "contributions_not_own_replacement",
			`INSERT INTO contributions (id, record_id, supersedes_id, created_seq) VALUES ('01JDW4Z9X8Y7W6V5T4S3R2Q1P6', $1, '01JDW4Z9X8Y7W6V5T4S3R2Q1P6', $6)`),
		Entry("a correction attached to a different record", "contributions_same_record",
			`INSERT INTO contributions (id, record_id, created_seq) VALUES ('01JDW4Z9X8Y7W6V5T4S3R2Q1P6', $1, $6)`,
			`INSERT INTO contributions (id, record_id, supersedes_id, created_seq) VALUES ('01JDW4Z9X8Y7W6V5T4S3R2Q1P7', $2, '01JDW4Z9X8Y7W6V5T4S3R2Q1P6', $6)`),
		Entry("an assessment of a record that is not an outcome", "assessments_outcome_kind",
			`INSERT INTO assessments (id, outcome_id, created_seq) VALUES ('01JDW4Z9X8Y7W6V5T4S3R2Q1P8', $1, $6)`),
		Entry("an external key of no resource type", "external_keys_resource_type",
			`INSERT INTO external_keys (resource_type, namespace, key, resource_id, created_seq) VALUES ('bogus', 'n', 'k', $1, $6)`),
	)
})

var _ = Describe("Current-state uniqueness", Label(testsupport.DBLabel), func() {
	It("allows one active relation per kind and endpoints, and a new one once the first is removed", func(ctx SpecContext) {
		w := newWorld(ctx)
		relation := func(id string) string {
			return `INSERT INTO relations (id, kind, source_type, source_id, target_type, target_id, created_seq) VALUES ('` + id + `', 'informs', 'record', $1, 'record', $2, $6);
			        INSERT INTO relation_versions (relation_id, revision, valid_from, kind, source_type, source_id, target_type, target_id) VALUES ('` + id + `', 1, $6, 'informs', 'record', $1, 'record', $2)`
		}
		Expect(w.sql(ctx, relation("01JDW4Z9X8Y7W6V5T4S3R2QA00"))).To(Succeed())
		Expect(constraint(w.sql(ctx, relation("01JDW4Z9X8Y7W6V5T4S3R2QA01")))).To(Equal("relation_versions_one_active"))

		Expect(w.sql(ctx,
			`UPDATE relation_versions SET valid_to = $6 WHERE relation_id = '01JDW4Z9X8Y7W6V5T4S3R2QA00' AND valid_to IS NULL`,
			`INSERT INTO relation_versions (relation_id, revision, valid_from, kind, source_type, source_id, target_type, target_id, removed) VALUES ('01JDW4Z9X8Y7W6V5T4S3R2QA00', 2, $6, 'informs', 'record', $1, 'record', $2, true)`,
		)).To(Succeed())
		Expect(w.sql(ctx, relation("01JDW4Z9X8Y7W6V5T4S3R2QA02"))).To(Succeed(), "a removed relation does not block re-adding it with a new identity")
	})

	It("allows one current placement per subject and scope, the global scope included", func(ctx SpecContext) {
		w := newWorld(ctx)
		placement := func(id, scope string) string {
			return `INSERT INTO placements (id, subject_id, scope_area_id, created_seq) VALUES ('` + id + `', $3, ` + scope + `, $6);
			        INSERT INTO placement_versions (placement_id, revision, valid_from, subject_id, scope_area_id, rank) VALUES ('` + id + `', 1, $6, $3, ` + scope + `, 'a')`
		}
		Expect(w.sql(ctx, placement("01JDW4Z9X8Y7W6V5T4S3R2QB00", "NULL"))).To(Succeed())
		Expect(constraint(w.sql(ctx, placement("01JDW4Z9X8Y7W6V5T4S3R2QB01", "NULL")))).To(Equal("placement_versions_one_per_scope"), "two global placements of one subject")
		Expect(w.sql(ctx, placement("01JDW4Z9X8Y7W6V5T4S3R2QB02", "$5"))).To(Succeed(), "an area placement beside the global one")
		Expect(constraint(w.sql(ctx, placement("01JDW4Z9X8Y7W6V5T4S3R2QB03", "$5")))).To(Equal("placement_versions_one_per_scope"))
	})

	It("keeps external keys unique per resource type and namespace, not across types", func(ctx SpecContext) {
		w := newWorld(ctx)
		key := func(typ, id string) string {
			return `INSERT INTO external_keys (resource_type, namespace, key, resource_id, created_seq) VALUES ('` + typ + `', 'horizon.demo.v1', 'k', ` + id + `, $6)`
		}
		Expect(w.sql(ctx, key("record", "$1"))).To(Succeed())
		Expect(constraint(w.sql(ctx, key("record", "$2")))).To(Equal("external_keys_pkey"))
		Expect(w.sql(ctx, key("area", "$5"))).To(Succeed())
	})
})

var _ = Describe("Ranks", Label(testsupport.DBLabel), func() {
	It("order by byte value whatever the database's collation", func(ctx SpecContext) {
		w := newWorld(ctx)
		Expect(w.sql(ctx,
			`INSERT INTO areas (id, created_seq) VALUES ('01JDW4Z9X8Y7W6V5T4S3R2QC00', $6), ('01JDW4Z9X8Y7W6V5T4S3R2QC01', $6)`,
			`INSERT INTO area_versions (area_id, revision, valid_from, name, rank) VALUES ('01JDW4Z9X8Y7W6V5T4S3R2QC00', 1, $6, 'Lower', 'a'), ('01JDW4Z9X8Y7W6V5T4S3R2QC01', 1, $6, 'Upper', 'B')`,
		)).To(Succeed())
		var first string
		Expect(w.store.Pool().QueryRow(ctx, `SELECT name FROM area_versions WHERE rank IN ('a', 'B') ORDER BY rank LIMIT 1`).Scan(&first)).To(Succeed())
		Expect(first).To(Equal("Upper"), "'B' (0x42) sorts before 'a' (0x61)")
	})
})
