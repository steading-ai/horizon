package horizon_test

import (
	"os"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// readText reads a file from the repository root as a string.
func readText(name string) (string, error) {
	raw, err := os.ReadFile(name)
	return string(raw), err
}

// .github/workflows/verify-release.yml checks a published release with
// nothing but what the public can reach, so it must hold no power to
// change anything, and every check must name who it trusts.
var _ = Describe("The verify-release workflow", func() {
	var w workflow

	BeforeEach(func() {
		w = loadWorkflow("verify-release.yml")
	})

	It("is called or dispatched with a tag, and started by nothing else", func() {
		Expect(w.triggers()).To(ConsistOf("workflow_call", "workflow_dispatch"))
		for name, trigger := range w.On {
			Expect(trigger.Inputs).To(HaveKey("tag"), name)
		}
	})

	It("holds no write permission", func() {
		Expect(w.defaultPermissions()).NotTo(BeNil())
		Expect(w.defaultPermissions()).To(BeEmpty(), "top-level permissions are empty; each job states its own")
		for name, job := range w.Jobs {
			Expect(job.Permissions).NotTo(BeEmpty(), name)
			for scope, level := range job.Permissions {
				Expect(level).NotTo(Equal("write"), "%s: %s", name, scope)
			}
		}
	})

	It("passes nothing into a shell by interpolation", func() {
		for _, script := range w.scripts() {
			Expect(script).NotTo(ContainSubstring("${{"))
		}
	})

	It("trusts only the release workflow of this repository", func() {
		Expect(w.Env).To(HaveKeyWithValue("REPO", "steading-ai/horizon"))
		Expect(w.Env).To(HaveKeyWithValue("SIGNER", "steading-ai/horizon/.github/workflows/release.yml"))
	})

	It("pins the signer on every attestation check", func() {
		checks := 0
		for _, script := range w.scripts() {
			for _, command := range commands(script) {
				if strings.Contains(command, "gh attestation verify") {
					checks++
					Expect(command).To(ContainSubstring(`--signer-workflow "$SIGNER"`), command)
					Expect(command).To(ContainSubstring(`--source-ref "refs/tags/$TAG"`), command)
				}
			}
		}
		Expect(checks).To(BeNumerically(">=", 3), "provenance and SBOM of the archives, and the rpms' provenance")
	})

	// The check pkgs.stead.ing makes before it signs an rpm.
	It("checks each rpm's attestation as pkgs.stead.ing does", func() {
		var check string
		for _, step := range w.Jobs["verify"].Steps {
			if strings.Contains(step.Run, "assets/*.rpm") {
				check = step.Run
			}
		}
		Expect(check).NotTo(BeEmpty(), "the verify job checks no rpm")
		Expect(check).To(ContainSubstring("--deny-self-hosted-runners"))
	})

	It("installs the x86_64 rpm on Fedora and checks what it put in place", func() {
		job := w.Jobs["rpm"]
		Expect(job.Container.Image).To(MatchRegexp(`^registry\.fedoraproject\.org/fedora:\S+@sha256:[0-9a-f]{64}$`))
		Expect(job.Steps[0].Run).To(ContainSubstring(`rpm="horizon-$version-1.x86_64.rpm"`))
		var checks strings.Builder
		for _, step := range job.Steps {
			checks.WriteString(step.Run)
		}
		Expect(checks.String()).To(SatisfyAll(
			ContainSubstring("dnf -y install"),
			ContainSubstring(`test "$(horizon version)" = "$version"`),
			ContainSubstring("getent passwd horizon"),
			ContainSubstring("test -f /usr/lib/systemd/system/horizon.service"),
			ContainSubstring("test -f /etc/horizon/env"),
		))
	})

	It("installs every released platform with mise, by manifest and by asset name, with its skill and web UI", func() {
		install := w.Jobs["install"]
		var platforms []string
		for _, leg := range install.Strategy.Matrix.Include {
			platforms = append(platforms, leg["platform"])
		}
		Expect(platforms).To(ConsistOf(releasePlatforms))

		var script strings.Builder
		for _, step := range install.Steps {
			script.WriteString(step.Run)
		}
		Expect(script.String()).To(SatisfyAll(
			ContainSubstring(`mise use "packslip:`),
			ContainSubstring(`mise use "github:`),
			ContainSubstring("mise skills ls"),
			ContainSubstring(`select(.name == "web_ui" and .status == "ok")`),
		))
	})
})
