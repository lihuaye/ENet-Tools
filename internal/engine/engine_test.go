package engine_test

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"sync"
	"testing"
	"time"

	N "github.com/metacubex/mihomo/common/net"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/listener/inbound"

	"enet-tools/internal/engine"
	"enet-tools/internal/model"
)

// target is a host name nothing resolves: a request reaches the website only
// if the node's end, not this computer, takes the name.
const target = "target.test"

const uuid = "b831381d-6324-4d53-ad4f-8cda48b30811"

// server is the far end of a node: it records where each connection asks to
// go, and sends the target host to the test's website.
type server struct {
	website string
	mu      sync.Mutex
	asked   []C.Metadata
	packets []C.Metadata // where each UDP packet asked to go
}

func (s *server) HandleTCPConn(conn net.Conn, m *C.Metadata) {
	defer conn.Close()
	s.mu.Lock()
	s.asked = append(s.asked, *m)
	s.mu.Unlock()
	addr := m.RemoteAddress()
	if m.Host == target {
		addr = s.website
	}
	rc, err := net.Dial("tcp", addr)
	if err != nil {
		return
	}
	N.Relay(conn, rc)
}

// HandleUDPPacket sends a packet on to where it asks to go and returns the
// one answer that comes for it, under the address it came from.
func (s *server) HandleUDPPacket(p C.UDPPacket, m *C.Metadata) {
	data := append([]byte(nil), p.Data()...)
	p.Drop()
	s.mu.Lock()
	s.packets = append(s.packets, *m)
	s.mu.Unlock()
	dst := m.UDPAddr()
	if dst == nil {
		return
	}
	go func() {
		pc, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			return
		}
		defer pc.Close()
		if _, err := pc.WriteTo(data, dst); err != nil {
			return
		}
		_ = pc.SetReadDeadline(time.Now().Add(5 * time.Second))
		buf := make([]byte, 2048)
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			return
		}
		_, _ = p.WriteBack(buf[:n], from)
	}()
}
func (s *server) NatTable() C.NatTable { return nil }

func (s *server) sent() []C.Metadata {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]C.Metadata(nil), s.packets...)
}

func (s *server) hosts() []C.Metadata {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]C.Metadata(nil), s.asked...)
}

func selfSigned(t *testing.T) (cert, key string) {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"},
		DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	kd, _ := x509.MarshalECPrivateKey(k)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kd}))
}

// udpNodes are the nodes the UDP tests go through: those that carry UDP
// inside their TCP connection. Shadowsocks and Hysteria2 reach their server
// over UDP itself, from a socket mihomo binds to every address ([::]:0),
// and macOS may give such a socket a port that a socket on 127.0.0.1 holds
// already: 76 of 1200 did, beside 1200 of those. What a server on the
// loopback answers then goes to the other socket, and a test that waited
// for it fails, about once in a thousand sessions. A real node answers to
// this computer's address on its network, where nothing else listens.
var udpNodes = []string{"vless", "anytls", "trojan"}

// freePort is a port free for TCP and UDP both, on the loopback.
func freePort(t *testing.T) int {
	t.Helper()
	for range 20 {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := ln.Addr().(*net.TCPAddr).Port
		pc, err := net.ListenPacket("udp", ln.Addr().String())
		ln.Close()
		if err == nil {
			pc.Close()
			return port
		}
	}
	t.Fatal("no port free for TCP and UDP both")
	return 0
}

type farEnd struct {
	node model.Node
	srv  *server
}

