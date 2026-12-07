package engine

import (
	"context"
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/adapter/inbound"
	N "github.com/metacubex/mihomo/common/net"
	"github.com/metacubex/mihomo/component/auth"
	"github.com/metacubex/mihomo/component/proxydialer"
	C "github.com/metacubex/mihomo/constant"
	authStore "github.com/metacubex/mihomo/listener/auth"
	LC "github.com/metacubex/mihomo/listener/config"
	mhttp "github.com/metacubex/mihomo/listener/http"
	"github.com/metacubex/mihomo/listener/mixed"
	"github.com/metacubex/mihomo/listener/socks"
	"github.com/metacubex/mihomo/log"

	"enet-tools/internal/logs"
	"enet-tools/internal/model"
)

// Mihomo is the Engine on mihomo.
type Mihomo struct{}

var ownLog sync.Once

// NewMihomo returns the engine. mihomo prints its log to stdout from its
// start, process-wide, where a packaged app shows nothing: the engine
// stops that and passes what mihomo says on to the app's log, each line at
// the level mihomo gave it.
func NewMihomo() *Mihomo {
	ownLog.Do(func() {
		log.SetLevel(log.SILENT)
		// Subscribed before anything is said, and read for as long as the
		// app runs: mihomo waits on a subscriber that stops reading.
		said := log.Subscribe()
		go func() {
			for e := range said {
				logs.Logf(levelOf(e.LogLevel), "%s", e.Payload)
			}
		}()
	})
	return &Mihomo{}
}

// levelOf is mihomo's level as the app's log names it.
func levelOf(l log.LogLevel) logs.Level {
	switch l {
	case log.DEBUG:
		return logs.Debug
	case log.WARNING:
		return logs.Warning
	case log.ERROR:
		return logs.Error
	}
	return logs.Info
}

// Start opens m's port, forwarding through n, itself reached through via.
func (*Mihomo) Start(m model.Mapping, n model.Node, via ...model.Node) (Running, error) {
	if !m.Type.Valid() {
		return nil, fmt.Errorf("未知的代理类型 %q", m.Type)
	}
	addr, err := listenAddr(m)
	if err != nil {
		return nil, err
	}
	proxy, chain, err := chainOf(n, via)
	if err != nil {
		return nil, err
	}
	t := &tunnel{proxy: proxy, chain: chain, using: route(n, via), conns: map[net.Conn]struct{}{}}

	var users []auth.AuthUser
	if m.Auth != nil {
		users = []auth.AuthUser{{User: m.Auth.User, Pass: m.Auth.Pass}}
	}
	// A store of this port's own: mihomo's default one is process-wide, and
	// with it comes its global filter of allowed LAN addresses.
	cfg := LC.AuthServer{Enable: true, Listen: addr, AuthStore: authStore.NewAuthStore(auth.NewAuthenticator(users))}
	// Named additions mark the listener as not the default one, which also
	// keeps it out of those global filters.
	adds := []inbound.Addition{inbound.WithInName(fmt.Sprintf("port-%d", m.Port)), inbound.WithSpecialRules("")}
	lc := inbound.NewListenConfig()

	var ln C.Listener
	switch m.Type {
	case model.Mixed:
		ln, err = mixed.NewWithConfig(cfg, lc, t, adds...)
	case model.SOCKS5:
		ln, err = socks.NewWithConfig(cfg, lc, t, adds...)
	case model.HTTP:
		ln, err = mhttp.NewWithConfig(cfg, lc, t, adds...)
	}
	if err != nil {
		t.closeProxies()
		if addrInUse(err) {
			return nil, fmt.Errorf("%w：%s", ErrPortInUse, addr)
		}
		return nil, err
	}
	return &running{ln: ln, tunnel: t}, nil
}

// chainOf makes n's proxy, dialing its server through via: the farthest
// upstream dials directly, each nearer one through the one after it. A
// dialer-proxy in a config names a proxy of mihomo's own tunnel, which the
// engine has none of: the upstream comes from via, or not at all.
func chainOf(n model.Node, via []model.Node) (C.Proxy, []C.Proxy, error) {
	order := slices.Clone(via)
	slices.Reverse(order)
	order = append(order, n)
	var chain []C.Proxy
	for i, x := range order {
		// mihomo may write into the mapping it is given: a copy keeps the
		// node's.
		cfg := maps.Clone(x.Config)
		delete(cfg, "dialer-proxy")
		var opts []adapter.ProxyOption
		if i > 0 {
			opts = append(opts, adapter.WithDialerForAPI(proxydialer.New(chain[i-1], false)))
		}
		p, err := adapter.ParseProxy(cfg, opts...)
		if err != nil {
			for _, c := range chain {
				_ = c.Close()
			}
			return nil, nil, fmt.Errorf("节点「%s」无法使用：%w", x.Name, err)
		}
		chain = append(chain, p)
	}
	return chain[len(chain)-1], chain, nil
}

