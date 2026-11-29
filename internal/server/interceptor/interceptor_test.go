package interceptor_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"connectrpc.com/connect/v2/connectproto"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/gen/horizon/v1/horizonv1connect"
	"github.com/steading-ai/horizon/internal/server/interceptor"
)

// seen is what a handler saw of its caller.
type seen struct {
	principal interceptor.Principal
	identity  interceptor.Identity
	client    *horizonv1.ClientInfo
}

// recorder answers GetCapabilities and records whom it served.
type recorder struct {
	horizonv1connect.UnimplementedHorizonServiceHandler
	seen chan seen
}

func newRecorder() *recorder { return &recorder{seen: make(chan seen, 8)} }

func (r *recorder) GetCapabilities(ctx context.Context, _ *horizonv1.GetCapabilitiesRequest) (*horizonv1.GetCapabilitiesResponse, error) {
	p, _ := interceptor.PrincipalFromContext(ctx)
	id, _ := interceptor.IdentityFromContext(ctx)
	r.seen <- seen{principal: p, identity: id, client: interceptor.ClientFromContext(ctx)}
	return &horizonv1.GetCapabilitiesResponse{ApiVersion: "horizon.v1"}, nil
}

// handler is the recorder behind the client and principal interceptors.
func handler(rec *recorder, lookup interceptor.Lookup, resolvers ...interceptor.Resolver) http.Handler {
	mux := http.NewServeMux()
	rpc := connect.NewServer(interceptor.NewClient(), interceptor.NewPrincipal(lookup, resolvers...))
	horizonv1connect.RegisterHorizonServiceHandler(rpc, rec)
	connecthttp.Mount(mux, rpc)
	return mux
}

// serveOn serves h on a listener whose connections carry connContext.
func serveOn(h http.Handler, connContext func(context.Context, net.Conn) context.Context) *httptest.Server {
	ts := httptest.NewUnstartedServer(h)
	ts.Config.ConnContext = connContext
	ts.Start()
	DeferCleanup(ts.Close)
	return ts
}

// call calls GetCapabilities through c at base, with header set.
func call(ctx context.Context, c *http.Client, base string, header map[string]string) error {
	if header != nil {
		c = &http.Client{Transport: headerSetter{next: c.Transport, header: header}}
	}
	_, err := horizonv1connect.NewHorizonServiceClient(connect.NewClient(connecthttp.NewTransport(c, base))).
		GetCapabilities(ctx, &horizonv1.GetCapabilitiesRequest{})
	return err
}

type headerSetter struct {
	next   http.RoundTripper
	header map[string]string
}

func (h headerSetter) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for k, v := range h.header {
		r.Header.Set(k, v)
	}
	next := h.next
	if next == nil {
		next = http.DefaultTransport
	}
	return next.RoundTrip(r)
}

// reason is the ErrorDetail reason an error carries.
func reason(err error) horizonv1.ErrorReason {
	var cerr *connect.Error
	if !errors.As(err, &cerr) {
		return 0
	}
	for _, d := range cerr.Details() {
		if msg, err := connectproto.UnmarshalErrorDetail(d); err == nil {
			if detail, ok := msg.(*horizonv1.ErrorDetail); ok {
				return detail.GetReason()
			}
		}
	}
	return 0
}

var person = interceptor.Principal{ID: "01JDW4Z9X8Y7W6V5T4S3R2Q1P0", Kind: interceptor.KindUser, DisplayName: "Spec person"}

