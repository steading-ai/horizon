package cli_test

import (
	"bytes"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/steading-ai/horizon/internal/cli"
	"github.com/steading-ai/horizon/internal/version"
)

// run executes horizon with args and returns its exit status, stdout, and
// stderr.
func run(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	status := cli.Run(args, strings.NewReader(""), &stdout, &stderr)
	return status, stdout.String(), stderr.String()
}

var _ = Describe("The command tree", func() {
	It("prints the build's version", func() {
		status, stdout, _ := run("version")
		Expect(status).To(Equal(0))
		Expect(stdout).To(Equal(version.String() + "\n"))
	})

	It("offers no completion command", func() {
		status, _, stderr := run("completion", "bash")
		Expect(status).To(Equal(2))
		Expect(stderr).To(ContainSubstring(`unknown command "completion"`))
	})

	It("exits 2 on an unknown flag, without printing usage", func() {
		status, stdout, stderr := run("--no-such-flag")
		Expect(status).To(Equal(2))
		Expect(stdout).To(BeEmpty())
		Expect(stderr).To(ContainSubstring("unknown flag"))
		Expect(stderr).NotTo(ContainSubstring("Usage:"))
	})

	It("prints help with no arguments", func() {
		status, stdout, _ := run()
		Expect(status).To(Equal(0))
		Expect(stdout).To(ContainSubstring("horizon"))
		Expect(stdout).To(ContainSubstring("version"))
	})
})
