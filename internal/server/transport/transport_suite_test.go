package transport_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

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
	trustTestCA(t)
	RegisterFailHandler(Fail)
	RunSpecs(t, "transport")
}

var (
	controlOnce sync.Once
	controlURL  string
	plainOnce   sync.Once
	plainURL    string
)

// testControl is the URL of a coordination server of the suite's own, with
// a DERP relay and STUN on loopback, started once per process and stopped
// when the suite ends. Its tailnet has MagicDNS on tailnet.example.ts.net
// and gives each node a certificate name there. It records the tags a node
// asks for as the node's tags.
func testControl() string {
	controlOnce.Do(func() { controlURL = startControl("tailnet.example.ts.net") })
	return controlURL
}

// plainControl is a coordination server like testControl's whose tailnet
// has no MagicDNS, so it gives a node no certificate.
func plainControl() string {
	plainOnce.Do(func() { plainURL = startControl("") })
	return plainURL
}

func startControl(magicDNS string) string {
	// Loopback relays cannot be reached through tailscale's own network
	// namespace handling.
	netns.SetEnabled(false)
	suiteT.Cleanup(func() { netns.SetEnabled(true) })
	control := &testcontrol.Server{
		DERPMap:        relay(),
		DNSConfig:      &tailcfg.DNSConfig{Proxied: magicDNS != ""},
		MagicDNSDomain: magicDNS,
		TagOwners:      map[string][]string{"tag:service": nil},
		Logf:           logger.Discard,
	}
	control.HTTPTestServer = httptest.NewServer(control)
	suiteT.Cleanup(control.HTTPTestServer.Close)
	return control.HTTPTestServer.URL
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

// testCA signs the certificates the suite's nodes serve, and testCAKey is
// its key.
var (
	testCA    *x509.Certificate
	testCAKey *ecdsa.PrivateKey
)

// trustTestCA makes a CA of the suite's own the only one the process
// trusts, through SSL_CERT_FILE, which must be set before anything loads
// the system's roots. It also puts tsnet's certificates in read-only
// mode, so a node serves the certificate a spec laid in its state
// directory and never asks a real CA for one.
func trustTestCA(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "horizon spec CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if testCA, err = x509.ParseCertificate(der); err != nil {
		t.Fatal(err)
	}
	testCAKey = key
	file := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSL_CERT_FILE", file)
	t.Setenv("SSL_CERT_DIR", t.TempDir())
	t.Setenv("TS_CERT_SHARE_MODE", "ro")
}

// layCertificate puts a certificate for name, signed by the suite's CA,
// where tsnet looks for the node's certificate in stateDir.
func layCertificate(stateDir, name string) {
	GinkgoHelper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	Expect(err).NotTo(HaveOccurred())
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, testCA, &key.PublicKey, testCAKey)
	Expect(err).NotTo(HaveOccurred())
	keyDER, err := x509.MarshalECPrivateKey(key)
	Expect(err).NotTo(HaveOccurred())
	dir := filepath.Join(stateDir, "certs")
	Expect(os.MkdirAll(dir, 0o700)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(dir, name+".crt"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(dir, name+".key"), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600)).To(Succeed())
}
