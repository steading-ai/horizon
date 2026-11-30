package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
	"google.golang.org/protobuf/proto"

	"github.com/steading-ai/horizon/gen/horizon/v1/horizonv1connect"
	"github.com/steading-ai/horizon/internal/admin"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/domain"
	"github.com/steading-ai/horizon/internal/server"
	"github.com/steading-ai/horizon/internal/server/interceptor"
)

// The deployment a scenario runs against mirrors docs/architecture.md:
//
//	host                                       laptop
//	  horizon serve  ◄── unix socket ── horizon, horizon mcp     (this uid)
//	                 ◄── tailnet ────── horizon --address, mcp   (a tailnet node)
//
// horizon serve is the built binary on a unix socket, where the caller's
// uid identifies it. Joining a real tailnet needs a coordination server,
// so the laptop's way in is the same handlers served in-process on a
// loopback listener whose connections are marked as tsnet's are, with a
// WhoIs naming one node: the stand-in the server package's own tailnet
// specs use. Both identities are mapped by `horizon admin bootstrap`, as an
// operator maps them, and everything a scenario does goes through the
// binary's CLI or MCP server.

// laptopNode is the tailnet node the laptop reaches the service from.
const laptopNode = "nLAPTOP01"

// deployment is one scenario's service: a database of its own, horizon
// serve on a socket, and the tailnet beside it.
type deployment struct {
	url    string
	dir    string
	socket string
	env    []string
	serve  *gexec.Session
	// tailnet is the base URL the laptop's clients are given as --address.
	tailnet string
}

// deploy starts a service over a fresh, migrated database, with this uid
// and the laptop node mapped. It is torn down when the scenario ends.
func deploy(ctx context.Context) *deployment {
	GinkgoHelper()
	dir, err := os.MkdirTemp("", "hza")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(os.RemoveAll, dir)
	d := &deployment{url: pg.DatabaseURL(ctx), dir: dir, socket: filepath.Join(dir, "h.sock")}
	d.env = cleanEnv(dir, d.socket)

	By("mapping this uid and the laptop's node, as an operator does")
	d.must("admin", "bootstrap", "--database-url", d.url, "--name", "Acceptance person")
	d.must("admin", "bootstrap", "--database-url", d.url, "--tailnet-node", laptopNode, "--kind", "agent", "--name", "Laptop agent")

	d.start()
	d.tailnet = serveTailnet(ctx, d.url, laptopNode)
	return d
}

// cleanEnv is an environment with no horizon settings but the socket and
// no credentials of any kind: nothing a scenario passes depends on the
// machine it runs on, and the service needs no inference or skift access.
func cleanEnv(dir, socket string) []string {
	return []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + dir,
		"XDG_CONFIG_HOME=" + filepath.Join(dir, "config"),
		"XDG_RUNTIME_DIR=" + dir,
		"HORIZON_SOCKET=" + socket,
		"HORIZON_CONFIG=",
		"TZ=UTC",
	}
}

// start runs horizon serve, with any extra flags, and waits until it is
// ready.
func (d *deployment) start(extra ...string) {
	GinkgoHelper()
	cmd := exec.Command(binary, append([]string{"serve", "--database-url", d.url}, extra...)...)
	cmd.Env = d.env
	session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
	Expect(err).NotTo(HaveOccurred())
	d.serve = session
	DeferCleanup(func() { session.Terminate().Wait(15 * time.Second) })
	Eventually(session.Err, "30s").Should(gbytes.Say(`"msg":"ready"`))
}

// restart stops horizon serve cleanly and starts it again on the same
// database and socket, with any extra flags.
func (d *deployment) restart(extra ...string) {
	GinkgoHelper()
	Eventually(d.serve.Terminate(), "15s").Should(gexec.Exit())
	d.start(extra...)
}

