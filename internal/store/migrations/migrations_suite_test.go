package migrations_test

import (
	"context"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/steading-ai/horizon/internal/testsupport"
)

func TestMigrations(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "migrations")
}

// pg is the server the specs make empty databases on. Its template stays
// unmigrated: these specs migrate for themselves. The suite holds only db
// specs, since its setup starts PostgreSQL.
var pg *testsupport.Postgres

var _ = SynchronizedBeforeSuite(func(ctx context.Context) []byte {
	started, err := testsupport.Start(ctx, nil)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(started.Stop)
	return []byte(started.URL())
}, func(ctx context.Context, handoff []byte) {
	var err error
	pg, err = testsupport.Attach(ctx, string(handoff))
	Expect(err).NotTo(HaveOccurred())
})
