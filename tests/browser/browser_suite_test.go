package browser_test

import (
	"context"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"

	"github.com/steading-ai/horizon/internal/testsupport"
)

func TestBrowser(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "browser")
}

// pg is the server the instance's databases are made on, and binary the
// horizon built from this tree, with the web UI make test-web built into
// it. The suite holds only db specs, since its setup starts PostgreSQL.
var (
	pg     *testsupport.Postgres
	binary string
)

var _ = SynchronizedBeforeSuite(func(ctx context.Context) []byte {
	started, err := testsupport.Start(ctx, testsupport.MigrateHorizon)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(started.Stop)
	return []byte(started.URL())
}, func(ctx context.Context, handoff []byte) {
	var err error
	pg, err = testsupport.Attach(ctx, string(handoff))
	Expect(err).NotTo(HaveOccurred())
	binary, err = gexec.Build("github.com/steading-ai/horizon/cmd/horizon")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(gexec.CleanupBuildArtifacts)
})
