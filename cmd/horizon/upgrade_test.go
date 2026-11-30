package main_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"

	"github.com/steading-ai/horizon/internal/testsupport"
)

// releases are the repository's release tags, oldest first.
func releases() []string {
	GinkgoHelper()
	if err := exec.Command("git", "rev-parse", "--is-inside-work-tree").Run(); err != nil {
		Skip("not a git checkout, so there are no release tags to build")
	}
	out, err := exec.Command("git", "tag", "--list", "v*", "--sort=version:refname").Output()
	Expect(err).NotTo(HaveOccurred())
	return strings.Fields(string(out))
}

// buildRelease builds the horizon a release tag shipped, from the tag's own
// tree, and returns the binary's path.
func buildRelease(tag string) string {
	GinkgoHelper()
	dir := GinkgoT().TempDir()
	// git archive run in a subdirectory, as a spec of this package is,
	// archives only that subdirectory, so it runs from the top.
	top, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	Expect(err).NotTo(HaveOccurred())
	archive := exec.Command("sh", "-c", `git archive "$1" | tar -x -C "$2"`, "sh", tag, dir)
	archive.Dir = strings.TrimSpace(string(top))
	out, err := archive.CombinedOutput()
	Expect(err).NotTo(HaveOccurred(), string(out))
	bin := filepath.Join(GinkgoT().TempDir(), "horizon-"+tag)
	build := exec.Command("go", "build", "-o", bin, "./cmd/horizon")
	build.Dir = dir
	out, err = build.CombinedOutput()
	Expect(err).NotTo(HaveOccurred(), string(out))
	return bin
}

// runWith runs bin in the instance's environment and waits for it.
func (in instance) runWith(bin string, args ...string) *gexec.Session {
	GinkgoHelper()
	cmd := exec.Command(bin, args...)
	cmd.Env = in.env
	session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
	Expect(err).NotTo(HaveOccurred())
	return session.Wait(time.Minute)
}

// serveWith starts bin serve and returns what stops it.
func (in instance) serveWith(bin string) func() {
	GinkgoHelper()
	cmd := exec.Command(bin, "serve")
	cmd.Env = in.env
	session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
	Expect(err).NotTo(HaveOccurred())
	stop := func() { session.Terminate().Wait(15 * time.Second) }
	DeferCleanup(stop)
	Eventually(session.Err, "30s").Should(gbytes.Say(`"msg":"ready"`))
	return stop
}

// tableRows is every table and its rows, from a snapshot this build took:
// a snapshot reads whatever schema the database is at, so a release that
// predates the command is counted the same way.
func (in instance) tableRows() map[string]float64 {
	GinkgoHelper()
	file := filepath.Join(GinkgoT().TempDir(), "rows.snapshot")
	s := in.run("admin", "snapshot", "--file", file)
	Expect(s).To(gexec.Exit(0))
	rows := map[string]float64{}
	for _, t := range jsonOut(s)["tables"].([]any) {
		t := t.(map[string]any)
		rows[t["name"].(string)] = t["rows"].(float64)
	}
	Expect(os.Remove(file)).To(Succeed())
	return rows
}

// upgradeFrom populates a database with old, every table holding rows,
// then migrates it with this build and checks that every row is kept and
// the service serves it.
func upgradeFrom(ctx context.Context, old string) {
	GinkgoHelper()
	in := newInstance(pg.EmptyDatabase(ctx))
	Expect(in.runWith(old, "admin", "migrate")).To(gexec.Exit(0))
	Expect(in.runWith(old, "admin", "bootstrap", "--name", "Spec person")).To(gexec.Exit(0))
	stop := in.serveWith(old)
	Expect(in.runWith(old, "demo", "seed")).To(gexec.Exit(0))
	Expect(in.runWith(old, "area", "create", "--name", "Kept across the upgrade", "--idempotency-key", "kept-across-the-upgrade")).To(gexec.Exit(0))
	stop()

	before := in.tableRows()
	for name, n := range before {
		Expect(n).To(BeNumerically(">", 0), "the populated schema holds rows in %s", name)
	}

	Expect(in.run("admin", "migrate")).To(gexec.Exit(0))
	after := in.tableRows()
	for name, n := range before {
		if name == "goose_db_version" {
			Expect(after[name]).To(BeNumerically(">=", n), name)
			continue
		}
		Expect(after).To(HaveKeyWithValue(name, n), "the upgrade kept every row of %s", name)
	}
	in.serve()
	Expect(jsonOut(in.run("record", "list", "-o", "json"))["records"]).NotTo(BeEmpty())
	Expect(checksOf(in.run("doctor", "-o", "json"))["schema"].Status).To(Equal("ok"))
}

var _ = Describe("Upgrading a populated database", Label(testsupport.DBLabel), func() {
	It("migrates from every released schema, keeping every row", func(ctx SpecContext) {
		tags := releases()
		By("from each of " + strings.Join(append([]string{"no release yet:"}, tags...), " "))
		for _, tag := range tags {
			upgradeFrom(ctx, buildRelease(tag))
		}
	})

	It("populates every table, proven by upgrading this build to itself", func(ctx SpecContext) {
		upgradeFrom(ctx, binary)
	})
})