var _ = Describe("A local caller is identified by peer credentials", func() {
	It("Given a principal mapped to the current uid, when the CLI calls over the Unix socket, then the request runs as that principal", func(ctx SpecContext) {
		By("given a principal mapped to the current uid")
		me := interceptor.Identity{Scheme: interceptor.SchemeUnix, Value: strconv.Itoa(os.Getuid())}
		rec := newRecorder()
		dir, err := os.MkdirTemp("", "hzi")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(os.RemoveAll, dir)
		socket := filepath.Join(dir, "s")
		ln, err := net.Listen("unix", socket)
		Expect(err).NotTo(HaveOccurred())
		srv := &http.Server{Handler: handler(rec, interceptor.StaticLookup{me: person}, interceptor.UnixResolver{}), ConnContext: interceptor.UnixConnContext}
		go func() { _ = srv.Serve(ln) }()
		DeferCleanup(srv.Close)

		By("when a client calls the service over the Unix socket")
		c := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		}}}
		Expect(call(ctx, c, "http://horizon", map[string]string{interceptor.HeaderClientKind: "cli"})).To(Succeed())

		By("then the request runs as that principal, through the unix identity, via the cli")
		var s seen
		Expect(rec.seen).To(Receive(&s))
		Expect(s.principal).To(Equal(person))
		Expect(s.identity).To(Equal(me))
		Expect(s.client.GetKind()).To(Equal(horizonv1.ClientKind_CLIENT_KIND_CLI))
	})

	It("refuses an unmapped uid as unauthenticated, saying how to map it", func(ctx SpecContext) {
		rec := newRecorder()
		h := handler(rec, interceptor.StaticLookup{}, interceptor.UnixResolver{})
		ts := serveOn(h, func(ctx context.Context, _ net.Conn) context.Context {
			return interceptor.WithPeerCredentials(ctx, interceptor.PeerCredentials{UID: 4242})
		})
		err := call(ctx, ts.Client(), ts.URL, nil)
		Expect(connect.CodeOf(err)).To(Equal(connect.CodeUnauthenticated))
		Expect(err).To(MatchError(ContainSubstring("horizon admin bootstrap")))
		Expect(reason(err)).To(Equal(horizonv1.ErrorReason_ERROR_REASON_UNAUTHENTICATED))
		Expect(rec.seen).NotTo(Receive())
	})

	It("refuses a caller no transport identifies", func(ctx SpecContext) {
		rec := newRecorder()
		ts := serveOn(handler(rec, interceptor.StaticLookup{}, interceptor.UnixResolver{}), nil)
		err := call(ctx, ts.Client(), ts.URL, nil)
		Expect(connect.CodeOf(err)).To(Equal(connect.CodeUnauthenticated))
		Expect(reason(err)).To(Equal(horizonv1.ErrorReason_ERROR_REASON_UNAUTHENTICATED))
	})
})

// whoIsTable answers WhoIs with one node, or an error.
type whoIsTable struct {
	node string
	err  error
}

func (w whoIsTable) WhoIs(context.Context, string) (string, error) { return w.node, w.err }

var _ = Describe("A tailnet caller", func() {
	laptop := interceptor.Identity{Scheme: interceptor.SchemeTailscale, Value: "nLAPTOP01"}

	It("is mapped to its principal through a faked WhoIs", func(ctx SpecContext) {
		rec := newRecorder()
		ts := serveOn(handler(rec, interceptor.StaticLookup{laptop: person}, interceptor.UnixResolver{},
			interceptor.TailscaleResolver{WhoIs: whoIsTable{node: laptop.Value}}), interceptor.TailnetConnContext)
		Expect(call(ctx, ts.Client(), ts.URL, nil)).To(Succeed())
		var s seen
		Expect(rec.seen).To(Receive(&s))
		Expect(s.principal).To(Equal(person))
		Expect(s.identity).To(Equal(laptop))
	})

	It("is an error, not an anonymous caller, when WhoIs fails", func(ctx SpecContext) {
		rec := newRecorder()
		ts := serveOn(handler(rec, interceptor.StaticLookup{laptop: person}, interceptor.UnixResolver{},
			interceptor.TailscaleResolver{WhoIs: whoIsTable{err: errors.New("tailscaled is unreachable")}}), interceptor.TailnetConnContext)
		err := call(ctx, ts.Client(), ts.URL, nil)
		Expect(connect.CodeOf(err)).To(Equal(connect.CodeUnauthenticated))
		Expect(err).To(MatchError(ContainSubstring("could not identify this connection")))
		Expect(err).NotTo(MatchError(ContainSubstring("tailscaled is unreachable")), "how the tailnet failed stays out of the caller's view")
		Expect(rec.seen).NotTo(Receive())
	})
})