// freeLoopback is a loopback address no listener holds now.
func freeLoopback() string {
	GinkgoHelper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	Expect(err).NotTo(HaveOccurred())
	addr := l.Addr().String()
	Expect(l.Close()).To(Succeed())
	return addr
}

// run runs the binary in the deployment's environment, with stdin.
func (d *deployment) run(stdin string, args ...string) *gexec.Session {
	GinkgoHelper()
	cmd := exec.Command(binary, args...)
	cmd.Env = d.env
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
	Expect(err).NotTo(HaveOccurred())
	return session.Wait(time.Minute)
}

// must runs the binary and expects it to succeed.
func (d *deployment) must(args ...string) {
	GinkgoHelper()
	s := d.run("", args...)
	Expect(s).To(gexec.Exit(0), "horizon %s: %s", strings.Join(args, " "), s.Err.Contents())
}

// cli is a client a scenario drives: the CLI over the socket, or over the
// tailnet with --address.
type cli struct {
	d       *deployment
	address string
}

// host is the CLI on the host, over the socket; laptop over the tailnet.
func (d *deployment) host() cli   { return cli{d: d} }
func (d *deployment) laptop() cli { return cli{d: d, address: d.tailnet} }

func (c cli) args(args []string) []string {
	out := append([]string{}, args...)
	if c.address != "" {
		out = append(out, "--address", c.address)
	}
	return append(out, "-o", "json")
}

// json runs a command, optionally with a request on stdin, expects
// success, and decodes its one line of JSON.
func (c cli) json(stdin string, args ...string) map[string]any {
	GinkgoHelper()
	s := c.d.run(stdin, c.args(args)...)
	Expect(s).To(gexec.Exit(0), "horizon %s: %s", strings.Join(args, " "), s.Err.Contents())
	var out map[string]any
	Expect(json.Unmarshal(s.Out.Contents(), &out)).To(Succeed(), "one JSON object from horizon %s", strings.Join(args, " "))
	return out
}

// fail runs a command that must fail with an API error, exit 1, and
// returns the JSON error it printed last on stderr.
func (c cli) fail(stdin string, args ...string) map[string]any {
	GinkgoHelper()
	s := c.d.run(stdin, c.args(args)...)
	Expect(s).To(gexec.Exit(1), "horizon %s should fail", strings.Join(args, " "))
	lines := strings.Split(strings.TrimSpace(string(s.Err.Contents())), "\n")
	var out map[string]any
	Expect(json.Unmarshal([]byte(lines[len(lines)-1]), &out)).To(Succeed())
	return out
}

// created is the ID of the first resource a mutation result names.
func created(res map[string]any, kind string) string {
	GinkgoHelper()
	id, ok := dig(res, "result", "resources", 0, "resource", kind, "id").(string)
	Expect(ok).To(BeTrue(), "a created %s in %v", kind, res)
	return id
}

// dig walks decoded JSON by keys and indexes, nil where the path ends.
func dig(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, ok := v.(map[string]any)
			if !ok {
				return nil
			}
			v = m[k]
		case int:
			l, ok := v.([]any)
			if !ok || k >= len(l) {
				return nil
			}
			v = l[k]
		}
	}
	return v
}

// mcpAgent runs horizon mcp in the deployment's environment, over the
// socket or, given the laptop's address, over the tailnet, and connects to
// it as an MCP client named name.
func (d *deployment) mcpAgent(ctx context.Context, name, address string) *mcp.ClientSession {
	GinkgoHelper()
	args := []string{"mcp"}
	if address != "" {
		args = append(args, "--address", address)
	}
	cmd := exec.Command(binary, args...)
	cmd.Env = d.env
	cmd.Stderr = GinkgoWriter
	session, err := mcp.NewClient(&mcp.Implementation{Name: name, Version: "0"}, nil).Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(session.Close)
	return session
}

