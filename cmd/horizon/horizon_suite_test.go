package main_test

import (
	"context"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"

	"github.com/steading-ai/horizon/internal/testsupport"
)

func TestHorizon(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "horizon binary")
}

// pg is the server the specs make empty databases on, and binary the
// horizon built from this tree. The suite holds only db specs, since its
// setup starts PostgreSQL.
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
