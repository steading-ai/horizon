package acceptance_test

import (
	"context"
	"encoding/json"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"

	"github.com/steading-ai/horizon/internal/testsupport"
)

// The acceptance scenarios of docs/acceptance.md, end to end: the built
// binary serves each scenario over a database of its own, and the
// scenario drives it through the clients a person and an agent use, the
// CLI and MCP, as tests/acceptance/scenarios.md maps.
func TestAcceptance(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "acceptance")
}

// pg is the server scenarios make their databases on, and binary the
// horizon built from this tree. The suite holds only db specs, since its
// setup starts PostgreSQL.
var (
	pg     *testsupport.Postgres
	binary string
)

// The binary is built once, on the first process, and handed to every
// process with the database server: a build per parallel process would
// multiply the build's memory by the process count.
var _ = SynchronizedBeforeSuite(func(ctx context.Context) []byte {
	started, err := testsupport.Start(ctx, testsupport.MigrateHorizon)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(started.Stop)
	built, err := gexec.Build("github.com/steading-ai/horizon/cmd/horizon")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(gexec.CleanupBuildArtifacts)
	out, err := json.Marshal(handoff{URL: started.URL(), Binary: built})
	Expect(err).NotTo(HaveOccurred())
	return out
}, func(ctx context.Context, raw []byte) {
	var h handoff
	Expect(json.Unmarshal(raw, &h)).To(Succeed())
	var err error
	pg, err = testsupport.Attach(ctx, h.URL)
	Expect(err).NotTo(HaveOccurred())
	binary = h.Binary
})

// handoff is what the first process gives the others.
type handoff struct {
	URL    string `json:"url"`
	Binary string `json:"binary"`
}
