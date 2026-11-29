package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"connectrpc.com/connect/v2/connectproto"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/proto"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/gen/horizon/v1/horizonv1connect"
	"github.com/steading-ai/horizon/gen/horizon/v1/horizonv1surface"
	"github.com/steading-ai/horizon/internal/admin"
	"github.com/steading-ai/horizon/internal/client"
	"github.com/steading-ai/horizon/internal/config"
	"github.com/steading-ai/horizon/internal/domain"
	"github.com/steading-ai/horizon/internal/server"
	"github.com/steading-ai/horizon/internal/server/interceptor"
	"github.com/steading-ai/horizon/internal/server/transport"
	"github.com/steading-ai/horizon/internal/testsupport"
)

// syncBuffer is a log destination specs read while the server writes.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// running is a server under test over its own database.
type running struct {
	url    string
	socket string
	log    *syncBuffer
	srv    *server.Server
	cancel context.CancelFunc
	// stopped closes once Serve has returned, with its result in err.
	stopped chan struct{}
	err     error
}

// options adjust the server a spec starts.
type options struct {
	transports []server.Transport
	resolvers  []interceptor.Resolver
	handler    func(*server.Service) horizonv1connect.HorizonServiceHandler
	ready      func(context.Context) error
}

func start(ctx context.Context, url string, opts options) *running {
	GinkgoHelper()
	dir, err := os.MkdirTemp("", "hzs")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(os.RemoveAll, dir)
	st, err := admin.Open(ctx, url)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(st.Close)
	d := domain.New(st, "0.0.0-spec")
	log := &syncBuffer{}
	var handler horizonv1connect.HorizonServiceHandler = server.NewService(d)
	if opts.handler != nil {
		handler = opts.handler(server.NewService(d))
	}
	r := &running{url: url, socket: filepath.Join(dir, "h.sock"), log: log, stopped: make(chan struct{})}
	r.srv = server.New(server.Config{
		SocketPath:      r.socket,
		ShutdownTimeout: 10 * time.Second,
		Logger:          slog.New(slog.NewJSONHandler(log, nil)),
		Interceptors: []connect.ServerInterceptor{
			interceptor.NewClient(),
			interceptor.NewPrincipal(server.NewIdentityLookup(d), append([]interceptor.Resolver{interceptor.UnixResolver{}}, opts.resolvers...)...),
		},
		Transports: opts.transports,
		Ready:      opts.ready,
	}, handler, d)
	Expect(r.srv.Listen()).To(Succeed())
	serveCtx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	go func() {
		r.err = r.srv.Serve(serveCtx)
		close(r.stopped)
	}()
	DeferCleanup(func() {
		cancel()
		Eventually(r.stopped, "15s").Should(BeClosed())
	})
	return r
}

// socketClient calls the server over its unix socket.
func (r *running) socketClient() horizonv1connect.HorizonServiceClient {
	c := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", r.socket)
	}}}
	return horizonv1connect.NewHorizonServiceClient(connect.NewClient(connecthttp.NewTransport(c, "http://horizon")))
}

func httpClient(base string) horizonv1connect.HorizonServiceClient {
	return horizonv1connect.NewHorizonServiceClient(connect.NewClient(connecthttp.NewTransport(http.DefaultClient, base)))
}

// bootstrap maps an identity to a principal, as an operator does.
func bootstrap(ctx context.Context, url, scheme, value string) admin.Bootstrapped {
	GinkgoHelper()
	b, err := admin.Bootstrap(ctx, url, admin.Mapping{Scheme: scheme, Value: value, DisplayName: "Spec person"})
	Expect(err).NotTo(HaveOccurred())
	return b
}

func detailOf(err error) *horizonv1.ErrorDetail {
	var cerr *connect.Error
	if !errors.As(err, &cerr) {
		return nil
	}
	for _, d := range cerr.Details() {
		if msg, err := connectproto.UnmarshalErrorDetail(d); err == nil {
			if detail, ok := msg.(*horizonv1.ErrorDetail); ok {
				return detail
			}
		}
	}
	return nil
}

var myUID = strconv.Itoa(os.Getuid())

