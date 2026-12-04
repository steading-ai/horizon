package horizon_test

import (
	"os"
	"path/filepath"
	"strings"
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

// golangciOnly narrows make lint to the golangci-lint step, which enforces
// every package boundary: depguard and forbidigo run inside it.
const golangciOnly = "HK_FLAGS=--step golangci-lint"

// makeIn runs make with args in the given checkout, made a git repository
// first because hk selects files through git, and waits for it to exit.
func makeIn(dir string, args ...string) *gexec.Session {
	GinkgoHelper()
	git(dir, "init", "--quiet")
	return startIn(dir, "make", args...).Wait(5 * time.Minute)
}

// Each of these runs lint in a copy of the tree, and lint is heavy: one
// golangci-lint, and the whole of it with the web UI's type-checked eslint
// and tsc beside. So they run one at a time, and a boundary is proven by the
// one step that enforces it.
var _ = Describe("Lint and package boundaries", Serial, func() {
	It("make lint passes on the current tree", func() {
		Expect(makeIn(checkout(), "lint")).To(gexec.Exit(0))
	})

	It("A handler may not reach the store directly", func() {
		By(`given a copy of the tree with a file under "internal/server" importing "internal/store"`)
		dir := checkout()
		writeFile(dir, "internal/server/handler.go",
			"package server\n\nimport \"github.com/steading-ai/horizon/internal/store\"\n\n// Handle reaches the store directly.\nvar Handle *store.Store\n")

		By(`when I run "make lint" for its golangci-lint step`)
		session := makeIn(dir, "lint", golangciOnly)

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

		By(`when I run "make lint" for its golangci-lint step`)
		session := makeIn(dir, "lint", golangciOnly)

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

		By(`when I run "make lint" for its golangci-lint step`)
		session := makeIn(dir, "lint", golangciOnly)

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

		By(`when I run "make lint" for its golangci-lint step`)
		session := makeIn(dir, "lint", golangciOnly)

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

		By(`when I run "make lint" for its golangci-lint step`)
		session := makeIn(dir, "lint", golangciOnly)

		By("then it fails naming the file and the forbidigo rule")
		Expect(session).NotTo(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(SatisfyAll(
			ContainSubstring("internal/admin/around.go"),
			ContainSubstring("for spec fixtures only"),
		))
	})

	It("Only the generator walks a service's procedures to build a surface", func() {
		By("given a copy of the tree with a non-test file in internal/cli that iterates HorizonService's methods")
		dir := checkout()
		writeFile(dir, "internal/cli/walk.go",
			"package cli\n\nimport horizonv1 \"github.com/steading-ai/horizon/gen/horizon/v1\"\n\n// Walk counts the procedures to build commands of its own.\nfunc Walk() int {\n\treturn horizonv1.File_horizon_v1_service_proto.Services().Get(0).Methods().Len()\n}\n")

		By(`when I run "make lint" for its golangci-lint step`)
		session := makeIn(dir, "lint", golangciOnly)

		By("then it fails naming the file and the generated surface")
		Expect(session).NotTo(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(SatisfyAll(
			ContainSubstring("internal/cli/walk.go"),
			ContainSubstring("the surface is generated"),
		))
	})

	It("The commented descriptor set is only for specs", func() {
		By("given a copy of the tree with a non-test file in internal/mcptools that imports internal/protodoc")
		dir := checkout()
		writeFile(dir, "internal/mcptools/doc.go",
			"package mcptools\n\nimport \"github.com/steading-ai/horizon/internal/protodoc\"\n\n// Doc reads a comment at run time.\nvar Doc = protodoc.Comment\n")

		By(`when I run "make lint" for its golangci-lint step`)
		session := makeIn(dir, "lint", golangciOnly)

		By("then it fails naming the file and the depguard rule")
		Expect(session).NotTo(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(SatisfyAll(
			ContainSubstring("internal/mcptools/doc.go"),
			ContainSubstring("protodoc-only-in-specs"),
		))
	})

	It("The generated surface may not lag the contract", func() {
		By("given a copy of the tree whose contract renames a command without regenerating")
		dir := checkout()
		service := filepath.Join(dir, "proto/horizon/v1/service.proto")
		raw, err := os.ReadFile(service)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(raw)).To(ContainSubstring(`path: "area get"`))
		Expect(os.WriteFile(service, []byte(strings.Replace(string(raw), `path: "area get"`, `path: "area show"`, 1)), 0o644)).To(Succeed())

		By(`when I run "make check-generated"`)
		session := makeIn(dir, "check-generated")

		By("then it fails saying the generated code is stale")
		Expect(session).NotTo(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(ContainSubstring("generated code is stale"))

		By("and a hand edit to a generated schema fails it the same way")
		dir = checkout()
		writeFile(dir, "gen/horizon/v1/horizonv1surface/schemas/get_resource.json", "{}\n")
		session = makeIn(dir, "check-generated")
		Expect(session).NotTo(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(ContainSubstring("generated code is stale"))
	})

	It("A spec may not use the testing package outside a suite file", func() {
		By("given a copy of the tree with a spec file that calls into testing")
		dir := checkout()
		writeFile(dir, "internal/version/plain_test.go",
			"package version_test\n\nimport \"testing\"\n\n// TestPlain is a go test, not a Ginkgo spec.\nfunc TestPlain(t *testing.T) { t.Log(\"plain\") }\n")

		By(`when I run "make lint" for its golangci-lint step`)
		session := makeIn(dir, "lint", golangciOnly)

		By("then it fails naming the file and the forbidigo rule")
		Expect(session).NotTo(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(SatisfyAll(
			ContainSubstring("internal/version/plain_test.go"),
			ContainSubstring("(forbidigo)"),
		))
	})

	It("A workflow may not interpolate untrusted input into a script", func() {
		By("given a copy of the tree with a workflow whose script expands a pull request's title")
		dir := checkout()
		writeFile(dir, ".github/workflows/greet.yml", `name: greet
on:
  pull_request:
permissions: {}
jobs:
  greet:
    runs-on: ubuntu-latest
    timeout-minutes: 5
    steps:
      - run: echo "${{ github.event.pull_request.title }}"
`)

		By(`when I run "make lint" for its jactionlint step`)
		session := makeIn(dir, "lint", "HK_FLAGS=--step jactionlint")

		By("then it fails naming the file and the injection")
		Expect(session).NotTo(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(SatisfyAll(
			ContainSubstring(".github/workflows/greet.yml"),
			ContainSubstring("github.event.pull_request.title"),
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

		By("then it fails, naming the label the spec lacks")
		Expect(session).NotTo(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(ContainSubstring(`HORIZON_TEST_UNIT_ONLY is set, so this run starts no PostgreSQL: label the specs that need it "db"`))
	})
})
