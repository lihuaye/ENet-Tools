package engine_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/metacubex/mihomo/transport/socks5"
	"golang.org/x/net/dns/dnsmessage"

	"enet-tools/internal/engine"
	"enet-tools/internal/logs"
	"enet-tools/internal/model"
)

// echoHost is a UDP destination that answers each packet with the same
// bytes, and remembers what it was sent.
type echoHost struct {
	addr string
	mu   sync.Mutex
	got  []string
}

func (e *echoHost) heard() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.got)
}

func (e *echoHost) port() string {
	_, port, _ := net.SplitHostPort(e.addr)
	return port
}

func startEcho(t *testing.T) *echoHost {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	e := &echoHost{addr: pc.LocalAddr().String()}
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			e.mu.Lock()
			e.got = append(e.got, string(buf[:n]))
			e.mu.Unlock()
			_, _ = pc.WriteTo(buf[:n], from)
		}
	}()
	return e
}

// udpClient is a SOCKS5 client with a UDP association open, as a browser
// that sends WebRTC through its proxy holds one.
type udpClient struct {
	control net.Conn
	relay   *net.UDPAddr
	pc      net.PacketConn
}

// requestUDP asks the port at proxy for a UDP association, with a user
// name and password when given, and returns the reply's code and the relay
// it names.
func requestUDP(t *testing.T, proxy string, cred ...string) (control net.Conn, rep byte, relay *net.UDPAddr) {
	t.Helper()
	c, err := net.DialTimeout("tcp", proxy, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	method := byte(0)
	if len(cred) == 2 {
		method = 2
	}
	if _, err := c.Write([]byte{5, 1, method}); err != nil {
		t.Fatal(err)
	}
	chosen := make([]byte, 2)
	if _, err := io.ReadFull(c, chosen); err != nil {
		t.Fatalf("greeting: %v", err)
	}
	if chosen[1] != method {
		return c, 0xff, nil
	}
	if method == 2 {
		req := append([]byte{1, byte(len(cred[0]))}, cred[0]...)
		req = append(append(req, byte(len(cred[1]))), cred[1]...)
		if _, err := c.Write(req); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(c, chosen); err != nil {
			t.Fatalf("credentials: %v", err)
		}
		if chosen[1] != 0 {
			return c, 0xff, nil
		}
	}
	// UDP ASSOCIATE from wherever: 0.0.0.0:0.
	if _, err := c.Write([]byte{5, 3, 0, 1, 0, 0, 0, 0, 0, 0}); err != nil {
		t.Fatal(err)
	}
	head := make([]byte, 10)
	if _, err := io.ReadFull(c, head); err != nil {
		t.Fatalf("reply: %v", err)
	}
	_ = c.SetDeadline(time.Time{})
	return c, head[1], &net.UDPAddr{IP: net.IP(head[4:8]), Port: int(binary.BigEndian.Uint16(head[8:]))}
}

func associate(t *testing.T, proxy string, cred ...string) *udpClient {
	t.Helper()
	control, rep, relay := requestUDP(t, proxy, cred...)
	if rep != 0 {
		t.Fatalf("UDP ASSOCIATE at %s: reply %d, want 0", proxy, rep)
	}
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	return &udpClient{control: control, relay: relay, pc: pc}
}

// send sends payload for dst (host:port) by the relay.
func (c *udpClient) send(t *testing.T, dst string, payload []byte) {
	t.Helper()
	packet, err := socks5.EncodeUDPPacket(socks5.ParseAddr(dst), payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.pc.WriteTo(packet, c.relay); err != nil {
		t.Fatal(err)
	}
}

// receive waits up to wait for a packet from the relay and returns the
// address it says it came from, and what it carries.
func (c *udpClient) receive(wait time.Duration) (from string, payload []byte, err error) {
	_ = c.pc.SetReadDeadline(time.Now().Add(wait))
	buf := make([]byte, 2048)
	n, _, err := c.pc.ReadFrom(buf)
	if err != nil {
		return "", nil, err
	}
	addr, payload, err := socks5.DecodeUDPPacket(buf[:n])
	if err != nil {
		return "", nil, err
	}
	return addr.String(), payload, nil
}

// A port with UDP on relays a client's packets through its node and brings
// the answers back under the address they came from, on SOCKS5 and mixed
// ports alike. Before this a port said yes to every UDP ASSOCIATE and
// named a relay nothing listened on: a fingerprint browser checking the
// proxy's UDP got its packet refused by this computer.
func TestRelaysUDP(t *testing.T) {
	addr, _ := website(t)
	echo := startEcho(t)
	e := engine.NewMihomo()
	nodes := startNodes(t, addr)
	for _, name := range udpNodes {
		far := nodes[name]
		t.Run(name, func(t *testing.T) {
			for _, typ := range []model.ProxyType{model.SOCKS5, model.Mixed} {
				r := start(t, e, model.Mapping{Type: typ, UDP: true}, far.node)
				c := associate(t, r.Addr())
				if _, port, _ := net.SplitHostPort(r.Addr()); strconv.Itoa(c.relay.Port) != port {
					t.Errorf("%s: the relay is on port %d, not the port's own %s", typ, c.relay.Port, port)
				}
				ask := []byte(fmt.Sprintf("ping %s %s", name, typ))
				c.send(t, echo.addr, ask)
				from, got, err := c.receive(5 * time.Second)
				if err != nil || !bytes.Equal(got, ask) || from != echo.addr {
					t.Fatalf("%s: got %q from %q, %v; want %q from %s", typ, got, from, err, ask, echo.addr)
				}
			}
			var through bool
			for _, m := range far.srv.sent() {
				through = through || strconv.Itoa(int(m.DstPort)) == echo.port()
			}
			if !through {
				t.Errorf("the node's end was sent %v: the packets did not go through it", far.srv.sent())
			}
		})
	}
}

// A port with UDP off, an HTTP-less port whose node carries no UDP, and
// any command but CONNECT and UDP ASSOCIATE are answered "command not
// supported", so the client knows; none opens a UDP socket on the port.
func TestRefusesUDP(t *testing.T) {
	addr, _ := website(t)
	nodes := startNodes(t, addr)
	e := engine.NewMihomo()
	noUDP := nodes["trojan"].node
	noUDP.Config = maps.Clone(noUDP.Config)
	noUDP.Config["udp"] = false
	// Each on a number free for UDP as it is picked: what is looked for
	// below is the port's own hold on it, not another program's.
	for name, r := range map[string]engine.Running{
		"UDP off":            start(t, e, model.Mapping{Port: freePort(t), Type: model.SOCKS5}, nodes["trojan"].node),
		"UDP off, mixed":     start(t, e, model.Mapping{Port: freePort(t), Type: model.Mixed}, nodes["trojan"].node),
		"a node with no UDP": start(t, e, model.Mapping{Port: freePort(t), Type: model.SOCKS5, UDP: true}, noUDP),
	} {
		if _, rep, _ := requestUDP(t, r.Addr()); rep != 7 {
			t.Errorf("%s: UDP ASSOCIATE answered %d, want 7 (command not supported)", name, rep)
		}
		pc, err := net.ListenPacket("udp", r.Addr())
		if err != nil {
			t.Errorf("%s: the port holds its UDP side: %v", name, err)
			continue
		}
		pc.Close()
	}
}

// The relay takes packets only from a client with an association open: one
// that never asked gets nothing through, and neither does one whose
// association has closed. SOCKS5's UDP carries no password, so on a port
// with one this is all that keeps the relay from being open to anyone.
func TestUDPNeedsAssociation(t *testing.T) {
	addr, _ := website(t)
	echo := startEcho(t)
	n := startNodes(t, addr)["trojan"].node
	r := start(t, engine.NewMihomo(), model.Mapping{Type: model.SOCKS5, UDP: true, Auth: &model.Auth{User: "ads", Pass: "k3Pq9x"}}, n)

	if _, rep, _ := requestUDP(t, r.Addr()); rep == 0 {
		t.Fatal("a UDP association was given without the port's password")
	}
	relay, _ := net.ResolveUDPAddr("udp", r.Addr())
	stranger, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer stranger.Close()
	uninvited, _ := socks5.EncodeUDPPacket(socks5.ParseAddr(echo.addr), []byte("uninvited"))
	if _, err := stranger.WriteTo(uninvited, relay); err != nil {
		t.Fatal(err)
	}

	c := associate(t, r.Addr(), "ads", "k3Pq9x")
	c.send(t, echo.addr, []byte("invited"))
	if _, got, err := c.receive(5 * time.Second); err != nil || string(got) != "invited" {
		t.Fatalf("with an association: %q, %v", got, err)
	}
	if slices.Contains(echo.heard(), "uninvited") {
		t.Error("a packet sent with no association open was relayed")
	}

	// The association ends with its TCP connection; the port sees that a
	// moment later, so packets are sent until one goes unanswered.
	c.control.Close()
	closed := false
	for range 50 {
		c.send(t, echo.addr, []byte("after"))
		if _, _, err := c.receive(100 * time.Millisecond); err != nil {
			closed = true
			break
		}
	}
	if !closed {
		t.Error("packets are still relayed after the association closed")
	}
}

// nameServer answers DNS questions over TCP: the address of each host in
// hosts, and "no such name" for any other.
func nameServer(t *testing.T, hosts map[string]netip.Addr) netip.AddrPort {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	answer := func(c net.Conn) {
		defer c.Close()
		var size [2]byte
		if _, err := io.ReadFull(c, size[:]); err != nil {
			return
		}
		raw := make([]byte, binary.BigEndian.Uint16(size[:]))
		if _, err := io.ReadFull(c, raw); err != nil {
			return
		}
		var q dnsmessage.Message
		if err := q.Unpack(raw); err != nil || len(q.Questions) != 1 {
			return
		}
		a := dnsmessage.Message{Header: dnsmessage.Header{ID: q.ID, Response: true, RecursionAvailable: true}, Questions: q.Questions}
		name := q.Questions[0].Name
		ip, ok := hosts[name.String()]
		switch {
		case !ok:
			a.RCode = dnsmessage.RCodeNameError
		case q.Questions[0].Type == dnsmessage.TypeA && ip.Is4():
			a.Answers = []dnsmessage.Resource{{
				Header: dnsmessage.ResourceHeader{Name: name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 60},
				Body:   &dnsmessage.AResource{A: ip.As4()},
			}}
		}
		packed, err := a.AppendPack(make([]byte, 2))
		if err != nil {
			return
		}
		binary.BigEndian.PutUint16(packed, uint16(len(packed)-2))
		_, _ = c.Write(packed)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go answer(c)
		}
	}()
	return ln.Addr().(*net.TCPAddr).AddrPort()
}

// A UDP packet for a host name has the name resolved by the node's end,
// through the node, never by this computer's DNS, where the network the
// browser profile hides from would see it; a name that does not resolve
// is recorded, once.
func TestUDPResolvesNamesThroughNode(t *testing.T) {
	addr, _ := website(t)
	echo := startEcho(t)
	dns := nameServer(t, map[string]netip.Addr{target + ".": netip.MustParseAddr("127.0.0.1")})
	engine.SetNameServers(t, dns)
	far := startNodes(t, addr)["trojan"]
	r := start(t, engine.NewMihomo(), model.Mapping{Type: model.SOCKS5, UDP: true}, far.node)

	c := associate(t, r.Addr())
	c.send(t, net.JoinHostPort(target, echo.port()), []byte("by name"))
	from, got, err := c.receive(5 * time.Second)
	if err != nil || string(got) != "by name" || from != echo.addr {
		t.Fatalf("got %q from %q, %v; want %q from %s", got, from, err, "by name", echo.addr)
	}
	var asked bool
	for _, m := range far.srv.hosts() {
		asked = asked || m.DstPort == dns.Port()
	}
	if !asked {
		t.Errorf("the node's end was asked for %v: the name was not resolved through it", far.srv.hosts())
	}

	from0 := mark()
	lost := associate(t, r.Addr())
	lost.send(t, "nowhere.test:9", []byte("one"))
	waitLogged(t, from0, logs.Warning, "nowhere.test:9")
	// The same socket goes on: a second packet for that name, then one for
	// a name that resolves, which is behind it in line. By the time that
	// one's answer is back, the second was looked at.
	lost.send(t, "nowhere.test:9", []byte("two"))
	lost.send(t, net.JoinHostPort(target, echo.port()), []byte("three"))
	if _, got, err := lost.receive(5 * time.Second); err != nil || string(got) != "three" {
		t.Errorf("after a name that did not resolve, the socket's next packet: %q, %v", got, err)
	}
	var warned int
	for _, line := range texts(from0) {
		if bytes.Contains([]byte(line), []byte("nowhere.test:9")) {
			warned++
		}
	}
	if warned != 1 {
		t.Errorf("a name that does not resolve was recorded %d times, want once: %q", warned, texts(from0))
	}
}

// A port with UDP on whose number another program holds for UDP says that
// the port is in use, and lets go of its TCP side.
func TestUDPPortInUse(t *testing.T) {
	// A number free for both, then taken for UDP alone: what keeps the port
	// from opening is its UDP side.
	port := freePort(t)
	held, err := net.ListenPacket("udp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	addr, _ := website(t)
	n := startNodes(t, addr)["trojan"].node
	_, err = engine.NewMihomo().Start(model.Mapping{Port: port, Type: model.SOCKS5, Listen: "127.0.0.1", UDP: true}, n)
	if !errors.Is(err, engine.ErrPortInUse) {
		t.Fatalf("Start with the port's UDP held: %v, want ErrPortInUse", err)
	}
	ln, err := net.Listen("tcp", held.LocalAddr().String())
	if err != nil {
		t.Fatalf("the port that would not open still holds its TCP side: %v", err)
	}
	ln.Close()
}

// UDP through a port is recorded as mihomo's tunnel records it: each of a
// client's sockets at info as it first sends, with where to and by which
// node; one that ends with nothing come back too. A UDP request a port
// refuses for having UDP off is recorded once, not at each one: a browser
// asks every time it starts.
func TestRecordsUDP(t *testing.T) {
	addr, _ := website(t)
	echo := startEcho(t)
	n := startNodes(t, addr)["trojan"].node
	e := engine.NewMihomo()

	from := mark()
	r := start(t, e, model.Mapping{Type: model.SOCKS5, UDP: true}, n)
	c := associate(t, r.Addr())
	c.send(t, echo.addr, []byte("hello"))
	if _, _, err := c.receive(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if _, ok := since(from, logs.Info, "[UDP]", "--> "+echo.addr, "using trojan"); !ok {
		t.Errorf("no record of the UDP session in %q", texts(from))
	}

	c.control.Close()

	// Nothing listens where this one sends: no answer comes. Its session
	// ends as the client's last association closes.
	quiet, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	nowhere := quiet.LocalAddr().String()
	quiet.Close()
	from = mark()
	d := associate(t, r.Addr())
	d.send(t, nowhere, []byte("anyone?"))
	waitLogged(t, from, logs.Info, "--> "+nowhere)
	d.control.Close()
	waitLogged(t, from, logs.Info, "未收到远端返回的数据")

	from = mark()
	off := start(t, e, model.Mapping{Type: model.SOCKS5}, n)
	for range 2 {
		control, rep, _ := requestUDP(t, off.Addr())
		if rep != 7 {
			t.Fatalf("UDP ASSOCIATE on a port with UDP off: reply %d", rep)
		}
		// The port closes a connection it refused, after it has recorded it.
		_, _ = io.Copy(io.Discard, control)
	}
	var said int
	for _, line := range texts(from) {
		if bytes.Contains([]byte(line), []byte("拒绝了 UDP 请求")) {
			said++
		}
	}
	if said != 1 {
		t.Errorf("two refused UDP requests were recorded %d times, want once: %q", said, texts(from))
	}
}

// stunServer answers STUN Binding requests with the address each came
// from, as a public STUN server does; silent, it answers none.
func stunServer(t *testing.T, silent bool) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			if silent || n < 20 || binary.BigEndian.Uint16(buf) != 0x0001 {
				continue
			}
			ap := from.(*net.UDPAddr).AddrPort()
			ip := ap.Addr().Unmap().As4()
			// Binding success, with one XOR-MAPPED-ADDRESS (RFC 8489, 14.2).
			resp := []byte{0x01, 0x01, 0, 12}
			resp = append(resp, buf[4:20]...)
			resp = append(resp, 0x00, 0x20, 0, 8, 0, 0x01)
			resp = binary.BigEndian.AppendUint16(resp, ap.Port()^0x2112)
			for i, b := range ip {
				resp = append(resp, b^buf[4+i])
			}
			_, _ = pc.WriteTo(resp, from)
		}
	}()
	return pc.LocalAddr().String()
}

