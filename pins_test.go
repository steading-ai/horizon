package horizon_test

import (
	"os"
	"regexp"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// pinnedIn returns the one thing the pattern's group captures in a file.
func pinnedIn(file, pattern string) string {
	GinkgoHelper()
	raw, err := os.ReadFile(file)
	Expect(err).NotTo(HaveOccurred())
	found := regexp.MustCompile(pattern).FindAllSubmatch(raw, -1)
	Expect(found).To(HaveLen(1), "%s holds one match of %s", file, pattern)
	return string(found[0][1])
}

// Some versions are written down twice because two things read them; these
// specs fail a change that moves only one.
var _ = Describe("A version pinned in two files", func() {
	It("is one Go toolchain: the one mise installs is the one go.mod names", func() {
		Expect(pinnedIn("mise.toml", `(?m)^go = "([^"]+)"$`)).To(Equal(pinnedIn("go.mod", `(?m)^go (\S+)$`)))
	})

	It("is one Playwright: the browser image installs the version the specs import", func() {
		Expect(pinnedIn("web/e2e/Containerfile", `@playwright/test@(\d+\.\d+\.\d+)`)).To(Equal(pinnedIn("web/package.json", `"@playwright/test": "([^"]+)"`)))
	})

	It("is one pnpm: the one mise installs is the one web/package.json's packageManager names", func() {
		Expect(pinnedIn("web/package.json", `"packageManager": "pnpm@([^"]+)"`)).To(Equal(pinnedIn("mise.toml", `(?m)^pnpm = "([^"]+)"$`)))
	})

	It("is one Node: the browser image runs the version mise installs", func() {
		Expect(pinnedIn("web/e2e/Containerfile", `(?m)^FROM \S+/node:(\d+\.\d+\.\d+)-`)).To(Equal(pinnedIn("mise.toml", `(?m)^node = "([^"]+)"$`)))
		Expect(pinnedIn("web/e2e/Containerfile", `(?m)^FROM (\S+)$`)).To(MatchRegexp(`@sha256:[0-9a-f]{64}$`), "the image is pinned by digest")
	})

	It("is one PostgreSQL image: the database specs start the one compose.yaml runs", func() {
		image := pinnedIn("compose.yaml", `(?m)^\s+image: (\S*/postgres:\S+)$`)
		Expect(image).To(MatchRegexp(`@sha256:[0-9a-f]{64}$`), "the image is pinned by digest")
		Expect(pinnedIn("internal/testsupport/postgres.go", `(?m)^const postgresImage = "([^"]+)"$`)).To(Equal(image))
	})
})
