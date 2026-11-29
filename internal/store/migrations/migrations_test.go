package migrations_test

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/jackc/pgx/v5"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/steading-ai/horizon/internal/store/migrations"
	"github.com/steading-ai/horizon/internal/testsupport"
)

// exec runs one statement against a database, for laying state a spec
// needs, such as a raised floor.
func exec(ctx context.Context, url, sql string) {
	GinkgoHelper()
	conn, err := pgx.Connect(ctx, url)
	Expect(err).NotTo(HaveOccurred())
	defer conn.Close(ctx) //nolint:errcheck // single-statement session
	_, err = conn.Exec(ctx, sql)
	Expect(err).NotTo(HaveOccurred())
}

var _ = Describe("Migrating down", Label(testsupport.DBLabel), func() {
	It("leaves the database as it found it, and migrating up again restores the same schema", func(ctx SpecContext) {
		url := pg.EmptyDatabase(ctx)
		Expect(migrations.Migrate(ctx, url)).To(Succeed())
		before, err := testsupport.DumpSchema(ctx, url)
		Expect(err).NotTo(HaveOccurred())

		m, err := migrations.Open(ctx, url)
		Expect(err).NotTo(HaveOccurred())
		Expect(m.DownTo(ctx, 0)).To(Succeed())
		Expect(m.Close()).To(Succeed())

		conn, err := pgx.Connect(ctx, url)
		Expect(err).NotTo(HaveOccurred())
		defer conn.Close(ctx) //nolint:errcheck // spec session
		var tables, functions int
		Expect(conn.QueryRow(ctx, `SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND tablename <> 'goose_db_version'`).Scan(&tables)).To(Succeed())
		Expect(conn.QueryRow(ctx, `SELECT count(*) FROM pg_proc AS p JOIN pg_namespace AS n ON n.oid = p.pronamespace WHERE n.nspname = 'public'`).Scan(&functions)).To(Succeed())
		Expect(tables).To(BeZero(), "every Down drops what its Up created")
		Expect(functions).To(BeZero())

		Expect(migrations.Migrate(ctx, url)).To(Succeed())
		after, err := testsupport.DumpSchema(ctx, url)
		Expect(err).NotTo(HaveOccurred())
		Expect(after).To(Equal(before))
	})
})

var _ = Describe("Two migrators started at once", Label(testsupport.DBLabel), func() {
	It("both finish, and the schema is applied once", func(ctx SpecContext) {
		By("given an empty database whose migration lock another session holds")
		url := pg.EmptyDatabase(ctx)
		holder, err := pgx.Connect(ctx, url)
		Expect(err).NotTo(HaveOccurred())
		defer holder.Close(ctx) //nolint:errcheck // spec session
		_, err = holder.Exec(ctx, `SELECT pg_advisory_lock($1)`, migrations.LockID)
		Expect(err).NotTo(HaveOccurred())

		By("when two migrators start at the same moment")
		start := make(chan struct{})
		var wg sync.WaitGroup
		reports := make([]migrations.Report, 2)
		errs := make([]error, 2)
		for i := range 2 {
			wg.Go(func() {
				<-start
				reports[i], errs[i] = migrations.Apply(ctx, url)
			})
		}
		close(start)

		By("then neither applies anything while the lock is held, so both are waiting at once")
		conn, err := pgx.Connect(ctx, url)
		Expect(err).NotTo(HaveOccurred())
		defer conn.Close(ctx) //nolint:errcheck // spec session
		Consistently(func() bool {
			var exists bool
			Expect(conn.QueryRow(ctx, `SELECT to_regclass('instance') IS NOT NULL`).Scan(&exists)).To(Succeed())
			return exists
		}, "2500ms", "250ms").Should(BeFalse())

		By("and once it is released, both finish without error")
		_, err = holder.Exec(ctx, `SELECT pg_advisory_unlock($1)`, migrations.LockID)
		Expect(err).NotTo(HaveOccurred())
		wg.Wait()
		Expect(errs).To(HaveEach(Succeed()))

		By("and each migration was applied by exactly one of them, once")
		m, err := migrations.Open(ctx, url)
		Expect(err).NotTo(HaveOccurred())
		versions := m.Versions()
		Expect(m.Close()).To(Succeed())
		applied := append(append([]int64{}, reports[0].Applied...), reports[1].Applied...)
		Expect(applied).To(ConsistOf(versions))
		Expect(reports[0].Version).To(Equal(versions[len(versions)-1]))
		Expect(reports[1].Version).To(Equal(versions[len(versions)-1]))

		var duplicates int
		Expect(conn.QueryRow(ctx, `SELECT count(*) FROM (SELECT version_id FROM goose_db_version WHERE version_id > 0 AND is_applied GROUP BY version_id HAVING count(*) > 1) AS d`).Scan(&duplicates)).To(Succeed())
		Expect(duplicates).To(BeZero())
		var instances int
		Expect(conn.QueryRow(ctx, `SELECT count(*) FROM instance`).Scan(&instances)).To(Succeed())
		Expect(instances).To(Equal(1), "the instance was minted once")
	})
})

var _ = Describe("A schema whose floor is above this build", Label(testsupport.DBLabel), func() {
	It("is refused, with an error naming the floor and this build's newest migration", func(ctx SpecContext) {
		By("given a database migrated by a newer horizon that raised the floor past this build")
		url := pg.EmptyDatabase(ctx)
		Expect(migrations.Migrate(ctx, url)).To(Succeed())
		status, err := migrations.Inspect(ctx, url)
		Expect(err).NotTo(HaveOccurred())
		latest := status.Latest
		exec(ctx, url, `UPDATE schema_floor SET version = 999`)

		By("when this build inspects it, or tries to migrate it")
		status, err = migrations.Inspect(ctx, url)
		Expect(err).NotTo(HaveOccurred())
		_, applyErr := migrations.Apply(ctx, url)

		By("then both refuse with a floor error naming both versions")
		var floorErr *migrations.SchemaFloorError
		Expect(errors.As(status.Servable(), &floorErr)).To(BeTrue())
		Expect(floorErr.Floor).To(Equal(int64(999)))
		Expect(floorErr.Latest).To(Equal(latest))
		Expect(errors.As(applyErr, &floorErr)).To(BeTrue(), "%v", applyErr)
		Expect(applyErr.Error()).To(ContainSubstring("needs migration 999"))
		Expect(applyErr.Error()).To(ContainSubstring(fmt.Sprintf("this build's newest is %d", latest)))
	})
})