// tool calls an MCP tool and returns its structured content and whether it
// was a tool error.
func tool(ctx context.Context, s *mcp.ClientSession, name string, args map[string]any) (map[string]any, bool) {
	GinkgoHelper()
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	Expect(err).NotTo(HaveOccurred())
	// A result's text is its structured content as JSON, and an error's
	// JSON is its text alone.
	Expect(res.Content).NotTo(BeEmpty())
	text, isText := res.Content[0].(*mcp.TextContent)
	Expect(isText).To(BeTrue())
	var out map[string]any
	Expect(json.Unmarshal([]byte(text.Text), &out)).To(Succeed())
	return out, res.IsError
}

// sameMessage reports whether two JSON renderings, one from the CLI and one
// from MCP, say the same message: each client spells integers its own way,
// so they are compared as the message they decode to.
func sameMessage(a, b any, empty proto.Message) bool {
	GinkgoHelper()
	decode := func(v any) proto.Message {
		raw, err := json.Marshal(v)
		Expect(err).NotTo(HaveOccurred())
		m := empty.ProtoReflect().New().Interface()
		Expect(codec.Unmarshal(raw, m)).To(Succeed())
		return m
	}
	return proto.Equal(decode(a), decode(b))
}

// ok calls a tool that must succeed.
func ok(ctx context.Context, s *mcp.ClientSession, name string, args map[string]any) map[string]any {
	GinkgoHelper()
	out, isErr := tool(ctx, s, name, args)
	Expect(isErr).To(BeFalse(), "%s: %v", name, out)
	return out
}

// rpc is a Connect-RPC client of the laptop's tailnet address, for a
// scenario that inspects state through the contract directly.
func rpc(base string) horizonv1connect.HorizonServiceClient {
	return horizonv1connect.NewHorizonServiceClient(connect.NewClient(connecthttp.NewTransport(http.DefaultClient, base)))
}

// fakeTailnet stands in for the tailnet transport: a loopback TCP listener
// whose connections are marked as tsnet's are.
type fakeTailnet struct{ ln net.Listener }

func (f *fakeTailnet) Name() string { return "fake tailnet" }
func (f *fakeTailnet) Listen() (net.Listener, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	f.ln = ln
	return ln, err
}
func (f *fakeTailnet) ConnContext(ctx context.Context, conn net.Conn) context.Context {
	return interceptor.TailnetConnContext(ctx, conn)
}
func (f *fakeTailnet) Guard(next http.Handler) http.Handler { return next }
func (f *fakeTailnet) Close() error                         { return nil }

// whoIs names one node for every tailnet peer.
type whoIs string

func (w whoIs) WhoIs(context.Context, string) (string, error) { return string(w), nil }

// serveTailnet serves the deployment's database on a faked tailnet whose
// every peer is node, and returns its base URL.
func serveTailnet(ctx context.Context, url, node string) string {
	GinkgoHelper()
	dir, err := os.MkdirTemp("", "hzt")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(os.RemoveAll, dir)
	st, err := admin.Open(ctx, url)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(st.Close)
	d := domain.New(st, "0.0.0-acceptance")
	tn := &fakeTailnet{}
	srv := server.New(server.Config{
		SocketPath:      filepath.Join(dir, "laptop.sock"),
		ShutdownTimeout: 10 * time.Second,
		Logger:          slog.New(slog.NewJSONHandler(GinkgoWriter, nil)),
		Interceptors: []connect.ServerInterceptor{
			interceptor.NewClient(),
			interceptor.NewPrincipal(server.NewIdentityLookup(d), interceptor.TailscaleResolver{WhoIs: whoIs(node)}),
		},
		Transports: []server.Transport{tn},
	}, server.NewService(d), d)
	Expect(srv.Listen()).To(Succeed())
	serveCtx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer GinkgoRecover()
		_ = srv.Serve(serveCtx)
		close(stopped)
	}()
	DeferCleanup(func() {
		cancel()
		Eventually(stopped, "15s").Should(BeClosed())
	})
	return fmt.Sprintf("http://%s", tn.ln.Addr().String())
}
