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

var _ = Describe("Lint and package boundaries", func() {
	It("make lint passes on the current tree", func() {
		Expect(makeIn(checkout(), "lint")).To(gexec.Exit(0))
	})

	It("A handler may not reach the store directly", func() {
		By(`given a copy of the tree with a file under "internal/server" importing "internal/store"`)
		dir := checkout()
		writeFile(dir, "internal/server/handler.go",
			"package server\n\nimport \"github.com/steading-ai/horizon/internal/store\"\n\n// Handle reaches the store directly.\nvar Handle *store.Store\n")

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

	It("The domain may not reach the network", func() {
		By("given a copy of the tree with a file in internal/domain that imports net/http")
		dir := checkout()
		writeFile(dir, "internal/domain/fetch.go",
			"package domain\n\nimport \"net/http\"\n\n// Fetch would dereference a reference URI.\nvar Fetch = http.Get\n")

		By(`when I run "make lint"`)
		session := makeIn(dir, "lint")

		By("then it fails naming the file and the network boundary")
		Expect(session).NotTo(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(SatisfyAll(
			ContainSubstring("internal/domain/fetch.go"),
			ContainSubstring("no-network-in-domain"),
		))
	})

	It("The raw transaction is only for specs", func() {
		By("given a copy of the tree with a non-test file in internal/domain that calls store.Raw")
		dir := checkout()
		writeFile(dir, "internal/domain/around.go",
			"package domain\n\nimport (\n\t\"context\"\n\n\t\"github.com/steading-ai/horizon/internal/store\"\n)\n\n// Around sends SQL around the store.\nfunc Around(ctx context.Context, tx store.Tx) error {\n\t_, err := store.Raw(tx).Exec(ctx, \"SELECT 1\")\n\treturn err\n}\n")

		By(`when I run "make lint"`)
		session := makeIn(dir, "lint")

		By("then it fails naming the file and the forbidigo rule")
		Expect(session).NotTo(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(SatisfyAll(
			ContainSubstring("internal/domain/around.go"),
			ContainSubstring("for spec fixtures only"),
		))
	})

	It("The store's pool is only for specs", func() {
		By("given a copy of the tree with a non-test file in internal/admin that reaches the store's pool")
		dir := checkout()
		writeFile(dir, "internal/admin/around.go",
			"package admin\n\nimport \"github.com/steading-ai/horizon/internal/store\"\n\n// Around reaches the pool around the store.\nfunc Around(s *store.Store) { _ = s.Pool() }\n")

		By(`when I run "make lint"`)
		session := makeIn(dir, "lint")

		By("then it fails naming the file and the forbidigo rule")
		Expect(session).NotTo(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(SatisfyAll(
			ContainSubstring("internal/admin/around.go"),
			ContainSubstring("for spec fixtures only"),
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
