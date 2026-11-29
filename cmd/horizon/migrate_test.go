package main_test

import (
	"encoding/json"
	"os/exec"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"

	"github.com/steading-ai/horizon/internal/testsupport"
)

// horizon runs the built binary and waits for it to exit.
func horizon(args ...string) *gexec.Session {
	GinkgoHelper()
	session, err := gexec.Start(exec.Command(binary, args...), GinkgoWriter, GinkgoWriter)
	Expect(err).NotTo(HaveOccurred())
	return session.Wait(time.Minute)
}

var _ = Describe("horizon admin migrate", Label(testsupport.DBLabel), func() {
	It("migrates an empty database and prints what it applied as JSON, then applies nothing", func(ctx SpecContext) {
		url := pg.EmptyDatabase(ctx)

		session := horizon("admin", "migrate", "--database-url", url)
		Expect(session).To(gexec.Exit(0))
		var report struct {
			Applied []int64 `json:"applied"`
			Version int64   `json:"version"`
		}
		Expect(json.Unmarshal(session.Out.Contents(), &report)).To(Succeed())
		Expect(report.Applied).NotTo(BeEmpty())
		Expect(report.Version).To(Equal(report.Applied[len(report.Applied)-1]))

		session = horizon("admin", "migrate", "--database-url", url)
		Expect(session).To(gexec.Exit(0))
		Expect(json.Unmarshal(session.Out.Contents(), &report)).To(Succeed())
		Expect(report.Applied).To(BeEmpty())
	})

	It("refuses a schema whose floor is above this binary, naming both versions", func(ctx SpecContext) {
		By("given a database a newer horizon migrated and raised the floor of")
		url := pg.EmptyDatabase(ctx)
		Expect(horizon("admin", "migrate", "--database-url", url)).To(gexec.Exit(0))
		latest, err := testsupport.QueryInt64(ctx, url, `SELECT max(version_id) FROM goose_db_version`)
		Expect(err).NotTo(HaveOccurred())
		Expect(testsupport.Exec(ctx, url, `UPDATE schema_floor SET version = 999`)).To(Succeed())

		By("when this binary is asked to migrate it")
		session := horizon("admin", "migrate", "--database-url", url)

		By("then it exits 1, naming the floor and its own newest migration")
		Expect(session).To(gexec.Exit(1))
		Expect(string(session.Err.Contents())).To(SatisfyAll(
			ContainSubstring("needs migration 999"),
			MatchRegexp(`this build's newest is %d\b`, latest),
		))
	})

	It("is a usage error without --database-url", func() {
		Expect(horizon("admin", "migrate")).To(gexec.Exit(2))
	})
})