var _ = Describe("Capabilities over the unix socket", Label(testsupport.DBLabel), func() {
	It("returns the advertised bounds to a bootstrapped uid, as that principal", func(ctx SpecContext) {
		url := pg.DatabaseURL(ctx)
		me := bootstrap(ctx, url, "unix", myUID)
		r := start(ctx, url, options{})

		res, err := r.socketClient().GetCapabilities(ctx, &horizonv1.GetCapabilitiesRequest{})
		Expect(err).NotTo(HaveOccurred())
		Expect(proto.Equal(res.GetLimits(), domain.Limits())).To(BeTrue())
		Expect(res.GetLimits().GetDefaultPageSize()).To(Equal(int32(50)))
		Expect(res.GetLimits().GetMaxChangesetMutations()).To(Equal(int32(100)))
		Expect(res.GetApiVersion()).To(Equal("horizon.v1"))
		Expect(res.GetInstanceId()).To(HaveLen(26))
		Expect(res.GetMutations()).To(ContainElements("create_record", "set_planning_placement"))

		By("and the call is logged as that principal, with no body")
		Eventually(r.log.String).Should(ContainSubstring(`"principal":"` + me.PrincipalID + `"`))
		Expect(r.log.String()).To(ContainSubstring(`"procedure":"/horizon.v1.HorizonService/GetCapabilities"`))
	})

	It("refuses an unmapped uid as unauthenticated, with a detail and a message naming horizon admin bootstrap", func(ctx SpecContext) {
		r := start(ctx, pg.DatabaseURL(ctx), options{})
		_, err := r.socketClient().GetCapabilities(ctx, &horizonv1.GetCapabilitiesRequest{})
		Expect(connect.CodeOf(err)).To(Equal(connect.CodeUnauthenticated))
		Expect(err).To(MatchError(ContainSubstring("horizon admin bootstrap")))
		Expect(detailOf(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_UNAUTHENTICATED))
	})

	It("implements every procedure of the contract", func(ctx SpecContext) {
		url := pg.DatabaseURL(ctx)
		bootstrap(ctx, url, "unix", myUID)
		r := start(ctx, url, options{})
		cl, err := client.New(config.Settings{Socket: r.socket}, client.Identity{Kind: horizonv1.ClientKind_CLIENT_KIND_CLI})
		Expect(err).NotTo(HaveOccurred())
		called := map[string]bool{}
		for _, c := range horizonv1surface.HorizonServiceCommands {
			name := string(c.Method.Name())
			if called[name] {
				continue
			}
			called[name] = true
			err := cl.Call(ctx, c.Method, c.NewRequest(), c.NewResponse())
			Expect(connect.CodeOf(err)).NotTo(Equal(connect.CodeUnimplemented), name)
		}
		Expect(called).To(HaveLen(horizonv1.File_horizon_v1_service_proto.Services().Get(0).Methods().Len()))
	})
})

// loopbackOn starts a server with a loopback listener and returns its base
// URL.
func loopbackOn(ctx context.Context, url string, trusted bool) string {
	GinkgoHelper()
	_, base := loopbackServer(ctx, url, trusted, options{})
	return base
}

func loopbackServer(ctx context.Context, url string, trusted bool, opts options) (*running, string) {
	GinkgoHelper()
	lb, err := transport.NewLoopback("127.0.0.1:0", trusted)
	Expect(err).NotTo(HaveOccurred())
	opts.transports = []server.Transport{lb}
	if trusted {
		opts.resolvers = []interceptor.Resolver{interceptor.LoopbackResolver{UID: os.Getuid()}}
	}
	r := start(ctx, url, opts)
	return r, "http://" + r.srv.Addrs()[1].String()
}

// writeRecorder counts the CreateArea calls that reach it.
type writeRecorder struct {
	*server.Service
	calls atomic.Int64
}

func (w *writeRecorder) CreateArea(context.Context, *horizonv1.CreateAreaRequest) (*horizonv1.CreateAreaResponse, error) {
	w.calls.Add(1)
	return &horizonv1.CreateAreaResponse{}, nil
}

