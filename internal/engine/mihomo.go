package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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
	"github.com/metacubex/mihomo/log"
	"github.com/metacubex/sing/common"
	"github.com/metacubex/sing/common/bufio"
	"github.com/metacubex/sing/common/network"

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

	failed := func(err error, what string) (Running, error) {
		t.closeProxies()
		if addrInUse(err) {
			return nil, fmt.Errorf("%w：%s%s", ErrPortInUse, addr, what)
		}
		return nil, err
	}
	// HTTP has no UDP, and its listener stays mihomo's.
	if m.Type == model.HTTP {
		ln, err := mhttp.NewWithConfig(cfg, inbound.NewListenConfig(), t, adds...)
		if err != nil {
			return failed(err, "")
		}
		return &running{ln: ln, tunnel: t}, nil
	}
	ln, err := listen(addr)
	if err != nil {
		return failed(err, "")
	}
	host, port, _ := net.SplitHostPort(ln.Address())
	t.port, _ = strconv.Atoi(port)
	switch {
	case !m.UDP:
		t.udpOff = "这个端口没有开启「转发 UDP」"
	case !proxy.SupportUDP():
		// Said here, once for the port, and not again at each request.
		logs.Warnf("端口 %d 开启了「转发 UDP」，但节点 %s 不支持 UDP：UDP 请求会被拒绝", t.port, n.Name)
	default:
		// On the number the port has, which for a port given none is the
		// one the system gave its TCP side.
		if t.udp, err = newUDPRelay(t, net.JoinHostPort(host, port), adds); err != nil {
			_ = ln.Close()
			return failed(err, "（UDP）")
		}
		go t.udp.serve()
	}
	go ln.accept(t, m.Type == model.Mixed, cfg.AuthStore, adds)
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

func (r *running) Stats() Stats {
	t := r.tunnel
	return Stats{Conns: int(t.open.Load()), Up: t.up.Load(), Down: t.down.Load()}
}

func (r *running) Stop() error {
	var err error
	r.once.Do(func() {
		err = r.ln.Close()
		if r.tunnel.udp != nil {
			r.tunnel.udp.close()
		}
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
	// port is the port's number, for the log.
	port int
	// udp is the port's UDP relay: nil for a port that relays none, whose
	// UDP requests are refused. udpOff says why, for a port the user left
	// UDP off on, and refused that it was said.
	udp     *udpRelay
	udpOff  string
	refused sync.Once
	// names are the hosts in UDP packets' destinations, as the node's end
	// resolved them.
	names names

	mu     sync.Mutex
	conns  map[net.Conn]struct{}
	closed bool

	// open counts the clients' connections in hand, and up and down the
	// bytes passed to the node and back, for Stats.
	open     atomic.Int64
	up, down atomic.Int64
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
// goes and by which node at info, a dial that fails as a warning. One
// that ends with nothing come back for what the client sent is recorded
// too (silent), which mihomo's tunnel does not do.
func (t *tunnel) HandleTCPConn(conn net.Conn, metadata *C.Metadata) {
	defer conn.Close()
	if !t.track(conn) {
		return
	}
	defer t.untrack(conn)
	t.open.Add(1)
	defer t.open.Add(-1)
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
	made := time.Now()
	logs.Infof("[TCP] %s --> %s using %s", source(metadata), metadata.RemoteAddress(), t.using)
	var client net.Conn = conn
	sent := false // whether the client's first words went to the node already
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
			// The handshake put off until now is the dial's last step.
			if !t.stopped() {
				logs.Warnf("[TCP] dial %s %s --> %s error: %s", t.using, source(metadata), metadata.RemoteAddress(), err)
			}
			return
		}
		_, _ = bc.Discard(len(buf))
		client, sent = bc, len(buf) > 0
		t.up.Add(int64(len(buf)))
	}
	// Counted as it passes, not as the connection ends: a download shows
	// while it runs. The copies still see through the counter to the node's
	// own connection, for the ways of copying it offers.
	counted := bufio.NewInt64CounterConn(remote, []*atomic.Int64{&t.down}, []*atomic.Int64{&t.up})
	t.silent(metadata, relay(client, counted, sent), time.Since(made))
}

// relayed is how a relay went.
type relayed struct {
	// sent says the client sent something, and down how much came back.
	sent bool
	down int64
	// byNode says the node's side was the first to end, and err what
	// ended it when that was more than its closing.
	byNode bool
	err    error
}

// relay copies both ways between a client and its node until both are
// done, as mihomo's N.Relay does, by the same copies and the same
// half-close, and tells how it went, which N.Relay does not. sent says
// the client's first words went to the node already.
//
// What the client sends first is read here rather than by the copy, which
// counts only what it could pass on: a node that closes before the
// client's first words reach it has still been sent them.
func relay(client, remote net.Conn, sent bool) relayed {
	defer func() {
		_ = client.Close()
		_ = remote.Close()
	}()
	// A side that ends closes the other's writing, which ends the other
	// copy in its turn: the first to return is the side that ended.
	const fromClient, fromNode = 1, 2
	var ended atomic.Int32
	// Set by the copy from the node, and read once it is done.
	var (
		down    int64
		nodeErr error // what ended the node's side, if it ended first
	)
	done := make(chan struct{})
	go func() {
		n, err := bufio.Copy(client, remote)
		if ended.CompareAndSwap(0, fromNode) {
			nodeErr = err
		}
		down = n
		finish(client, err)
		close(done)
	}()
	var err error
	more := true // whether the client may send on
	// refused says the node would not take the client's first words: its
	// side ending, whether or not the other copy has seen that yet.
	refused := false
	if !sent {
		b := firstWords.Get().(*[]byte)
		n, rerr := client.Read(*b)
		if n > 0 {
			sent = true
			if _, err = remote.Write((*b)[:n]); err != nil {
				refused = true
			}
		}
		firstWords.Put(b)
		if rerr != nil {
			more = false
			if err == nil && rerr != io.EOF {
				err = rerr
			}
		}
	}
	if more && err == nil {
		_, err = bufio.Copy(remote, client)
	}
	if !refused {
		ended.CompareAndSwap(0, fromClient)
	}
	finish(remote, err)
	<-done
	r := relayed{sent: sent, down: down}
	switch {
	case ended.Load() == fromNode:
		r.byNode, r.err = true, nodeErr
	case refused:
		r.byNode, r.err = true, err
	}
	if closing(r.err) {
		r.err = nil
	}
	return r
}

// closing reports whether err is a side closing rather than something
// going wrong with it. Streams of some protocols (AnyTLS's) say that their
// far end closed with the error of a connection closed here.
func closing(err error) bool {
	return err == nil || errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) || errors.Is(err, io.ErrClosedPipe)
}

