package transport_test

import (
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"tailscale.com/derp/derpserver"
	"tailscale.com/net/netns"
	"tailscale.com/net/stun/stuntest"
	"tailscale.com/tailcfg"
	"tailscale.com/tstest/integration/testcontrol"
	"tailscale.com/types/key"
	"tailscale.com/types/logger"
	"tailscale.com/types/nettype"
)

// suiteT is the suite's *testing.T, which tailscale's test control server
// needs and no spec may hold.
var suiteT *testing.T

func TestTransport(t *testing.T) {
	suiteT = t
	RegisterFailHandler(Fail)
	RunSpecs(t, "transport")
}

var (
	controlOnce sync.Once
	controlURL  string
)

// testControl is the URL of a coordination server of the suite's own, with
// a DERP relay and STUN on loopback, started once per process and stopped
// when the suite ends. It records the tags a node asks for as the node's
// tags.
func testControl() string {
	controlOnce.Do(func() {
		// Loopback relays cannot be reached through tailscale's own
		// network namespace handling.
		netns.SetEnabled(false)
		suiteT.Cleanup(func() { netns.SetEnabled(true) })
		derpMap := relay()
		control := &testcontrol.Server{
			DERPMap:        derpMap,
			DNSConfig:      &tailcfg.DNSConfig{Proxied: true},
			MagicDNSDomain: "tailnet.example.ts.net",
			TagOwners:      map[string][]string{"tag:service": nil},
			Logf:           logger.Discard,
		}
		control.HTTPTestServer = httptest.NewServer(control)
		suiteT.Cleanup(control.HTTPTestServer.Close)
		controlURL = control.HTTPTestServer.URL
	})
	return controlURL
}

// relay is a DERP relay and a STUN server on loopback, as a region of its
// own, stopped when the suite ends.
func relay() *tailcfg.DERPMap {
	d := derpserver.New(key.NewNode(), logger.Discard)
	srv := httptest.NewUnstartedServer(derpserver.Handler(d))
	srv.Config.TLSNextProto = make(map[string]func(*http.Server, *tls.Conn, http.Handler))
	srv.StartTLS()
	stunAddr, stopSTUN := stuntest.ServeWithPacketListener(suiteT, nettype.Std{})
	suiteT.Cleanup(func() {
		srv.CloseClientConnections()
		srv.Close()
		_ = d.Close()
		stopSTUN()
	})
	return &tailcfg.DERPMap{Regions: map[tailcfg.DERPRegionID]*tailcfg.DERPRegion{1: {
		RegionID: 1, RegionCode: "test",
		Nodes: []*tailcfg.DERPNode{{
			Name: "t1", RegionID: 1, HostName: "127.0.0.1", IPv4: "127.0.0.1", IPv6: "none",
			STUNPort: stunAddr.Port, DERPPort: srv.Listener.Addr().(*net.TCPAddr).Port,
			InsecureForTests: true, STUNTestIP: "127.0.0.1",
		}},
	}}}
}
