package cli

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/steading-ai/horizon/internal/sdnotify"
)

// notifications listens where a notifier sends, and returns what has
// arrived so far each time it is called.
func notifications() (*sdnotify.Notifier, func() []string) {
	dir, err := os.MkdirTemp("", "hzw")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(os.RemoveAll, dir)
	path := filepath.Join(dir, "notify.sock")
	conn, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: path, Net: "unixgram"})
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(conn.Close)
	GinkgoT().Setenv("NOTIFY_SOCKET", path)
	var got []string
	return sdnotify.FromEnvironment(), func() []string {
		buf := make([]byte, 512)
		for {
			_ = conn.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
			n, err := conn.Read(buf)
			if err != nil {
				return got
			}
			got = append(got, string(buf[:n]))
		}
	}
}

var _ = Describe("The watchdog", func() {

	It("pings only while every check passes, says why it stopped, and says what it is doing again once they pass", func(ctx SpecContext) {
		notify, read := notifications()
		var broken atomic.Pointer[error]
		check := func(context.Context) error {
			if err := broken.Load(); err != nil {
				return *err
			}
			return nil
		}
		var status atomic.Pointer[string]
		serving := "serving; schema 4"
		status.Store(&serving)
		wctx, cancel := context.WithCancel(ctx)
		DeferCleanup(cancel)
		go watchdog(wctx, 150*time.Millisecond, []func(context.Context) error{check}, notify, &status, slog.New(slog.DiscardHandler))

		Eventually(read).Should(ContainElement("WATCHDOG=1"))
		failure := errors.New("tailnet backend is Starting")
		broken.Store(&failure)
		Eventually(read).Should(ContainElement("STATUS=unhealthy: tailnet backend is Starting"))
		seen := len(read())
		Consistently(func() []string { return read()[seen:] }, "300ms").ShouldNot(ContainElement("WATCHDOG=1"), "no ping while a check fails")

		broken.Store(nil)
		Eventually(read).Should(ContainElement("WATCHDOG=1\nSTATUS=serving; schema 4"))
	})

	It("finds a server alive that answers its health check at all, and not one that is gone", func(ctx SpecContext) {
		dir, err := os.MkdirTemp("", "hzw")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(os.RemoveAll, dir)
		path := filepath.Join(dir, "h.sock")
		ln, err := net.Listen("unix", path)
		Expect(err).NotTo(HaveOccurred())
		srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		})}
		go func() { _ = srv.Serve(ln) }()
		Expect(answers(path)(ctx)).To(Succeed(), "a server waiting for its database still answers")
		Expect(srv.Close()).To(Succeed())
		Expect(answers(path)(ctx)).To(MatchError(ContainSubstring("does not answer on its socket")))
	})
})

var _ = Describe("Waiting for the tailnet probe", func() {
	// failing is a probe that fails its first n runs, or every run when n
	// is negative.
	failing := func(n int) func(context.Context) error {
		var runs atomic.Int32
		return func(context.Context) error {
			if n < 0 || int(runs.Add(1)) <= n {
				return errors.New("transport: reach the service over the tailnet: connection refused")
			}
			return nil
		}
	}

	It("reports nothing for a probe that passes within its grace, as a node that has just joined does", func(ctx SpecContext) {
		notify, read := notifications()
		var logged bytes.Buffer
		log := slog.New(slog.NewJSONHandler(&logged, &slog.HandlerOptions{Level: slog.LevelInfo}))
		Expect(awaitProbe(ctx, failing(3), time.Minute, 10*time.Millisecond, notify, log)).To(BeTrue())
		Expect(read()).To(Equal([]string{"STATUS=checking the service over the tailnet"}))
		Expect(logged.String()).To(BeEmpty())
	})

	It("says what it waits for once the grace is over, once per reason", func(ctx SpecContext) {
		notify, read := notifications()
		var logged bytes.Buffer
		log := slog.New(slog.NewJSONHandler(&logged, &slog.HandlerOptions{Level: slog.LevelInfo}))
		pctx, cancel := context.WithCancel(ctx)
		done := make(chan bool)
		go func() { done <- awaitProbe(pctx, failing(-1), 50*time.Millisecond, 10*time.Millisecond, notify, log) }()
		Eventually(read).Should(ContainElement("STATUS=waiting for the tailnet: transport: reach the service over the tailnet: connection refused"))
		cancel()
		Eventually(done).Should(Receive(BeFalse()))
		Expect(strings.Count(logged.String(), `"msg":"not ready"`)).To(Equal(1))
	})
})
