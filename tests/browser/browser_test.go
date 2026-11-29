package browser_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"

	"github.com/steading-ai/horizon/internal/testsupport"
)

// The browser specs (web/e2e) are Playwright tests. This suite gives them a
// real instance: a database of its own, horizon serve with a trusted
// loopback listener on a free port, and a control endpoint through which a
// spec resets the instance, runs the CLI, and stops or starts the server.
// Playwright runs in the container web/e2e/Containerfile builds, on the
// host's network so it reaches both. Every name and port is this run's own,
// so worktrees run the specs side by side.

// webDir is web/, from this package.
const webDir = "../../web"

// instance is the horizon the browser specs drive.
type instance struct {
	mu       sync.Mutex
	dir      string
	socket   string
	httpAddr string
	dbName   string
	dbURL    string
	server   *gexec.Session
}

func (in *instance) env() []string {
	return append(os.Environ(),
		"HORIZON_SOCKET="+in.socket,
		"HORIZON_DATABASE_URL="+in.dbURL,
		"XDG_CONFIG_HOME="+filepath.Join(in.dir, "config"),
		"HORIZON_CONFIG=",
	)
}

// run runs the CLI against the instance, with stdin, and returns its status
// and output.
func (in *instance) run(stdin string, args ...string) (int, string, string) {
	cmd := exec.Command(binary, args...)
	cmd.Env = in.env()
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	status := 0
	if exit, ok := err.(*exec.ExitError); ok {
		status = exit.ExitCode()
	} else if err != nil {
		status = -1
		stderr.WriteString(err.Error())
	}
	return status, stdout.String(), stderr.String()
}

func (in *instance) must(args ...string) {
	if status, _, stderr := in.run("", args...); status != 0 {
		panic(fmt.Sprintf("horizon %v exited %d: %s", args, status, stderr))
	}
}

// start runs horizon serve and waits until it is ready.
func (in *instance) start() {
	if in.server != nil {
		return
	}
	cmd := exec.Command(binary, "serve", "--http-address", in.httpAddr, "--http-trusted")
	cmd.Env = in.env()
	s, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
	Expect(err).NotTo(HaveOccurred())
	Eventually(s.Err, "30s").Should(gbytes.Say(`"msg":"ready"`))
	in.server = s
}

// stop stops horizon serve and waits for it to exit.
func (in *instance) stop() {
	if in.server == nil {
		return
	}
	// A server that has not exited in time is killed, not forgotten.
	if in.server.Terminate().Wait(15*time.Second).ExitCode() == -1 {
		in.server.Kill().Wait(5 * time.Second)
	}
	in.server = nil
}

// reset replaces the database with a fresh one, migrated and with this
// process's uid mapped to a principal, the demo seeded when asked.
func (in *instance) reset(ctx context.Context, demo bool) {
	in.stop()
	if in.dbName != "" {
		Expect(pg.DropDatabase(ctx, in.dbName)).To(Succeed())
	}
	in.dbName = "browser_" + strconv.FormatInt(time.Now().UnixNano(), 36)
	var err error
	in.dbURL, err = pg.CreateDatabase(ctx, in.dbName)
	Expect(err).NotTo(HaveOccurred())
	in.must("admin", "migrate")
	in.must("admin", "bootstrap", "--name", "Browser person")
	in.start()
	if demo {
		in.must("demo", "seed")
	}
}

// control serves the endpoint the browser specs call (web/e2e/control.ts).
func (in *instance) control(ctx context.Context) http.Handler {
	mux := http.NewServeMux()
	handle := func(path string, fn func(body []byte) (any, error)) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			defer GinkgoRecover()
			in.mu.Lock()
			defer in.mu.Unlock()
			var body bytes.Buffer
			_, _ = body.ReadFrom(r.Body)
			out, err := fn(body.Bytes())
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(out)
		})
	}
	handle("/reset", func(body []byte) (any, error) {
		var req struct{ Demo bool }
		if err := json.Unmarshal(body, &req); err != nil {
			return nil, err
		}
		in.reset(ctx, req.Demo)
		return map[string]bool{"ok": true}, nil
	})
	handle("/cli", func(body []byte) (any, error) {
		var req struct {
			Args  []string
			Stdin string
		}
		if err := json.Unmarshal(body, &req); err != nil {
			return nil, err
		}
		status, stdout, stderr := in.run(req.Stdin, req.Args...)
		return map[string]any{"status": status, "stdout": stdout, "stderr": stderr}, nil
	})
	handle("/stop", func([]byte) (any, error) { in.stop(); return map[string]bool{"ok": true}, nil })
	handle("/start", func([]byte) (any, error) { in.start(); return map[string]bool{"ok": true}, nil })
	return mux
}