var _ = Describe("A loopback caller", func() {
	me := interceptor.Identity{Scheme: interceptor.SchemeLoopback, Value: strconv.Itoa(os.Getuid())}

	It("acts as the server's own uid on a trusted listener", func(ctx SpecContext) {
		rec := newRecorder()
		ts := serveOn(handler(rec, interceptor.StaticLookup{me: person}, interceptor.UnixResolver{},
			interceptor.LoopbackResolver{UID: os.Getuid()}), interceptor.LoopbackConnContext)
		Expect(call(ctx, ts.Client(), ts.URL, nil)).To(Succeed())
		var s seen
		Expect(rec.seen).To(Receive(&s))
		Expect(s.principal).To(Equal(person))
		Expect(s.identity.Scheme).To(Equal(interceptor.SchemeLoopback))
	})

	It("is refused on a listener that is not trusted", func(ctx SpecContext) {
		rec := newRecorder()
		ts := serveOn(handler(rec, interceptor.StaticLookup{me: person}, interceptor.UnixResolver{},
			interceptor.LoopbackResolver{UID: os.Getuid()}), nil)
		Expect(connect.CodeOf(call(ctx, ts.Client(), ts.URL, nil))).To(Equal(connect.CodeUnauthenticated))
	})
})

var _ = Describe("The asserted client", func() {
	It("is read from the request headers, in any spelling of its kind, with a bounded label", func(ctx SpecContext) {
		rec := newRecorder()
		lookup := interceptor.StaticLookup{{Scheme: interceptor.SchemeTailscale, Value: "n1"}: person}
		ts := serveOn(handler(rec, lookup, interceptor.TailscaleResolver{WhoIs: whoIsTable{node: "n1"}}), interceptor.TailnetConnContext)
		long := make([]byte, 500)
		for i := range long {
			long[i] = 'x'
		}
		Expect(call(ctx, ts.Client(), ts.URL, map[string]string{
			interceptor.HeaderClientKind: "CLIENT_KIND_MCP", interceptor.HeaderClientLabel: string(long),
		})).To(Succeed())
		var s seen
		Expect(rec.seen).To(Receive(&s))
		Expect(s.client.GetKind()).To(Equal(horizonv1.ClientKind_CLIENT_KIND_MCP))
		Expect(len(s.client.GetLabel())).To(BeNumerically("<=", 120))

		Expect(call(ctx, ts.Client(), ts.URL, map[string]string{interceptor.HeaderClientLabel: "agent\xffname"})).To(Succeed())
		Expect(rec.seen).To(Receive(&s))
		Expect(s.client.GetLabel()).To(Equal("agentname"), "invalid UTF-8 is dropped")

		Expect(call(ctx, ts.Client(), ts.URL, map[string]string{interceptor.HeaderClientKind: "something-else"})).To(Succeed())
		Expect(rec.seen).To(Receive(&s))
		Expect(s.client.GetKind()).To(Equal(horizonv1.ClientKind_CLIENT_KIND_UNSPECIFIED), "an unknown kind is unspecified, never trusted")
	})
})

var _ = DescribeTable("A client label is made safe to store and show",
	func(in, want string) {
		Expect(interceptor.CleanLabel(in)).To(Equal(want))
	},
	Entry("invalid UTF-8 dropped", "a\xffb", "ab"),
	Entry("control characters dropped", "a\x00b\x7fc\nd", "abcd"),
	Entry("cut at 120 characters, never mid-character", strings.Repeat("é", 130), strings.Repeat("é", 120)),
	Entry("an ordinary label kept", "Claude Code", "Claude Code"),
)
