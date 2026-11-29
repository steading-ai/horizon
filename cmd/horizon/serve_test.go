package main_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"

	"github.com/steading-ai/horizon/internal/testsupport"
)

// instance is a database and a socket path a spec runs horizon against,
// with an environment that names both and isolates the config file.
type instance struct {
	url    string
	socket string
	env    []string
}

func newInstance(url string) instance {
	GinkgoHelper()
	dir, err := os.MkdirTemp("", "hzb")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(os.RemoveAll, dir)
	socket := filepath.Join(dir, "h.sock")
	env := append(os.Environ(),
		"HORIZON_SOCKET="+socket,
		"HORIZON_DATABASE_URL="+url,
		"XDG_CONFIG_HOME="+filepath.Join(dir, "config"),
		"HORIZON_CONFIG=",
	)
	return instance{url: url, socket: socket, env: env}
}

// run runs horizon in the instance's environment and waits for it.
func (in instance) run(args ...string) *gexec.Session {
	GinkgoHelper()
	cmd := exec.Command(binary, args...)
	cmd.Env = in.env
	session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
	Expect(err).NotTo(HaveOccurred())
	return session.Wait(time.Minute)
}

// serve starts horizon serve and waits until it is ready.
func (in instance) serve(args ...string) *gexec.Session {
	GinkgoHelper()
	cmd := exec.Command(binary, append([]string{"serve"}, args...)...)
	cmd.Env = in.env
	session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { session.Terminate().Wait(15 * time.Second) })
	Eventually(session.Err, "30s").Should(gbytes.Say(`"msg":"ready"`))
	return session
}

// cliError is the JSON object a failure prints on stderr.
type cliError struct {
	Code           string            `json:"code"`
	Message        string            `json:"message"`
	Details        []json.RawMessage `json:"details"`
	IdempotencyKey string            `json:"idempotency_key"`
}

// errorOf reads the failure from the last line of stderr, which follows
// any log lines a server wrote there.
func errorOf(s *gexec.Session) cliError {
	GinkgoHelper()
	lines := strings.Split(strings.TrimSpace(string(s.Err.Contents())), "\n")
	var e cliError
	Expect(json.Unmarshal([]byte(lines[len(lines)-1]), &e)).To(Succeed(), string(s.Err.Contents()))
	return e
}

