package transport_test

import (
	"errors"
	"log/slog"
	"net/http"
	"os"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/steading-ai/horizon/internal/server/transport"
)

var _ = Describe("The tailnet listener", func() {
	// join brings a node up on the suite's own tailnet, serving a health
	// check behind the listener's guard, as the server does.
	const name = "horizon.tailnet.example.ts.net"
	stateDir := func() string {
		GinkgoHelper()
		dir, err := os.MkdirTemp("", "hzt")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(os.RemoveAll, dir)
		return dir
	}
	join := func(tags ...string) *transport.Tailnet {
		GinkgoHelper()
		dir := stateDir()
		layCertificate(dir, name)
		tn, err := transport.NewTailnet(transport.TailnetConfig{
			Hostname: "horizon", Tags: tags, StateDir: dir, ControlURL: testControl(), Logger: slog.New(slog.DiscardHandler),
		})
		Expect(err).NotTo(HaveOccurred())
		ln, err := tn.Listen()
		Expect(err).NotTo(HaveOccurred())
		mux := http.NewServeMux()
		mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
		srv := &http.Server{Handler: tn.Guard(mux), ConnContext: tn.ConnContext}
		go func() { _ = srv.Serve(ln) }()
		redirect := tn.Redirect()
		rln, err := redirect.Listen()
		Expect(err).NotTo(HaveOccurred())
		rsrv := &http.Server{Handler: redirect.Guard(mux), ConnContext: redirect.ConnContext}
		go func() { _ = rsrv.Serve(rln) }()
		DeferCleanup(func() {
			_ = rsrv.Close()
			_ = srv.Close()
			_ = tn.Close()
		})
		return tn
	}

	It("joins with its tags, and proves a caller there would reach the service over TLS at its name and be identified", func(ctx SpecContext) {
		tn := join("tag:service")
		Expect(transport.NodeTags(ctx, tn)).To(ConsistOf("tag:service"))
		Expect(tn.URL()).To(Equal("https://" + name))
		Expect(tn.Certificate(ctx)).To(Succeed())
		Expect(tn.Probe(ctx, "/healthz")).To(Succeed())
		Expect(tn.Healthy(ctx)).To(Succeed())

		By("redirecting plain HTTP to the node to the same path over TLS, and serving nothing there")
		res, err := transport.PlainGet(ctx, tn, "/healthz?x=1")
		Expect(err).NotTo(HaveOccurred())
		Expect(res.Body.Close()).To(Succeed())
		Expect(res.StatusCode).To(Equal(http.StatusPermanentRedirect))
		Expect(res.Header.Get("Location")).To(Equal("https://" + name + "/healthz?x=1"))

		By("failing the probe when the service there does not answer its health check")
		Expect(tn.Probe(ctx, "/nowhere")).To(MatchError(ContainSubstring("answered 404")))
	})

	It("fails the probe when the node has no certificate to serve", func(ctx SpecContext) {
		dir := stateDir()
		tn, err := transport.NewTailnet(transport.TailnetConfig{
			Hostname: "horizon", StateDir: dir, ControlURL: testControl(), Logger: slog.New(slog.DiscardHandler),
		})
		Expect(err).NotTo(HaveOccurred())
		ln, err := tn.Listen()
		Expect(err).NotTo(HaveOccurred())
		srv := &http.Server{Handler: tn.Guard(http.NotFoundHandler()), ConnContext: tn.ConnContext}
		go func() { _ = srv.Serve(ln) }()
		DeferCleanup(func() {
			_ = srv.Close()
			_ = tn.Close()
		})

		By("given the tailnet has no certificate for the node, fetching one fails, naming the node")
		Expect(tn.Certificate(ctx)).To(MatchError(SatisfyAll(ContainSubstring(name), ContainSubstring("retrieving cached TLS certificate failed"))))

		By("and a caller there could not complete the TLS handshake")
		Expect(tn.Probe(ctx, "/healthz")).To(MatchError(ContainSubstring("reach the service over the tailnet")))
	})

	It("refuses a tailnet that gives the node no certificate, saying how to turn certificates on", func() {
		tn, err := transport.NewTailnet(transport.TailnetConfig{
			Hostname: "horizon", StateDir: stateDir(), ControlURL: plainControl(), Logger: slog.New(slog.DiscardHandler),
		})
		Expect(err).NotTo(HaveOccurred())
		_, err = tn.Listen()
		Expect(err).To(MatchError(SatisfyAll(ContainSubstring("no HTTPS certificate"), ContainSubstring("MagicDNS and HTTPS certificates"))))
	})

	It("refuses an OAuth client secret for a node with no tags, naming the setting", func() {
		_, err := transport.NewTailnet(transport.TailnetConfig{Hostname: "horizon", AuthKey: "tskey-client-example-secret"})
		Expect(err).To(MatchError(SatisfyAll(ContainSubstring("OAuth client secret"), ContainSubstring("HORIZON_TAILNET_TAGS"))))
		_, err = transport.NewTailnet(transport.TailnetConfig{Hostname: "horizon", AuthKey: "tskey-client-example-secret", Tags: []string{"tag:service"}})
		Expect(err).NotTo(HaveOccurred())
	})

	It("listens for WireGuard on the port it is given, and leaves zero to tsnet", func() {
		fixed, err := transport.NewTailnet(transport.TailnetConfig{Hostname: "horizon", WireGuardPort: 41670})
		Expect(err).NotTo(HaveOccurred())
		Expect(transport.WireGuardPortOf(fixed)).To(Equal(uint16(41670)))

		chosen, err := transport.NewTailnet(transport.TailnetConfig{Hostname: "horizon"})
		Expect(err).NotTo(HaveOccurred())
		Expect(transport.WireGuardPortOf(chosen)).To(BeZero())
	})

	It("refuses a tag Tailscale would not accept", func() {
		for _, tag := range []string{"service", "tag:", "tag:9lives", "tag:has space"} {
			_, err := transport.NewTailnet(transport.TailnetConfig{Hostname: "horizon", Tags: []string{tag}})
			Expect(err).To(MatchError(ContainSubstring("is not tag:")), tag)
		}
	})

	It("reports a node that is not up as unhealthy, rather than probing nothing", func(ctx SpecContext) {
		tn, err := transport.NewTailnet(transport.TailnetConfig{Hostname: "horizon"})
		Expect(err).NotTo(HaveOccurred())
		Expect(errors.Join(tn.Probe(ctx, "/healthz"), tn.Healthy(ctx))).To(MatchError(ContainSubstring("not up")))
	})
})
