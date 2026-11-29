package horizon_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// A released migration never changes, and a down is the development
// convenience that undoes one, so every migration carries both halves.
// Whether each Down really reverses its Up is the migrations suite's db
// spec; this one needs no database.
var _ = Describe("Every migration", func() {
	It("has an Up section and a nonempty Down section", func() {
		names, err := filepath.Glob("internal/store/migrations/*.sql")
		Expect(err).NotTo(HaveOccurred())
		Expect(names).NotTo(BeEmpty())
		for _, name := range names {
			raw, err := os.ReadFile(name)
			Expect(err).NotTo(HaveOccurred())
			up, down, found := strings.Cut(string(raw), "-- +goose Down")
			Expect(found).To(BeTrue(), "%s has no Down", name)
			Expect(up).To(ContainSubstring("-- +goose Up"), name)
			Expect(strings.TrimSpace(down)).NotTo(BeEmpty(), "%s has an empty Down", name)
		}
	})
})

// changedReleasedMigrations lists every migration a release tag in the
// repository at dir shipped that the working tree no longer holds exactly,
// as tag:path.
func changedReleasedMigrations(dir string) []string {
	GinkgoHelper()
	if err := exec.Command("git", "-C", dir, "rev-parse", "--is-inside-work-tree").Run(); err != nil {
		Skip("not a git checkout, so there are no release tags to compare against")
	}
	tags := strings.Fields(gitOut(dir, "tag", "--list", "v*"))
	var changed []string
	for _, tag := range tags {
		for _, path := range strings.Fields(gitOut(dir, "ls-tree", "--name-only", tag, "internal/store/migrations/")) {
			if !strings.HasSuffix(path, ".sql") {
				continue
			}
			shipped := gitOut(dir, "show", tag+":"+path)
			now, err := os.ReadFile(filepath.Join(dir, path))
			if err != nil || string(now) != shipped {
				changed = append(changed, tag+":"+path)
			}
		}
	}
	return changed
}

// gitOut runs git in dir and returns what it printed.
func gitOut(dir string, args ...string) string {
	GinkgoHelper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	Expect(err).NotTo(HaveOccurred(), "git %s", strings.Join(args, " "))
	return string(out)
}

var _ = Describe("A released migration", func() {
	It("never changes once a release tag ships it", func() {
		Expect(changedReleasedMigrations(".")).To(BeEmpty())
	})

	It("is caught when it changes, proven against a tagged copy of the tree", func() {
		By("given a copy of the tree released as a tag, with a shipped migration then edited")
		dir := checkout()
		git(dir, "init", "--quiet")
		git(dir, "add", "-A")
		git(dir, "commit", "--quiet", "-m", "release")
		git(dir, "tag", "v0.0.0-spec")
		names, err := filepath.Glob(filepath.Join(dir, "internal/store/migrations/*.sql"))
		Expect(err).NotTo(HaveOccurred())
		Expect(names).NotTo(BeEmpty())
		raw, err := os.ReadFile(names[0])
		Expect(err).NotTo(HaveOccurred())
		Expect(os.WriteFile(names[0], append(raw, []byte("\n-- an edit after release\n")...), 0o644)).To(Succeed())

		By("then the edit is named")
		rel, err := filepath.Rel(dir, names[0])
		Expect(err).NotTo(HaveOccurred())
		Expect(changedReleasedMigrations(dir)).To(Equal([]string{"v0.0.0-spec:" + rel}))
	})
})
