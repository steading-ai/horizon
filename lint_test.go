package horizon_test

import (
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// writeFile creates a file inside a copied checkout, making any directories
// it needs.
func writeFile(root, rel, content string) {
	GinkgoHelper()
	path := filepath.Join(root, rel)
	Expect(os.MkdirAll(filepath.Dir(path), 0o755)).To(Succeed())
	Expect(os.WriteFile(path, []byte(content), 0o644)).To(Succeed())
}

// makeIn runs make with args in the given checkout, made a git repository
// first because hk selects files through git, and waits for it to exit.
func makeIn(dir string, args ...string) *gexec.Session {
	GinkgoHelper()
	git(dir, "init", "--quiet")
	return startIn(dir, "make", args...).Wait(5 * time.Minute)
}

// storeStub is a store package for a copied checkout, so a file importing
// it compiles and the only thing wrong with it is the boundary it crosses.
const storeStub = "package store\n\n// Store stands in for the store.\ntype Store struct{}\n"

var _ = Describe("Lint and package boundaries", func() {
	It("make lint passes on the current tree", func() {
		Expect(makeIn(checkout(), "lint")).To(gexec.Exit(0))
	})

	It("A handler may not reach the store directly", func() {
		By(`given a copy of the tree with a file under "internal/server" importing "internal/store"`)
		dir := checkout()
		writeFile(dir, "internal/store/store.go", storeStub)
		writeFile(dir, "internal/server/handler.go",
			"package server\n\nimport \"github.com/steading-ai/horizon/internal/store\"\n\n// Handle reaches the store directly.\nvar Handle store.Store\n")

		By(`when I run "make lint"`)
		session := makeIn(dir, "lint")

		By("then it fails naming the file and the depguard rule")
		Expect(session).NotTo(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(SatisfyAll(
			ContainSubstring("internal/server/handler.go"),
			ContainSubstring("store-only-from-domain-and-admin"),
		))
	})

	It("The domain may not import pgx", func() {
		By("given a copy of the tree with a file in internal/domain that imports github.com/jackc/pgx/v5")
		dir := checkout()
		writeFile(dir, "internal/domain/around.go",
			"package domain\n\nimport \"github.com/jackc/pgx/v5\"\n\n// Around reaches PostgreSQL around the store.\nvar Around = pgx.ErrNoRows\n")

		By(`when I run "make lint"`)
		session := makeIn(dir, "lint")

		By("then it fails naming the file and the store boundary")
		Expect(session).NotTo(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(SatisfyAll(
			ContainSubstring("internal/domain/around.go"),
			ContainSubstring("pgx-only-in-store"),
		))
	})

	It("A spec may not use the testing package outside a suite file", func() {
		By("given a copy of the tree with a spec file that calls into testing")
		dir := checkout()
		writeFile(dir, "internal/version/plain_test.go",
			"package version_test\n\nimport \"testing\"\n\n// TestPlain is a go test, not a Ginkgo spec.\nfunc TestPlain(t *testing.T) { t.Log(\"plain\") }\n")

		By(`when I run "make lint"`)
		session := makeIn(dir, "lint")

		By("then it fails naming the file and the forbidigo rule")
		Expect(session).NotTo(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(SatisfyAll(
			ContainSubstring("internal/version/plain_test.go"),
			ContainSubstring("(forbidigo)"),
		))
	})
})

var _ = Describe("The unit specs", func() {
	It("fail, rather than pass, when a spec without the db label starts PostgreSQL", func() {
		By("given a copy of the tree with a suite whose unlabelled spec starts the harness")
		dir := checkout()
		writeFile(dir, "internal/probe/probe_suite_test.go", `package probe_test

import (
	"context"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/steading-ai/horizon/internal/testsupport"
)

func TestProbe(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "probe")
}

var _ = BeforeSuite(func(ctx context.Context) {
	pg, err := testsupport.Start(ctx, testsupport.MigrateHorizon)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(pg.Stop)
})

var _ = It("needs PostgreSQL but does not say so", func() {})
`)

		By(`when I run "make test-unit" over it`)
		session := makeIn(dir, "test-unit", "PKGS=./internal/probe")

		By("then it fails because no container runtime is reachable")
		Expect(session).NotTo(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(ContainSubstring("start postgres container"))
	})
})
