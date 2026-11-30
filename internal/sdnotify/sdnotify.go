// Package sdnotify tells systemd how the service is doing, over the socket
// systemd names in NOTIFY_SOCKET for a unit of Type=notify: when it is
// ready, what it is doing, that it is still alive, and that it is stopping
// (sd_notify(3)). Outside such a unit the variable is unset and every call
// does nothing, so the service runs the same from a shell.
package sdnotify

import (
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// The states a notification can carry.
const (
	// Ready says the service has started and can take work.
	Ready = "READY=1"
	// Stopping says the service is shutting down.
	Stopping = "STOPPING=1"
	// Watchdog says the service is alive, which a unit with WatchdogSec=
	// needs at least that often.
	Watchdog = "WATCHDOG=1"
)

// Status is a one-line account of what the service is doing, which
// systemctl status shows.
func Status(text string) string {
	return "STATUS=" + strings.ReplaceAll(text, "\n", " ")
}

// Notifier sends notifications to the socket it was made for.
type Notifier struct {
	addr *net.UnixAddr
}

// FromEnvironment is the notifier NOTIFY_SOCKET names, or one that sends
// nothing when it is unset. A name starting with @ is in the abstract
// namespace.
func FromEnvironment() *Notifier {
	path := os.Getenv("NOTIFY_SOCKET")
	if path == "" {
		return &Notifier{}
	}
	if strings.HasPrefix(path, "@") {
		path = "\x00" + path[1:]
	}
	return &Notifier{addr: &net.UnixAddr{Name: path, Net: "unixgram"}}
}

// Enabled reports whether notifications go anywhere.
func (n *Notifier) Enabled() bool { return n.addr != nil }

// Notify sends the states as one notification.
func (n *Notifier) Notify(states ...string) error {
	if n.addr == nil {
		return nil
	}
	if len(states) == 0 {
		return errors.New("sdnotify: nothing to send")
	}
	conn, err := net.DialUnix("unixgram", nil, n.addr)
	if err != nil {
		return err
	}
	_, err = conn.Write([]byte(strings.Join(states, "\n")))
	return errors.Join(err, conn.Close())
}

// WatchdogInterval is how often systemd expects a Watchdog notification
// from this process, and false when it expects none: WATCHDOG_USEC is
// unset, or WATCHDOG_PID names another process.
func WatchdogInterval() (time.Duration, bool) {
	usec, err := strconv.ParseInt(os.Getenv("WATCHDOG_USEC"), 10, 64)
	if err != nil || usec <= 0 {
		return 0, false
	}
	if pid := os.Getenv("WATCHDOG_PID"); pid != "" && pid != strconv.Itoa(os.Getpid()) {
		return 0, false
	}
	return time.Duration(usec) * time.Microsecond, true
}