// startNodes starts, in this process, the server of each protocol the app
// supports, and returns a node for each as an import would make it.
func startNodes(t *testing.T, website string) map[string]farEnd {
	t.Helper()
	cert, key := selfSigned(t)
	base := func(n string) inbound.BaseOption {
		return inbound.BaseOption{NameStr: n, Listen: "127.0.0.1", Port: "0"}
	}
	type listener interface {
		Listen(C.Tunnel) error
		Close() error
		Address() string
	}
	specs := []struct {
		name   string
		start  func() (listener, error)
		config func(port int) map[string]any
	}{
		{"vless", func() (listener, error) {
			// Plain TCP vless is refused unless asked for: fine on loopback.
			return inbound.NewVless(&inbound.VlessOption{BaseOption: base("vless"), Users: []inbound.VlessUser{{UUID: uuid}}, AllowInsecure: true})
		}, func(p int) map[string]any {
			return map[string]any{"name": "vless", "type": "vless", "server": "127.0.0.1", "port": p, "uuid": uuid, "network": "tcp"}
		}},
		{"anytls", func() (listener, error) {
			return inbound.NewAnyTLS(&inbound.AnyTLSOption{BaseOption: base("anytls"), Users: map[string]string{"u": "any-pass"}, Certificate: cert, PrivateKey: key})
		}, func(p int) map[string]any {
			// The server's address, not localhost: a runner may resolve that
			// to ::1 first, where the server does not listen.
			return map[string]any{"name": "anytls", "type": "anytls", "server": "127.0.0.1", "port": p, "password": "any-pass", "sni": "localhost", "skip-cert-verify": true}
		}},
		{"trojan", func() (listener, error) {
			return inbound.NewTrojan(&inbound.TrojanOption{BaseOption: base("trojan"), Users: []inbound.TrojanUser{{Password: "trojan-pass"}}, Certificate: cert, PrivateKey: key})
		}, func(p int) map[string]any {
			return map[string]any{"name": "trojan", "type": "trojan", "server": "127.0.0.1", "port": p, "password": "trojan-pass", "sni": "localhost", "skip-cert-verify": true}
		}},
		{"ss", func() (listener, error) {
			return inbound.NewShadowSocks(&inbound.ShadowSocksOption{BaseOption: base("ss"), Cipher: "aes-256-gcm", Password: "ss-pass"})
		}, func(p int) map[string]any {
			return map[string]any{"name": "ss", "type": "ss", "server": "127.0.0.1", "port": p, "cipher": "aes-256-gcm", "password": "ss-pass"}
		}},
		{"hysteria2", func() (listener, error) {
			return inbound.NewHysteria2(&inbound.Hysteria2Option{BaseOption: base("hy2"), Users: map[string]string{"u": "hy2-pass"}, Certificate: cert, PrivateKey: key})
		}, func(p int) map[string]any {
			return map[string]any{"name": "hysteria2", "type": "hysteria2", "server": "127.0.0.1", "port": p, "password": "hy2-pass", "sni": "localhost", "skip-cert-verify": true}
		}},
	}
	out := map[string]farEnd{}
	for _, s := range specs {
		in, err := s.start()
		if err != nil {
			t.Fatalf("%s server: %v", s.name, err)
		}
		srv := &server{website: website}
		if err := in.Listen(srv); err != nil {
			t.Fatalf("%s listen: %v", s.name, err)
		}
		t.Cleanup(func() { in.Close() })
		ap, err := netip.ParseAddrPort(in.Address())
		if err != nil {
			t.Fatal(err)
		}
		cfg := s.config(int(ap.Port()))
		cfg["udp"] = true // as a subscription's nodes and imported links have it
		out[s.name] = farEnd{node: model.Node{ID: s.name, Name: s.name, Proto: s.name, Config: cfg}, srv: srv}
	}
	return out
}

// website starts the site the requests are for, saying which host was asked.
func website(t *testing.T) (addr string, page string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "hello %s", r.Host)
	}))
	t.Cleanup(srv.Close)
	addr = srv.Listener.Addr().String()
	_, port, _ := net.SplitHostPort(addr)
	return addr, "http://" + target + ":" + port + "/"
}

// via fetches page through a proxy URL (socks5:// or http://), as a browser
// set to that proxy does: the host name is sent, not resolved.
func via(proxy, page string) (string, error) {
	pu, _ := url.Parse(proxy)
	c := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(pu), DisableKeepAlives: true}}
	resp, err := c.Get(page)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d: %s", resp.StatusCode, b)
	}
	return string(b), nil
}

