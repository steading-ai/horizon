package transport_test

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/steading-ai/horizon/internal/server/transport"
)

// listening is a trusted loopback transport bound to a free port, and a
// guarded handler counting the requests that got through. The guard is the
// same whether or not the listener is trusted.
func listening() (*transport.Loopback, http.Handler, *int) {
	GinkgoHelper()
	lb, err := transport.NewLoopback("127.0.0.1:0", true)
	Expect(err).NotTo(HaveOccurred())
	ln, err := lb.Listen()
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(ln.Close)
	reached := new(int)
	return lb, lb.Guard(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*reached++
		w.WriteHeader(http.StatusNoContent)
	})), reached
}

// request is a POST to the guarded handler with the given Host and Origin.
func request(h http.Handler, host, origin string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/horizon.v1.HorizonService/CreateArea", nil)
	r.Host = host
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func port(lb *transport.Loopback) string {
	return strconv.Itoa(lb.Addr().(*net.TCPAddr).Port)
}

var _ = Describe("The loopback HTTP listener", func() {
	It("cannot be trusted on a non-loopback address, and binds no other address either", func() {
		_, err := transport.NewLoopback("0.0.0.0:8080", true)
		Expect(err).To(MatchError(ContainSubstring("trust cannot be enabled on a non-loopback address")))
		_, err = transport.NewLoopback("192.0.2.10:8080", false)
		Expect(err).To(MatchError(ContainSubstring("binds loopback addresses only")))
		for _, ok := range []string{"127.0.0.1:0", "localhost:0", "[::1]:0"} {
			_, err := transport.NewLoopback(ok, true)
			Expect(err).NotTo(HaveOccurred(), ok)
		}
	})

	It("rejects a request whose Host is not the listener's, which defeats DNS rebinding", func() {
		lb, h, reached := listening()
		Expect(request(h, "rebound.example:"+port(lb), "").Code).To(Equal(http.StatusMisdirectedRequest))
		Expect(request(h, "127.0.0.1:1", "").Code).To(Equal(http.StatusMisdirectedRequest), "the right host on another port")
		Expect(*reached).To(BeZero())
		for _, host := range []string{"127.0.0.1:" + port(lb), "localhost:" + port(lb), "[::1]:" + port(lb)} {
			Expect(request(h, host, "").Code).To(Equal(http.StatusNoContent), host)
		}
	})

	It("A website cannot drive a trusted loopback listener: a foreign Origin is rejected before anything runs", func() {
		By("given the loopback listener is trusted")
		lb, h, reached := listening()
		host := "127.0.0.1:" + port(lb)

		By(`when a request arrives with Origin "https://elsewhere.example"`)
		res := request(h, host, "https://elsewhere.example")

		By("then it is rejected, and the handler that would write never runs")
		Expect(res.Code).To(Equal(http.StatusForbidden))
		Expect(*reached).To(BeZero())

		By("and a same-origin request, or one with no Origin, gets through")
		Expect(request(h, host, "http://"+host).Code).To(Equal(http.StatusNoContent))
		Expect(request(h, host, "").Code).To(Equal(http.StatusNoContent))

		By("and an https origin at its own address is not its origin, since it serves no TLS")
		Expect(request(h, host, "https://"+host).Code).To(Equal(http.StatusForbidden))
	})

	It("admits no CORS origin: no other site is let through to act as the server's uid", func() {
		lb, h, reached := listening()
		res := request(h, "127.0.0.1:"+port(lb), "http://localhost:5173")
		Expect(res.Code).To(Equal(http.StatusForbidden))
		Expect(*reached).To(BeZero())
	})

	DescribeTable("judges a request a browser sent without an Origin by its Sec-Fetch-Site",
		func(site string, want int) {
			lb, h, _ := listening()
			r := httptest.NewRequest(http.MethodGet, "/healthz", nil)
			r.Host = "127.0.0.1:" + port(lb)
			if site != "" {
				r.Header.Set("Sec-Fetch-Site", site)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			Expect(w.Code).To(Equal(want))
		},
		Entry("another site", "cross-site", http.StatusForbidden),
		Entry("another port of this host", "same-site", http.StatusForbidden),
		Entry("this origin", "same-origin", http.StatusNoContent),
		Entry("typed into the address bar", "none", http.StatusNoContent),
		Entry("not a browser", "", http.StatusNoContent),
	)

	It("forbids framing and content sniffing on every response, refusals included", func() {
		lb, h, _ := listening()
		for _, res := range []*httptest.ResponseRecorder{request(h, "127.0.0.1:"+port(lb), ""), request(h, "elsewhere.example", "")} {
			Expect(res.Header().Get("X-Frame-Options")).To(Equal("DENY"))
			Expect(res.Header().Get("Content-Security-Policy")).To(ContainSubstring("frame-ancestors 'none'"))
			Expect(res.Header().Get("X-Content-Type-Options")).To(Equal("nosniff"))
		}
	})

	It("answers its own address when bound to a loopback address other than the usual three", func() {
		lb, err := transport.NewLoopback("127.0.0.2:0", true)
		Expect(err).NotTo(HaveOccurred())
		ln, err := lb.Listen()
		if err != nil {
			Skip("this machine cannot bind 127.0.0.2: " + err.Error())
		}
		DeferCleanup(ln.Close)
		h := lb.Guard(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
		Expect(request(h, "127.0.0.2:"+port(lb), "").Code).To(Equal(http.StatusNoContent))
	})
})

var _ = Describe("The tailnet listener's guard", func() {
	It("lets a configured CORS origin through, with CORS headers and a preflight answer, and refuses others", func() {
		reached := 0
		h := transport.TailnetGuard("horizon.example.ts.net", []string{"https://ui.example"},
			http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { reached++; w.WriteHeader(http.StatusNoContent) }))
		res := request(h, "horizon.example.ts.net", "https://ui.example")
		Expect(res.Code).To(Equal(http.StatusNoContent))
		Expect(res.Header().Get("Access-Control-Allow-Origin")).To(Equal("https://ui.example"))
		Expect(res.Header().Get("Access-Control-Allow-Credentials")).To(BeEmpty())

		pre := httptest.NewRequest(http.MethodOptions, "/horizon.v1.HorizonService/CreateArea", nil)
		pre.Host = "horizon.example.ts.net"
		pre.Header.Set("Origin", "https://ui.example")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, pre)
		Expect(w.Code).To(Equal(http.StatusNoContent))
		Expect(w.Header().Get("Access-Control-Allow-Headers")).To(ContainSubstring("Connect-Protocol-Version"))
		Expect(reached).To(Equal(1), "the preflight is answered by the guard")

		Expect(request(h, "horizon.example.ts.net", "https://other.example").Code).To(Equal(http.StatusForbidden))
		Expect(request(h, "horizon.example.ts.net", "HTTPS://UI.EXAMPLE").Code).To(Equal(http.StatusForbidden))
	})

	DescribeTable("answers only the name its certificate is for, over TLS, and its own https origin", func(host, origin string, status int) {
		h := transport.TailnetGuard("horizon.example.ts.net", nil, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
		Expect(request(h, host, origin).Code).To(Equal(status))
	},
		Entry("a client with no Origin", "horizon.example.ts.net", "", http.StatusNoContent),
		Entry("the browser at its name", "horizon.example.ts.net", "https://horizon.example.ts.net", http.StatusNoContent),
		Entry("the explicit TLS port", "horizon.example.ts.net:443", "https://horizon.example.ts.net:443", http.StatusNoContent),
		Entry("the explicit TLS port in Host only", "horizon.example.ts.net:443", "https://horizon.example.ts.net", http.StatusNoContent),
		Entry("the short name, which the certificate is not for", "horizon", "", http.StatusMisdirectedRequest),
		Entry("the plain HTTP port", "horizon.example.ts.net:80", "", http.StatusMisdirectedRequest),
		Entry("another port", "horizon.example.ts.net:8443", "", http.StatusMisdirectedRequest),
		Entry("a plain HTTP origin", "horizon.example.ts.net", "http://horizon.example.ts.net", http.StatusForbidden),
		Entry("another origin", "horizon.example.ts.net", "https://elsewhere.example", http.StatusForbidden),
		Entry("a null origin", "horizon.example.ts.net", "null", http.StatusForbidden),
	)

	It("redirects plain HTTP to the same path at its name over TLS, whatever Host the request names", func() {
		h := transport.TailnetRedirectFor("horizon.example.ts.net")
		for _, host := range []string{"horizon", "horizon.example.ts.net", "elsewhere.example"} {
			res := request(h, host, "")
			Expect(res.Code).To(Equal(http.StatusPermanentRedirect), host)
			Expect(res.Header().Get("Location")).To(Equal("https://horizon.example.ts.net/horizon.v1.HorizonService/CreateArea"), host)
		}

		By("and refusing a request for no path, which has nowhere to go")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodOptions, "*", nil))
		Expect(w.Code).To(Equal(http.StatusBadRequest))
		Expect(w.Header().Get("Location")).To(BeEmpty())
	})

	It("refuses at start a CORS origin that could never match", func() {
		Expect(transport.ValidateCORSOrigins([]string{"https://ui.example", "http://ui.example:5173"})).To(Succeed())
		for _, bad := range []string{"https://ui.example/", "HTTPS://ui.example", "file://", "ui.example", "https://ui.example/app",
			"https://u@ui.example", "https://ui.example#x", "https://ui.example:99999", "http://*"} {
			Expect(transport.ValidateCORSOrigins([]string{bad})).To(HaveOccurred(), bad)
		}
	})
})
