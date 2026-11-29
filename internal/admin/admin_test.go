package admin_test

import (
	"context"
	"errors"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/steading-ai/horizon/internal/admin"
	"github.com/steading-ai/horizon/internal/store"
	"github.com/steading-ai/horizon/internal/store/migrations"
	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("Opening a database to serve", Label(testsupport.DBLabel), func() {
	It("opens one migrated to this build", func(ctx SpecContext) {
		url := pg.EmptyDatabase(ctx)
		_, err := admin.Migrate(ctx, url)
		Expect(err).NotTo(HaveOccurred())
		s, err := admin.OpenServable(ctx, url)
		Expect(err).NotTo(HaveOccurred())
		defer s.Close()
		Expect(s.Ping(ctx)).To(Succeed())
	})

	It("refuses one not yet migrated, saying how to migrate it", func(ctx SpecContext) {
		_, err := admin.OpenServable(ctx, pg.EmptyDatabase(ctx))
		var behind *migrations.SchemaBehindError
		Expect(errors.As(err, &behind)).To(BeTrue(), "%v", err)
		Expect(err).To(MatchError(ContainSubstring("horizon admin migrate")))
	})

	It("refuses one whose floor is above this build, naming both versions", func(ctx SpecContext) {
		url := pg.EmptyDatabase(ctx)
		report, err := admin.Migrate(ctx, url)
		Expect(err).NotTo(HaveOccurred())
		s, err := store.Open(ctx, url)
		Expect(err).NotTo(HaveOccurred())
		Expect(s.WithTx(ctx, func(ctx context.Context, tx store.Tx) error {
			_, err := store.Raw(tx).Exec(ctx, `UPDATE schema_floor SET version = $1`, report.Version+1)
			return err
		})).To(Succeed())
		s.Close()

		_, err = admin.OpenServable(ctx, url)
		var floor *migrations.SchemaFloorError
		Expect(errors.As(err, &floor)).To(BeTrue(), "%v", err)
		Expect(floor.Floor).To(Equal(report.Version + 1))
		Expect(floor.Latest).To(Equal(report.Version))
	})
})