// viaConnect fetches page through an HTTP proxy's CONNECT, as browsers do for
// HTTPS.
func viaConnect(proxyAddr, page string) (string, error) {
	pu, _ := url.Parse(page)
	c, err := net.DialTimeout("tcp", proxyAddr, 5*time.Second)
	if err != nil {
		return "", err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprintf(c, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", pu.Host, pu.Host)
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("CONNECT status %d", resp.StatusCode)
	}
	fmt.Fprintf(c, "GET / HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", pu.Host)
	r2, err := http.ReadResponse(br, nil)
	if err != nil {
		return "", err
	}
	defer r2.Body.Close()
	b, _ := io.ReadAll(r2.Body)
	return string(b), nil
}

func start(t *testing.T, e engine.Engine, m model.Mapping, n model.Node) engine.Running {
	t.Helper()
	if m.Listen == "" {
		m.Listen = "127.0.0.1"
	}
	// A port that relays UDP needs its number free for UDP too, which the
	// number the system gives its TCP side may not be: one is found for
	// both, and another if something took it meanwhile.
	pick := m.UDP && m.Port == 0
	var (
		r   engine.Running
		err error
	)
	for range 5 {
		if pick {
			m.Port = freePort(t)
		}
		if r, err = e.Start(m, n); !pick || !errors.Is(err, engine.ErrPortInUse) {
			break
		}
	}
	if err != nil {
		t.Fatalf("Start %s %s: %v", m.Type, n.Name, err)
	}
	t.Cleanup(func() { r.Stop() })
	return r
}

// A mapping forwards a browser's requests through its node, for every
// protocol and on every kind of port, and the node's end resolves the host.
func TestForwardsThroughNode(t *testing.T) {
	addr, page := website(t)
	_, port, _ := net.SplitHostPort(addr)
	want := "hello " + target + ":" + port
	e := engine.NewMihomo()
	for name, far := range startNodes(t, addr) {
		t.Run(name, func(t *testing.T) {
			mixed := start(t, e, model.Mapping{Type: model.Mixed}, far.node).Addr()
			socks := start(t, e, model.Mapping{Type: model.SOCKS5}, far.node).Addr()
			httpOnly := start(t, e, model.Mapping{Type: model.HTTP}, far.node).Addr()
			for path, get := range map[string]func() (string, error){
				"mixed socks5":  func() (string, error) { return via("socks5://"+mixed, page) },
				"mixed CONNECT": func() (string, error) { return viaConnect(mixed, page) },
				"mixed http":    func() (string, error) { return via("http://"+mixed, page) },
				"socks5":        func() (string, error) { return via("socks5://"+socks, page) },
				"http CONNECT":  func() (string, error) { return viaConnect(httpOnly, page) },
				"http":          func() (string, error) { return via("http://"+httpOnly, page) },
			} {
				if got, err := get(); err != nil || got != want {
					t.Errorf("%s: %q, %v; want %q", path, got, err, want)
				}
			}
			for _, m := range far.srv.hosts() {
				if m.Host != target || m.DstIP.IsValid() {
					t.Errorf("the node's end was asked for host %q, IP %v: resolved here", m.Host, m.DstIP)
				}
			}
		})
	}
}

// Stopping a mapping ends its connections and frees its port at once, and
// leaves another mapping working.
func TestStop(t *testing.T) {
	addr, page := website(t)
	nodes := startNodes(t, addr)
	e := engine.NewMihomo()
	a, err := e.Start(model.Mapping{Type: model.Mixed, Listen: "127.0.0.1"}, nodes["vless"].node)
	if err != nil {
		t.Fatal(err)
	}
	b := start(t, e, model.Mapping{Type: model.Mixed}, nodes["anytls"].node)

	// A connection open through a, waiting on its tunnel.
	held, err := net.Dial("tcp", a.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	fmt.Fprintf(held, "CONNECT %s:1 HTTP/1.1\r\nHost: x\r\n\r\n", target)
	time.Sleep(200 * time.Millisecond)

	if err := a.Stop(); err != nil {
		t.Fatal(err)
	}
	_ = held.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.ReadAll(held); err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			t.Error("a connection through the stopped mapping is still open")
		}
	}
	if _, err := via("socks5://"+b.Addr(), page); err != nil {
		t.Errorf("the other mapping broke: %v", err)
	}
	ln, err := net.Listen("tcp", a.Addr())
	if err != nil {
		t.Fatalf("the stopped mapping's port is still held: %v", err)
	}
	ln.Close()
}

