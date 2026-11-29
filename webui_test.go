package horizon_test

import (
	"encoding/json"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("A binary built without the web UI", func() {
	It("still builds, and doctor reports the UI's assets as absent", func() {
		By("given a copy of the tree, whose UI directory holds only the placeholder git tracks")
		dir := checkout()
		matches, err := filepath.Glob(filepath.Join(dir, "internal/webui/dist/*"))
		Expect(err).NotTo(HaveOccurred())
		Expect(matches).To(ConsistOf(filepath.Join(dir, "internal/webui/dist/.keep")), "only the placeholder is tracked")

		By("when go build builds it without make build's UI step")
		bin := filepath.Join(GinkgoT().TempDir(), "horizon")
		build := exec.Command("go", "build", "-o", bin, "./cmd/horizon")
		build.Dir = dir
		out, err := build.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(out))

		By("then doctor says the web UI is absent, with how to build it in")
		doctor := exec.Command(bin, "doctor", "-o", "json", "--socket", filepath.Join(GinkgoT().TempDir(), "none.sock"))
		raw, _ := doctor.Output()
		var checks []struct{ Name, Status, Detail, Fix string }
		Expect(json.Unmarshal(raw, &checks)).To(Succeed(), string(raw))
		found := false
		for _, c := range checks {
			if c.Name == "web_ui" {
				found = true
				Expect(c.Status).To(Equal("warn"))
				Expect(c.Detail).To(ContainSubstring("built without the web UI"))
				Expect(c.Fix).To(ContainSubstring("make build"))
			}
		}
		Expect(found).To(BeTrue(), "doctor has a web_ui check")
	})
})
