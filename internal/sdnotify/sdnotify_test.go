package sdnotify_test

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/steading-ai/horizon/internal/sdnotify"
)

var _ = Describe("Notifying systemd", func() {
	It("sends each notification as one datagram to the socket NOTIFY_SOCKET names", func() {
		dir, err := os.MkdirTemp("", "sdn")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(os.RemoveAll, dir)
		path := filepath.Join(dir, "notify.sock")
		conn, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: path, Net: "unixgram"})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(conn.Close)
		GinkgoT().Setenv("NOTIFY_SOCKET", path)

		n := sdnotify.FromEnvironment()
		Expect(n.Enabled()).To(BeTrue())
		Expect(n.Notify(sdnotify.Ready, sdnotify.Status("serving\non two lines"))).To(Succeed())
		buf := make([]byte, 256)
		Expect(conn.SetReadDeadline(time.Now().Add(5 * time.Second))).To(Succeed())
		got, err := conn.Read(buf)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(buf[:got])).To(Equal("READY=1\nSTATUS=serving on two lines"))
	})

	It("does nothing outside a unit that asked to be notified", func() {
		GinkgoT().Setenv("NOTIFY_SOCKET", "")
		n := sdnotify.FromEnvironment()
		Expect(n.Enabled()).To(BeFalse())
		Expect(n.Notify(sdnotify.Ready)).To(Succeed())
	})

	It("reads the watchdog interval systemd set for this process, and no other", func() {
		GinkgoT().Setenv("WATCHDOG_USEC", "30000000")
		GinkgoT().Setenv("WATCHDOG_PID", strconv.Itoa(os.Getpid()))
		interval, ok := sdnotify.WatchdogInterval()
		Expect(ok).To(BeTrue())
		Expect(interval).To(Equal(30 * time.Second))

		GinkgoT().Setenv("WATCHDOG_PID", strconv.Itoa(os.Getpid()+1))
		_, ok = sdnotify.WatchdogInterval()
		Expect(ok).To(BeFalse(), "another process's watchdog")

		GinkgoT().Setenv("WATCHDOG_USEC", "")
		_, ok = sdnotify.WatchdogInterval()
		Expect(ok).To(BeFalse())
	})
})