// firstWords are buffers for what a client sends first: a TLS hello or a
// request's head, most of them, which fit; the copy reads what does not.
var firstWords = sync.Pool{New: func() any { b := make([]byte, 4096); return &b }}

// finish ends the writing to c after a copy into it: its write half alone
// when the copy ended cleanly and c can close one half, all of it otherwise.
func finish(c net.Conn, err error) {
	if w, ok := common.Cast[network.WriteCloser](c); ok && err == nil {
		_ = w.CloseWrite()
		return
	}
	_ = c.Close()
}

// silent records a connection that ended with nothing come back: the node
// was reached, and what lay behind it was not. With most protocols a
// destination that does not resolve, refuses or is blocked shows no other
// way: the node takes the connection and then closes it, or never answers.
//
// The node's side ending it, after the client sent something or with an
// error of its own, is a warning. The client ending it after it sent
// something is info: it may have given up on a destination that never
// answered, or changed its mind a moment after asking. A connection the
// client sent nothing on, as a browser opens ahead of need and closes or
// lets lapse unused, is not recorded. Nor is one the node's side ends
// before the client's first words are read: whether it would have sent
// any is not known. That takes a node that answers faster than the client
// sends, as one on this computer, with a protocol that names the
// destination as it connects (AnyTLS).
func (t *tunnel) silent(metadata *C.Metadata, r relayed, took time.Duration) {
	if r.down > 0 || t.stopped() || !r.sent && (!r.byNode || r.err == nil) {
		return
	}
	where := fmt.Sprintf("[TCP] %s --> %s using %s", source(metadata), metadata.RemoteAddress(), t.using)
	switch {
	case r.byNode && r.err != nil:
		logs.Warnf("%s：远端未返回数据就断开（%s）：%s", where, lasted(took), r.err)
	case r.byNode:
		logs.Warnf("%s：远端未返回数据就断开（%s）", where, lasted(took))
	default:
		logs.Infof("%s：未等到远端返回数据，客户端已断开（%s）", where, lasted(took))
	}
}

// lasted is how long a connection was open, as the log says it.
func lasted(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%d ms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1f 秒", d.Seconds())
}

// HandleUDPPacket is never called: none of mihomo's listeners the engine
// opens reads UDP. A port's UDP is read by its own relay (udpRelay).
func (t *tunnel) HandleUDPPacket(packet C.UDPPacket, _ *C.Metadata) { packet.Drop() }

func (t *tunnel) NatTable() C.NatTable { return nil }