// A node's UDP is tried through the node, the STUN server's name resolved
// by its end: the address the server saw is returned. A node set to carry
// no UDP says so without asking anything, and one whose UDP gets no
// answer says that, in time.
func TestUDPExit(t *testing.T) {
	addr, _ := website(t)
	nodes := startNodes(t, addr)
	dns := nameServer(t, map[string]netip.Addr{target + ".": netip.MustParseAddr("127.0.0.1")})
	engine.SetNameServers(t, dns)
	engine.SetSTUNWait(t, 200*time.Millisecond)
	e := engine.NewMihomo()
	_, port, _ := net.SplitHostPort(stunServer(t, false))
	stun := net.JoinHostPort(target, port)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	for _, name := range udpNodes {
		far := nodes[name]
		before := len(far.srv.sent())
		ip, err := e.UDPExit(ctx, far.node, nil, stun)
		if err != nil || ip != netip.MustParseAddr("127.0.0.1") {
			t.Errorf("%s: %v, %v; want 127.0.0.1", name, ip, err)
		}
		if len(far.srv.sent()) == before {
			t.Errorf("%s: its far end was sent no packet", name)
		}
	}

	noUDP := nodes["trojan"].node
	noUDP.Config = maps.Clone(noUDP.Config)
	noUDP.Config["udp"] = false
	before := len(nodes["trojan"].srv.hosts())
	if _, err := e.UDPExit(ctx, noUDP, nil, stun); !errors.Is(err, engine.ErrNoUDP) {
		t.Errorf("a node with UDP off: %v, want ErrNoUDP", err)
	}
	if len(nodes["trojan"].srv.hosts()) != before {
		t.Error("a node with UDP off was asked all the same")
	}

	if _, err := e.UDPExit(ctx, nodes["anytls"].node, nil, stunServer(t, true)); !errors.Is(err, engine.ErrNoUDPAnswer) {
		t.Errorf("a STUN server that does not answer: %v, want ErrNoUDPAnswer", err)
	}
}

