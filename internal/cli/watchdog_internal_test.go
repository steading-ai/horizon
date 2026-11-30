package cli

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/steading-ai/horizon/internal/sdnotify"
)

var _ = Describe("The watchdog", func() {
	// notifications listens where a notifier sends, and returns what has
	// arrived so far each time it is called.
	notifications := func() (*sdnotify.Notifier, func() []string) {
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