// A port another program holds says so.
func TestPortInUse(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	addr, _ := website(t)
	n := startNodes(t, addr)["ss"].node
	port := ln.Addr().(*net.TCPAddr).Port
	_, err = engine.NewMihomo().Start(model.Mapping{Port: port, Type: model.Mixed, Listen: "127.0.0.1"}, n)
	if !errors.Is(err, engine.ErrPortInUse) {
		t.Errorf("Start on a held port: %v, want ErrPortInUse", err)
	}
}

// With a user name and password, a port turns away requests without them
// and serves those with them, on SOCKS5 and HTTP alike.
func TestAuth(t *testing.T) {
	addr, page := website(t)
	n := startNodes(t, addr)["trojan"].node
	r := start(t, engine.NewMihomo(), model.Mapping{Type: model.Mixed, Auth: &model.Auth{User: "ads", Pass: "k3Pq9x"}}, n)
	for _, scheme := range []string{"socks5", "http"} {
		if _, err := via(scheme+"://"+r.Addr(), page); err == nil {
			t.Errorf("%s without credentials got through", scheme)
		}
		if _, err := via(scheme+"://ads:k3Pq9x@"+r.Addr(), page); err != nil {
			t.Errorf("%s with credentials: %v", scheme, err)
		}
	}
}

// A port open to the local network needs a user name and password.
func TestLANNeedsAuth(t *testing.T) {
	addr, _ := website(t)
	n := startNodes(t, addr)["ss"].node
	e := engine.NewMihomo()
	if _, err := e.Start(model.Mapping{Type: model.Mixed, Listen: "0.0.0.0"}, n); !errors.Is(err, engine.ErrAuthRequired) {
		t.Errorf("0.0.0.0 without credentials: %v, want ErrAuthRequired", err)
	}
	r, err := e.Start(model.Mapping{Type: model.Mixed, Listen: "0.0.0.0", Auth: &model.Auth{User: "u", Pass: "p"}}, n)
	if err != nil {
		t.Fatalf("0.0.0.0 with credentials: %v", err)
	}
	r.Stop()
}

// A node reached through an upstream connects to its server through that
// upstream (an airport's node in front of a residential proxy), and its
// own far end still resolves the host; a dialer-proxy left in a config,
// which names a proxy of mihomo's own, is not followed.
func TestForwardsThroughChain(t *testing.T) {
	addr, page := website(t)
	_, port, _ := net.SplitHostPort(addr)
	want := "hello " + target + ":" + port
	nodes := startNodes(t, addr)
	last, first := nodes["trojan"], nodes["ss"]
	last.node.Config["dialer-proxy"] = "an airport's group"
	e := engine.NewMihomo()

	r, err := e.Start(model.Mapping{Type: model.Mixed, Listen: "127.0.0.1"}, last.node, first.node)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	if got, err := via("socks5://"+r.Addr(), page); err != nil || got != want {
		t.Fatalf("%q, %v; want %q", got, err, want)
	}
	server := fmt.Sprint(last.node.Config["port"])
	var reached bool
	for _, m := range first.srv.hosts() {
		reached = reached || fmt.Sprint(m.DstPort) == server
	}
	if !reached {
		t.Errorf("the upstream was asked for %v, not the trojan server's port %s", first.srv.hosts(), server)
	}
	for _, m := range last.srv.hosts() {
		if m.Host != target {
			t.Errorf("the far end was asked for %+v", m)
		}
	}
}

// A node's delay is measured through it, to the address asked for: its far
// end makes the request; a node that does not answer fails, in time.
func TestDelay(t *testing.T) {
	addr, page := website(t)
	nodes := startNodes(t, addr)
	e := engine.NewMihomo()
	for _, name := range []string{"ss", "trojan"} {
		far := nodes[name]
		before := len(far.srv.hosts())
		d, err := e.Delay(context.Background(), far.node, nil, page)
		if err != nil || d <= 0 {
			t.Errorf("%s: %v, %v", name, d, err)
		}
		if len(far.srv.hosts()) == before {
			t.Errorf("%s: its far end was not asked", name)
		}
	}
	dead := nodes["ss"].node
	dead.Config = maps.Clone(dead.Config)
	dead.Config["port"] = 1 // nothing listens there
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := e.Delay(ctx, dead, nil, page); err == nil {
		t.Error("a node with nothing behind it answered")
	}
}
