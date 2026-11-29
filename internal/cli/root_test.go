package cli_test

import (
	"bytes"
	"encoding/json"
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

// failure is the JSON object a failure prints on stderr.
type failure struct {
	Code           string            `json:"code"`
	Message        string            `json:"message"`
	Details        []json.RawMessage `json:"details"`
	IdempotencyKey string            `json:"idempotency_key"`
}

func failureOf(stderr string) failure {
	GinkgoHelper()
	var f failure
	Expect(json.Unmarshal([]byte(stderr), &f)).To(Succeed(), stderr)
	return f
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
		Expect(failureOf(stderr).Message).To(ContainSubstring(`unknown command "completion"`))
	})

	It("exits 2 on an unknown flag, with one JSON object on stderr and no usage text", func() {
		status, stdout, stderr := run("--no-such-flag")
		Expect(status).To(Equal(2))
		Expect(stdout).To(BeEmpty())
		f := failureOf(stderr)
		Expect(f.Code).To(Equal("invalid_argument"))
		Expect(f.Message).To(ContainSubstring("unknown flag"))
		Expect(stderr).NotTo(ContainSubstring("Usage:"))
	})

	It("prints help with no arguments", func() {
		status, stdout, _ := run()
		Expect(status).To(Equal(0))
		Expect(stdout).To(ContainSubstring("horizon"))
		Expect(stdout).To(ContainSubstring("serve"))
	})

	It("exits 1 with the unreachable service on stderr when nothing listens, naming a minted idempotency key for a mutation", func() {
		dir := GinkgoT().TempDir()
		status, _, stderr := run("area", "create", "--name", "Writing", "--socket", dir+"/none.sock", "--config", writeEmptyConfig(dir))
		Expect(status).To(Equal(1))
		f := failureOf(stderr)
		Expect(f.Code).To(Equal("unavailable"))
		Expect(f.Message).To(ContainSubstring("is horizon serve running?"))
		Expect(f.IdempotencyKey).To(HaveLen(26), "a retry of the same intended action reuses the key")
	})

	DescribeTable("serve refuses settings that contradict each other, as usage errors",
		func(want string, args ...string) {
			dir := GinkgoT().TempDir()
			status, _, stderr := run(append([]string{"serve", "--database-url", "postgres://unused", "--config", writeEmptyConfig(dir)}, args...)...)
			Expect(status).To(Equal(2))
			Expect(failureOf(stderr).Message).To(ContainSubstring(want))
		},
		Entry("trust without a listener", "--http-trusted needs --http-address", "--http-trusted"),
		Entry("CORS without the tailnet", "applies to the tailnet listener only", "--cors-origin", "https://ui.example"),
		Entry("a CORS origin that could never match", "not a lower-case http or https origin", "--cors-origin", "https://ui.example/", "--tailnet-hostname", "h"),
	)

	It("is a usage error to give an enum flag a value it does not have, naming the legal ones", func() {
		dir := GinkgoT().TempDir()
		status, _, stderr := run("roadmap", "show", "--archive", "sometimes", "--socket", dir+"/none.sock", "--config", writeEmptyConfig(dir))
		Expect(status).To(Equal(2))
		Expect(failureOf(stderr).Message).To(SatisfyAll(ContainSubstring(`"sometimes"`), ContainSubstring("include")))
	})
})

var _ = Describe("Too many positional arguments", func() {
	It("is a usage error, exiting 2 before anything is called", func() {
		status, _, stderr := run("record", "get", "one", "two")
		Expect(status).To(Equal(2))
		Expect(stderr).To(ContainSubstring(`"code":"invalid_argument"`))
		Expect(stderr).To(ContainSubstring("accepts at most 1 arg"))
	})
})
