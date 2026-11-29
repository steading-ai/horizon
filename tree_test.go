package horizon_test

import (
	"os/exec"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// inherited reports whether an environment entry passes through to a
// command run in a copied checkout. git's variables would point it at this
// tree's index, and make's at this make's jobserver.
func inherited(kv string) bool {
	for _, prefix := range []string{"GIT_", "MAKE", "MFLAGS=", "GNUMAKEFLAGS="} {
		if strings.HasPrefix(kv, prefix) {
			return false
		}
	}
	return true
}

// runIn runs a command in dir and waits for it, failing the spec unless it
// exits zero.
func runIn(dir string, timeout time.Duration, name string, args ...string) {
	GinkgoHelper()
	session := startIn(dir, name, args...)
	Expect(session.Wait(timeout)).To(gexec.Exit(0))
}

// startIn starts a command in dir with the inherited environment.
func startIn(dir, name string, args ...string) *gexec.Session {
	GinkgoHelper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	for _, kv := range cmd.Environ() {
		if inherited(kv) {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
	Expect(err).NotTo(HaveOccurred())
	return session
}

// git runs a git command in a copied checkout with a fixed identity and no
// hooks, so it needs no configuration from the machine running the specs.
func git(dir string, args ...string) {
	GinkgoHelper()
	runIn(dir, time.Minute, "git", append([]string{
		"-c", "user.name=spec", "-c", "user.email=spec@example.invalid",
		"-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null", "-c", "maintenance.auto=false",
	}, args...)...)
}
