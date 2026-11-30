package main_test

import (
	"encoding/json"
	"net"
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
func (in instance) serve() *gexec.Session {
	GinkgoHelper()
	cmd := exec.Command(binary, "serve")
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

	It("tells systemd it is ready only once the schema is current, says why while it waits, and that it is stopping", func(ctx SpecContext) {
		url := pg.EmptyDatabase(ctx)
		in := newInstance(url)
		dir, err := os.MkdirTemp("", "hzn")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(os.RemoveAll, dir)
		notify := filepath.Join(dir, "notify.sock")
		conn, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: notify, Net: "unixgram"})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(conn.Close)
		// systemd sets WATCHDOG_PID to the service's own pid; left unset,
		// the interval is the process's whichever pid it gets.
		in.env = append(in.env, "NOTIFY_SOCKET="+notify, "WATCHDOG_USEC=600000")
		var notes []string
		read := func() []string {
			buf := make([]byte, 1024)
			for {
				_ = conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
				n, err := conn.Read(buf)
				if err != nil {
					return notes
				}
				notes = append(notes, string(buf[:n]))
			}
		}

		cmd := exec.Command(binary, "serve")
		cmd.Env = in.env
		session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { session.Kill().Wait() })

		By("waiting for the schema, and saying so")
		Eventually(read, "30s").Should(ContainElement(ContainSubstring("STATUS=waiting for the database: schema 0 is behind")))
		Consistently(read, "1s").ShouldNot(ContainElement(ContainSubstring("READY=1")))
		Expect(read()).To(ContainElement("WATCHDOG=1"), "alive while it waits")

		By("becoming ready once it is migrated")
		Expect(in.run("admin", "migrate")).To(gexec.Exit(0))
		Eventually(read, "30s").Should(ContainElement(MatchRegexp(`^READY=1\nSTATUS=serving; schema [0-9]+$`)))

		By("saying it is stopping when told to stop")
		session.Signal(syscall.SIGTERM)
		Eventually(session, "30s").Should(gexec.Exit(0))
		Expect(read()).To(ContainElement(HavePrefix("STOPPING=1")))
	})

	It("maps a uid and a tailnet node to one principal, idempotently, and refuses moving an identity between principals", func(ctx SpecContext) {
		in := newInstance(pg.DatabaseURL(ctx))
		person := jsonOut(in.run("admin", "bootstrap", "--uid", "4242", "--name", "A person"))
		Expect(person["created"]).To(BeTrue())
		id := person["principal_id"].(string)

		laptop := jsonOut(in.run("admin", "bootstrap", "--principal", id, "--tailnet-node", "nEXAMPLELAPTOP"))
		Expect(laptop).To(HaveKeyWithValue("principal_id", id))
		Expect(laptop).To(HaveKeyWithValue("display_name", "A person"))
		Expect(laptop).To(HaveKeyWithValue("scheme", "tailscale"))
		Expect(laptop["created"]).To(BeTrue())
		again := jsonOut(in.run("admin", "bootstrap", "--principal", id, "--tailnet-node", "nEXAMPLELAPTOP"))
		Expect(again["created"]).To(BeFalse(), "mapping it again changes nothing")

		By("refusing an identity already another principal's, an unknown principal, and a new name")
		other := jsonOut(in.run("admin", "bootstrap", "--uid", "4343", "--name", "Someone else"))
		moved := in.run("admin", "bootstrap", "--principal", other["principal_id"].(string), "--tailnet-node", "nEXAMPLELAPTOP")
		Expect(moved).To(gexec.Exit(1))
		Expect(string(moved.Err.Contents())).To(ContainSubstring("mapped to another principal"))
		Expect(in.run("admin", "bootstrap", "--principal", "01JNOSUCHPRINCIPAL00000000", "--uid", "4444")).To(gexec.Exit(1))
		Expect(in.run("admin", "bootstrap", "--principal", id, "--uid", "4545", "--name", "Renamed")).To(gexec.Exit(2))
	})

	It("refuses an OAuth client secret for a tailnet node with no tags, and tags without a node, as usage errors", func(ctx SpecContext) {
		in := newInstance(pg.DatabaseURL(ctx))
		in.env = append(in.env, "TS_AUTHKEY=tskey-client-example-secret")
		untagged := in.run("serve", "--tailnet-hostname", "horizon")
		Expect(untagged).To(gexec.Exit(2))
		Expect(string(untagged.Err.Contents())).To(SatisfyAll(ContainSubstring("OAuth client secret"), ContainSubstring("--tailnet-tag or HORIZON_TAILNET_TAGS")))
		nodeless := in.run("serve", "--tailnet-tag", "tag:service")
		Expect(nodeless).To(gexec.Exit(2))
		Expect(string(nodeless.Err.Contents())).To(ContainSubstring("--tailnet-hostname is not set"))
		badTag := in.run("serve", "--tailnet-hostname", "horizon", "--tailnet-tag", "service")
		Expect(badTag).To(gexec.Exit(2))
		Expect(string(badTag.Err.Contents())).To(ContainSubstring(`tailnet tag \"service\" is not tag:`))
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
