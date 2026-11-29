package horizon_test

import (
	"os"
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