var _ = Describe("The loopback listener", Label(testsupport.DBLabel), func() {
	It("refuses API calls unless trust is configured", func(ctx SpecContext) {
		url := pg.DatabaseURL(ctx)
		bootstrap(ctx, url, "unix", myUID)
		base := loopbackOn(ctx, url, false)
		_, err := httpClient(base).GetCapabilities(ctx, &horizonv1.GetCapabilitiesRequest{})
		Expect(connect.CodeOf(err)).To(Equal(connect.CodeUnauthenticated))
	})

	It("acts as the server's own uid when trusted", func(ctx SpecContext) {
		url := pg.DatabaseURL(ctx)
		me := bootstrap(ctx, url, "unix", myUID)
		r, base := loopbackServer(ctx, url, true, options{})
		_, err := httpClient(base).GetCapabilities(ctx, &horizonv1.GetCapabilitiesRequest{})
		Expect(err).NotTo(HaveOccurred())
		Eventually(r.log.String).Should(ContainSubstring(`"principal":"` + me.PrincipalID + `"`))
	})

	It("rejects a wrong Host", func(ctx SpecContext) {
		url := pg.DatabaseURL(ctx)
		base := loopbackOn(ctx, url, true)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/healthz", nil)
		Expect(err).NotTo(HaveOccurred())
		req.Host = "rebound.example"
		res, err := http.DefaultClient.Do(req)
		Expect(err).NotTo(HaveOccurred())
		Expect(res.Body.Close()).To(Succeed())
		Expect(res.StatusCode).To(Equal(http.StatusMisdirectedRequest))
	})

	It("A website cannot drive a trusted loopback listener: a foreign Origin is rejected and nothing is written", func(ctx SpecContext) {
		By("given the loopback listener is trusted, in front of a handler that records every write it is asked for")
		url := pg.DatabaseURL(ctx)
		bootstrap(ctx, url, "unix", myUID)
		writes := &writeRecorder{}
		_, base := loopbackServer(ctx, url, true, options{handler: func(s *server.Service) horizonv1connect.HorizonServiceHandler {
			writes.Service = s
			return writes
		}})

		By(`when a mutation arrives with Origin "https://elsewhere.example"`)
		body := strings.NewReader(`{"idempotency_key": "k", "mutation": {"name": "Planted"}}`)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/horizon.v1.HorizonService/CreateArea", body)
		Expect(err).NotTo(HaveOccurred())
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://elsewhere.example")
		res, err := http.DefaultClient.Do(req)
		Expect(err).NotTo(HaveOccurred())
		Expect(res.Body.Close()).To(Succeed())

		By("then it is rejected")
		Expect(res.StatusCode).To(Equal(http.StatusForbidden))

		By("and nothing is written: the handler is never reached, and no ChangeSet exists")
		Expect(writes.calls.Load()).To(BeZero())
		n, err := testsupport.QueryInt64(ctx, url, `SELECT count(*) FROM changesets`)
		Expect(err).NotTo(HaveOccurred())
		Expect(n).To(BeZero())

		By("while the same request from the served origin does reach it")
		body = strings.NewReader(`{"idempotency_key": "k", "mutation": {"name": "Planted"}}`)
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, base+"/horizon.v1.HorizonService/CreateArea", body)
		Expect(err).NotTo(HaveOccurred())
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", base)
		res, err = http.DefaultClient.Do(req)
		Expect(err).NotTo(HaveOccurred())
		Expect(res.Body.Close()).To(Succeed())
		Expect(writes.calls.Load()).To(Equal(int64(1)))
	})
})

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

type whoIs struct {
	node string
	err  error
}

func (w whoIs) WhoIs(context.Context, string) (string, error) { return w.node, w.err }

var _ = Describe("A tailnet caller", Label(testsupport.DBLabel), func() {
	It("is mapped by a faked WhoIs to the principal its node was bootstrapped as", func(ctx SpecContext) {
		url := pg.DatabaseURL(ctx)
		node := bootstrap(ctx, url, "tailscale", "nSPECNODE1")
		r := start(ctx, url, options{
			transports: []server.Transport{&fakeTailnet{}},
			resolvers:  []interceptor.Resolver{interceptor.TailscaleResolver{WhoIs: whoIs{node: "nSPECNODE1"}}},
		})
		_, err := httpClient("http://"+r.srv.Addrs()[1].String()).GetCapabilities(ctx, &horizonv1.GetCapabilitiesRequest{})
		Expect(err).NotTo(HaveOccurred())
		Eventually(r.log.String).Should(ContainSubstring(node.PrincipalID))
	})

	It("is refused when WhoIs fails, never served anonymously", func(ctx SpecContext) {
		url := pg.DatabaseURL(ctx)
		bootstrap(ctx, url, "tailscale", "nSPECNODE1")
		r := start(ctx, url, options{
			transports: []server.Transport{&fakeTailnet{}},
			resolvers:  []interceptor.Resolver{interceptor.TailscaleResolver{WhoIs: whoIs{err: errors.New("no such peer")}}},
		})
		_, err := httpClient("http://"+r.srv.Addrs()[1].String()).GetCapabilities(ctx, &horizonv1.GetCapabilitiesRequest{})
		Expect(connect.CodeOf(err)).To(Equal(connect.CodeUnauthenticated))
		Expect(err).NotTo(MatchError(ContainSubstring("no such peer")))
		Eventually(r.log.String).Should(ContainSubstring("no such peer"), "the cause is in the log")
	})
})