// route names the nodes a port's traffic passes, in the order it passes
// them: the farthest upstream first, n last.
func route(n model.Node, via []model.Node) string {
	names := make([]string, 0, len(via)+1)
	for _, v := range slices.Backward(via) {
		names = append(names, v.Name)
	}
	return strings.Join(append(names, n.Name), " → ")
}

type running struct {
	ln     C.Listener
	tunnel *tunnel
	once   sync.Once
}

func (r *running) Addr() string { return r.ln.Address() }

func (r *running) Stop() error {
	var err error
	r.once.Do(func() {
		err = r.ln.Close()
		r.tunnel.closeAll()
		r.tunnel.closeProxies()
	})
	return err
}

// tunnel takes what a mihomo listener accepts (it implements C.Tunnel) and
// dials it through the one node, with none of mihomo's rules in between.
type tunnel struct {
	proxy C.Proxy
	// chain is every proxy made for the port, proxy's upstreams first,
	// which close with it.
	chain []C.Proxy
	// using is what the log calls the way out: the node, after the nodes
	// it is reached through.
	using string

	mu     sync.Mutex
	conns  map[net.Conn]struct{}
	closed bool
}

var _ C.Tunnel = (*tunnel)(nil)

func (t *tunnel) closeProxies() {
	for _, p := range t.chain {
		_ = p.Close()
	}
}

func (t *tunnel) track(c net.Conn) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return false
	}
	t.conns[c] = struct{}{}
	return true
}

func (t *tunnel) untrack(c net.Conn) {
	t.mu.Lock()
	delete(t.conns, c)
	t.mu.Unlock()
}

func (t *tunnel) stopped() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.closed
}

// closeAll ends every connection: a listener closing leaves those it
// accepted open.
func (t *tunnel) closeAll() {
	t.mu.Lock()
	t.closed = true
	for c := range t.conns {
		_ = c.Close()
	}
	t.conns = map[net.Conn]struct{}{}
	t.mu.Unlock()
}

// source is where a connection comes from, with the port it came in by
// where mihomo's own log names the program: the port is what tells one
// browser profile's connections from another's.
func source(metadata *C.Metadata) string {
	return fmt.Sprintf("%s(端口 %d)", metadata.SourceAddress(), metadata.InPort)
}

// HandleTCPConn relays one accepted connection through the node. The
// destination is passed on as the browser gave it: a domain stays a domain,
// resolved by the node's end, never here.
//
// Each connection is recorded as mihomo's tunnel records its own: where it
// goes and by which node at info, a dial that fails as a warning.
func (t *tunnel) HandleTCPConn(conn net.Conn, metadata *C.Metadata) {
	defer conn.Close()
	if !t.track(conn) {
		return
	}
	defer t.untrack(conn)
	if !metadata.Valid() {
		logs.Warnf("[Metadata] not valid: %#v", metadata)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), C.DefaultTCPTimeout)
	defer cancel()
	remote, err := t.proxy.DialContext(ctx, metadata)
	if err != nil {
		// A port stopped while it dials fails for no fault of its node.
		if !t.stopped() {
			logs.Warnf("[TCP] dial %s %s --> %s error: %s", t.using, source(metadata), metadata.RemoteAddress(), err)
		}
		return
	}
	if !t.track(remote) {
		remote.Close()
		return
	}
	defer t.untrack(remote)
	logs.Infof("[TCP] %s --> %s using %s", source(metadata), metadata.RemoteAddress(), t.using)
	// Outbounds that shake hands on their first write (vless, trojan …)
	// would wait forever on a server that speaks first: give them what the
	// client sent within a moment, or an empty write, as mihomo's tunnel does.
	if N.NeedHandshake(remote) {
		bc := N.NewBufferedConn(conn)
		_ = bc.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		_, _ = bc.Peek(1)
		_ = bc.SetReadDeadline(time.Time{})
		buf, _ := bc.Peek(bc.Buffered())
		if _, err := remote.Write(buf); err != nil {
			remote.Close()
			return
		}
		_, _ = bc.Discard(len(buf))
		N.Relay(bc, remote)
		return
	}
	N.Relay(conn, remote)
}

// HandleUDPPacket drops UDP: browsers send what they need over TCP, and
// WebRTC is the fingerprint browser's to handle.
func (t *tunnel) HandleUDPPacket(packet C.UDPPacket, _ *C.Metadata) { packet.Drop() }

func (t *tunnel) NatTable() C.NatTable { return nil }