// freeAddr is a loopback address with a port nothing listens on.
func freeAddr() string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	Expect(err).NotTo(HaveOccurred())
	defer func() { _ = l.Close() }()
	return l.Addr().String()
}

// image builds the Playwright image, tagged by the hash of its
// Containerfile, unless that image is already there.
func image() string {
	raw, err := os.ReadFile(filepath.Join(webDir, "e2e", "Containerfile"))
	Expect(err).NotTo(HaveOccurred())
	sum := sha256.Sum256(raw)
	tag := "localhost/horizon-playwright:" + hex.EncodeToString(sum[:])[:16]
	if exec.Command("podman", "image", "exists", tag).Run() == nil {
		return tag
	}
	build := exec.Command("podman", "build", "--tag", tag, "--file", "Containerfile", ".")
	build.Dir = filepath.Join(webDir, "e2e")
	s, err := gexec.Start(build, GinkgoWriter, GinkgoWriter)
	Expect(err).NotTo(HaveOccurred())
	Eventually(s, "20m").Should(gexec.Exit(0), "podman build of the Playwright image")
	return tag
}

var _ = Describe("The web UI in a browser", Label(testsupport.DBLabel, "browser"), func() {
	It("passes every Playwright spec in web/e2e", func(ctx SpecContext) {
		dir, err := os.MkdirTemp("", "hzw")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(os.RemoveAll, dir)
		in := &instance{dir: dir, socket: filepath.Join(dir, "h.sock"), httpAddr: freeAddr()}
		DeferCleanup(func(ctx context.Context) {
			in.mu.Lock()
			defer in.mu.Unlock()
			in.stop()
			if in.dbName != "" {
				_ = pg.DropDatabase(ctx, in.dbName)
			}
		})
		in.mu.Lock()
		in.reset(ctx, false)
		in.mu.Unlock()
		res, err := http.Get("http://" + in.httpAddr + "/")
		Expect(err).NotTo(HaveOccurred())
		_ = res.Body.Close()
		Expect(res.StatusCode).To(Equal(http.StatusOK), "the binary serves the built UI; make test-web builds it in")

		l, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		srv := &http.Server{Handler: in.control(ctx), ReadHeaderTimeout: 10 * time.Second}
		go func() { _ = srv.Serve(l) }()
		DeferCleanup(srv.Close)

		web, err := filepath.Abs(webDir)
		Expect(err).NotTo(HaveOccurred())
		name := "horizon-playwright-" + strconv.FormatInt(time.Now().UnixNano(), 36)
		args := []string{
			"run", "--rm", "--name", name, "--network=host", "--security-opt", "label=disable",
			"--volume", web + ":/work", "--workdir", "/work",
			"--env", "HORIZON_BASE_URL=http://" + in.httpAddr,
			"--env", "HORIZON_CONTROL_URL=http://" + l.Addr().String(),
			"--env", "CI=1",
			"--env", "HORIZON_RESULTS=test-results/" + name,
			"--env", "HORIZON_SCREENSHOTS=" + os.Getenv("HORIZON_SCREENSHOTS"),
			image(),
			"node", "node_modules/@playwright/test/cli.js", "test",
		}
		if focus := os.Getenv("HORIZON_PLAYWRIGHT_GREP"); focus != "" {
			args = append(args, "--grep", focus)
		}
		run := exec.Command("podman", args...)
		DeferCleanup(func() { _ = exec.Command("podman", "rm", "--force", "--ignore", name).Run() })
		s, err := gexec.Start(run, GinkgoWriter, GinkgoWriter)
		Expect(err).NotTo(HaveOccurred())
		Eventually(s, "15m").Should(gexec.Exit(), "the Playwright run")
		Expect(s.ExitCode()).To(Equal(0), "every Playwright spec passes; their output is above")
	})
})