// slowCapabilities holds GetCapabilities until released.
type slowCapabilities struct {
	*server.Service
	started chan struct{}
	release chan struct{}
}

func (s slowCapabilities) GetCapabilities(ctx context.Context, req *horizonv1.GetCapabilitiesRequest) (*horizonv1.GetCapabilitiesResponse, error) {
	close(s.started)
	<-s.release
	return s.Service.GetCapabilities(ctx, req)
}

var _ = Describe("Shutting down", Label(testsupport.DBLabel), func() {
	It("drains a request in flight, then stops cleanly", func(ctx SpecContext) {
		url := pg.DatabaseURL(ctx)
		bootstrap(ctx, url, "unix", myUID)
		slow := slowCapabilities{started: make(chan struct{}), release: make(chan struct{})}
		r := start(ctx, url, options{handler: func(s *server.Service) horizonv1connect.HorizonServiceHandler {
			slow.Service = s
			return slow
		}})

		By("given a request in flight")
		result := make(chan error, 1)
		go func() {
			_, err := r.socketClient().GetCapabilities(context.Background(), &horizonv1.GetCapabilitiesRequest{})
			result <- err
		}()
		Eventually(slow.started).Should(BeClosed())

		By("when the server is told to stop")
		r.cancel()

		By("then it waits for the request, which succeeds, and Serve returns cleanly")
		Consistently(r.stopped, "300ms").ShouldNot(BeClosed())
		close(slow.release)
		Eventually(result).Should(Receive(BeNil()))
		Eventually(r.stopped, "10s").Should(BeClosed())
		Expect(r.err).NotTo(HaveOccurred())
		Expect(r.log.String()).To(ContainSubstring(`"msg":"stopped"`))
	})
})

var _ = Describe("Readiness", Label(testsupport.DBLabel), func() {
	It("answers health as degraded and refuses calls as unavailable until ready", func(ctx SpecContext) {
		url := pg.DatabaseURL(ctx)
		bootstrap(ctx, url, "unix", myUID)
		var mu sync.Mutex
		notReady := errors.New("not ready: schema 1 is behind this build's 2")
		state := notReady
		r := start(ctx, url, options{ready: func(context.Context) error {
			mu.Lock()
			defer mu.Unlock()
			return state
		}})

		_, err := r.socketClient().GetCapabilities(ctx, &horizonv1.GetCapabilitiesRequest{})
		Expect(connect.CodeOf(err)).To(Equal(connect.CodeUnavailable))
		Expect(detailOf(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_UNAVAILABLE))
		health := healthOf(ctx, r)
		Expect(health.Status).To(Equal("degraded"))
		Expect(health.Database).To(ContainSubstring("behind"))

		mu.Lock()
		state = nil
		mu.Unlock()
		_, err = r.socketClient().GetCapabilities(ctx, &horizonv1.GetCapabilitiesRequest{})
		Expect(err).NotTo(HaveOccurred())
		Expect(healthOf(ctx, r).Status).To(Equal("ok"))
	})
})

func healthOf(ctx context.Context, r *running) server.Health {
	GinkgoHelper()
	c := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", r.socket)
	}}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://horizon/healthz", nil)
	Expect(err).NotTo(HaveOccurred())
	res, err := c.Do(req)
	Expect(err).NotTo(HaveOccurred())
	defer res.Body.Close() //nolint:errcheck // spec read
	var h server.Health
	Expect(json.NewDecoder(res.Body).Decode(&h)).To(Succeed())
	return h
}