// The address in a STUN answer is read as the standard writes it: this is
// the start of RFC 5769's sample response for IPv4 (section 2.2), which
// says 192.0.2.1, with its length set to what is kept of it. A parser that
// agreed only with this package's own test server would prove little.
func TestSTUNMapped(t *testing.T) {
	answer := []byte{
		0x01, 0x01, 0x00, 0x1c, // Binding success, 28 bytes of attributes
		0x21, 0x12, 0xa4, 0x42, // magic cookie
		0xb7, 0xe7, 0xa7, 0x01, 0xbc, 0x34, 0xd6, 0x86, 0xfa, 0x87, 0xdf, 0xae, // transaction ID
		0x80, 0x22, 0x00, 0x0b, // SOFTWARE, 11 bytes, padded to 12
		0x74, 0x65, 0x73, 0x74, 0x20, 0x76, 0x65, 0x63, 0x74, 0x6f, 0x72, 0x20,
		0x00, 0x20, 0x00, 0x08, // XOR-MAPPED-ADDRESS
		0x00, 0x01, 0xa1, 0x47, // IPv4, port
		0xe1, 0x12, 0xa6, 0x43, // address
	}
	id := answer[8:20]
	if ip, ok := engine.STUNMapped(answer, id); !ok || ip != netip.MustParseAddr("192.0.2.1") {
		t.Errorf("read %v, %v; want 192.0.2.1", ip, ok)
	}
	other := bytes.Repeat([]byte{7}, 12)
	if ip, ok := engine.STUNMapped(answer, other); ok {
		t.Errorf("an answer to another request was read as ours: %v", ip)
	}
}