var _ = Describe("horizon serve and the capabilities command", Label(testsupport.DBLabel), func() {
	It("serves the advertised bounds over the socket to a bootstrapped uid, and refuses an unmapped one", func(ctx SpecContext) {
		in := newInstance(pg.DatabaseURL(ctx))
		in.serve()

		By("given an unmapped uid, the call fails as unauthenticated, naming horizon admin bootstrap")
		s := in.run("capabilities", "-o", "json")
		Expect(s).To(gexec.Exit(1))
		e := errorOf(s)
		Expect(e.Code).To(Equal("unauthenticated"))
		Expect(e.Message).To(ContainSubstring("horizon admin bootstrap"))
		Expect(e.Details).To(HaveLen(1))
		Expect(string(e.Details[0])).To(ContainSubstring(`"reason":"unauthenticated"`))

		By("given the uid bootstrapped, the call returns the bounds")
		Expect(in.run("admin", "bootstrap", "--name", "Spec person")).To(gexec.Exit(0))
		s = in.run("capabilities", "-o", "json")
		Expect(s).To(gexec.Exit(0))
		var caps struct {
			APIVersion string `json:"api_version"`
			Limits     struct {
				DefaultPageSize       int `json:"default_page_size"`
				MaxPageSize           int `json:"max_page_size"`
				MaxTraverseNodes      int `json:"max_traverse_nodes"`
				MaxChangesetMutations int `json:"max_changeset_mutations"`
			} `json:"limits"`
		}
		Expect(json.Unmarshal(s.Out.Contents(), &caps)).To(Succeed())
		Expect(caps.APIVersion).To(Equal("horizon.v1"))
		Expect(caps.Limits.DefaultPageSize).To(Equal(50))
		Expect(caps.Limits.MaxPageSize).To(Equal(200))
		Expect(caps.Limits.MaxTraverseNodes).To(Equal(500))
		Expect(caps.Limits.MaxChangesetMutations).To(Equal(100))
	})

	It("drains and exits cleanly on SIGTERM", func(ctx SpecContext) {
		in := newInstance(pg.DatabaseURL(ctx))
		session := in.serve()
		session.Signal(syscall.SIGTERM)
		Eventually(session, "15s").Should(gexec.Exit(0))
		Expect(string(session.Err.Contents())).To(ContainSubstring(`"msg":"stopped"`))
		_, err := os.Stat(in.socket)
		Expect(os.IsNotExist(err)).To(BeTrue(), "the socket is removed")
	})

	It("refuses to serve a schema whose floor is above this binary, naming both versions", func(ctx SpecContext) {
		url := pg.DatabaseURL(ctx)
		latest, err := testsupport.QueryInt64(ctx, url, `SELECT max(version_id) FROM goose_db_version`)
		Expect(err).NotTo(HaveOccurred())
		Expect(testsupport.Exec(ctx, url, `UPDATE schema_floor SET version = 999`)).To(Succeed())
		in := newInstance(url)
		cmd := exec.Command(binary, "serve")
		cmd.Env = in.env
		session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
		Expect(err).NotTo(HaveOccurred())
		Eventually(session, "30s").Should(gexec.Exit(1))
		Expect(errorOf(session).Message).To(SatisfyAll(
			ContainSubstring("refusing to serve"),
			ContainSubstring("needs migration 999"),
			ContainSubstring("this build's newest is "+strconv.FormatInt(latest, 10)),
		))
	})

	It("bootstraps an identity once, and reports the same principal when asked again", func(ctx SpecContext) {
		in := newInstance(pg.DatabaseURL(ctx))
		var first, again struct {
			PrincipalID string `json:"principal_id"`
			Created     bool   `json:"created"`
		}
		s := in.run("admin", "bootstrap", "--name", "Spec person")
		Expect(s).To(gexec.Exit(0))
		Expect(json.Unmarshal(s.Out.Contents(), &first)).To(Succeed())
		s = in.run("admin", "bootstrap", "--name", "Spec person")
		Expect(s).To(gexec.Exit(0))
		Expect(json.Unmarshal(s.Out.Contents(), &again)).To(Succeed())
		Expect(first.Created).To(BeTrue())
		Expect(again.Created).To(BeFalse())
		Expect(again.PrincipalID).To(Equal(first.PrincipalID))
	})
})

// check is one finding of horizon doctor.
type check struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
	Fix    string `json:"fix"`
}

func checksOf(s *gexec.Session) map[string]check {
	GinkgoHelper()
	var list []check
	Expect(json.Unmarshal(s.Out.Contents(), &list)).To(Succeed(), string(s.Out.Contents()))
	out := map[string]check{}
	for _, c := range list {
		out[c.Name] = c
	}
	return out
}

var _ = Describe("horizon doctor", Label(testsupport.DBLabel), func() {
	It("reports an unreachable service and an unauthenticated caller as distinct failures, each with a fix", func(ctx SpecContext) {
		in := newInstance(pg.DatabaseURL(ctx))

		By("given no service running, the service check fails and says to start one")
		s := in.run("doctor", "-o", "json")
		Expect(s).To(gexec.Exit(1))
		checks := checksOf(s)
		Expect(checks["service"].Status).To(Equal("fail"))
		Expect(checks["service"].Fix).To(ContainSubstring("horizon serve"))
		Expect(checks["authentication"].Status).To(Equal("skip"))

		By("given the service running but this uid unmapped, the authentication check fails and says to bootstrap")
		in.serve()
		s = in.run("doctor", "-o", "json")
		Expect(s).To(gexec.Exit(1))
		checks = checksOf(s)
		Expect(checks["service"].Status).To(Equal("ok"))
		Expect(checks["authentication"].Status).To(Equal("fail"))
		Expect(checks["authentication"].Fix).To(ContainSubstring("horizon admin bootstrap"))
		Expect(checks["database"].Status).To(Equal("ok"))

		By("given the uid bootstrapped, every check but the web UI passes")
		Expect(in.run("admin", "bootstrap", "--name", "Spec person")).To(gexec.Exit(0))
		s = in.run("doctor", "-o", "json")
		Expect(s).To(gexec.Exit(0))
		checks = checksOf(s)
		for _, name := range []string{"configuration", "service", "authentication", "database"} {
			Expect(checks[name].Status).To(Equal("ok"), name)
		}
		Expect(checks["web_ui"].Status).To(BeElementOf("ok", "warn"))
	})
})
