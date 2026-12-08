package engine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/metacubex/mihomo/adapter/inbound"
	N "github.com/metacubex/mihomo/common/net"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/transport/socks5"

	"enet-tools/internal/logs"
)

// A port's UDP: the relay a SOCKS5 UDP ASSOCIATE names, on the port's own
// number. What a client sends there goes out through the node, and what
// comes back returns to the client, as mihomo's tunnel relays UDP: one
// association with the node for each socket of a client's, kept while
// packets pass.
//
// SOCKS5's UDP packets carry no user name or password. The relay takes
// packets only from an address with an association open, which the client
// asked for over TCP, past the port's password when it has one: a port on
// the local network is no open relay.

const (
	// udpIdle is how long a client's socket keeps its way through the node
	// with nothing coming back, as long as mihomo's tunnel keeps one.
	udpIdle = 60 * time.Second
	// udpHoldOff is how long a socket whose node would not take its UDP
	// waits before it asks the node again: a client sends on, by the
	// dozen, and each packet would be a dial that fails and a line of log.
	udpHoldOff = 5 * time.Second
	// udpQueue is the packets of one socket that may wait for the node.
	udpQueue = 64
	// udpSessions bounds the sockets a port relays for at once.
	udpSessions = 512
)

// udpRelay is a port's UDP socket and the clients it relays for.
type udpRelay struct {
	t  *tunnel
	pc net.PacketConn
	in N.EnhancePacketConn
	// adds are the port's additions to a connection's metadata, which name
	// the port in the log.
	adds []inbound.Addition

	mu sync.Mutex
	// clients counts the associations open, by the client's address.
	clients  map[netip.Addr]int
	sessions map[netip.AddrPort]*udpSession
	closed   bool
	full     sync.Once
}

// newUDPRelay opens the relay at addr.
func newUDPRelay(t *tunnel, addr string, adds []inbound.Addition) (*udpRelay, error) {
	// Bound without mihomo's SO_REUSEADDR: the port is this mapping's alone,
	// and another program holding it must show as the port being in use.
	pc, err := net.ListenPacket("udp", addr)
	if err != nil {
		return nil, err
	}
	return &udpRelay{
		t: t, pc: pc, in: N.NewEnhancePacketConn(pc), adds: adds,
		clients: map[netip.Addr]int{}, sessions: map[netip.AddrPort]*udpSession{},
	}, nil
}

func (u *udpRelay) port() int {
	a, _ := u.pc.LocalAddr().(*net.UDPAddr)
	if a == nil {
		return 0
	}
	return a.Port
}

// admit lets the client at ip send, for an association it opened, until the
// function returned is called. Its last association closing ends what the
// relay holds for it.
func (u *udpRelay) admit(ip netip.Addr) (release func()) {
	u.mu.Lock()
	u.clients[ip]++
	u.mu.Unlock()
	return func() {
		var ended []*udpSession
		u.mu.Lock()
		if u.clients[ip]--; u.clients[ip] <= 0 {
			delete(u.clients, ip)
			for src, s := range u.sessions {
				if src.Addr() == ip {
					ended = append(ended, s)
				}
			}
		}
		u.mu.Unlock()
		for _, s := range ended {
			s.end()
		}
	}
}

// serve reads the port's UDP until it closes.
func (u *udpRelay) serve() {
	for {
		data, put, from, err := u.in.WaitReadFrom()
		if err != nil {
			if put != nil {
				put()
			}
			if u.isClosed() || errors.Is(err, net.ErrClosed) {
				return
			}
			// Windows reports here a packet of ours that a client's closed
			// socket refused: nothing of the port's own.
			continue
		}
		u.take(datagram{payload: data, put: put}, from)
	}
}

func (u *udpRelay) isClosed() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.closed
}

// take hands a packet read to the session of the socket it came from, or
// drops it: one that is no SOCKS5 UDP packet, one in fragments (which
// nothing sends), one from an address with no association, or one more
// than its session can hold.
func (u *udpRelay) take(d datagram, from net.Addr) {
	ua, _ := from.(*net.UDPAddr)
	if ua == nil {
		d.drop()
		return
	}
	src := ua.AddrPort()
	src = netip.AddrPortFrom(src.Addr().Unmap(), src.Port())
	var err error
	if d.target, d.payload, err = socks5.DecodeUDPPacket(d.payload); err != nil {
		d.drop()
		return
	}
	s := u.session(src)
	if s == nil {
		d.drop()
		return
	}
	select {
	case s.in <- d:
	default:
		d.drop()
	}
}

// session is the session of the client's socket at src, made at its first
// packet; nil for a socket the relay does not serve.
func (u *udpRelay) session(src netip.AddrPort) *udpSession {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.closed {
		return nil
	}
	if s, ok := u.sessions[src]; ok {
		return s
	}
	if u.clients[src.Addr()] == 0 {
		return nil
	}
	if len(u.sessions) >= udpSessions {
		u.full.Do(func() {
			logs.Warnf("端口 %d 同时转发的 UDP 来源已达 %d 个，新的来源暂不转发", u.t.port, udpSessions)
		})
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &udpSession{relay: u, src: src, in: make(chan datagram, udpQueue), ctx: ctx, cancel: cancel}
	u.sessions[src] = s
	go s.run()
	return s
}

// forget drops a session that is over, and what waited in it.
func (u *udpRelay) forget(s *udpSession) {
	u.mu.Lock()
	if u.sessions[s.src] == s {
		delete(u.sessions, s.src)
	}
	u.mu.Unlock()
	s.end()
	for {
		select {
		case d := <-s.in:
			d.drop()
		default:
			return
		}
	}
}

// close ends the relay and every session: the port is closing.
func (u *udpRelay) close() {
	u.mu.Lock()
	u.closed = true
	var all []*udpSession
	for _, s := range u.sessions {
		all = append(all, s)
	}
	u.mu.Unlock()
	_ = u.pc.Close()
	for _, s := range all {
		s.end()
	}
}

// datagram is one packet from a client: where it goes, as the client wrote
// it, and what it carries. Both lie in the buffer it was read into, which
// put gives back.
type datagram struct {
	target  socks5.Addr
	payload []byte
	put     func()
}

func (d datagram) drop() {
	if d.put != nil {
		d.put()
	}
}

// udpSession relays for one socket of a client's.
type udpSession struct {
	relay *udpRelay
	src   netip.AddrPort
	in    chan datagram
	// ctx ends with the session.
	ctx    context.Context
	cancel context.CancelFunc

	mu sync.Mutex
	pc C.PacketConn // the way through the node, once there is one
	// names are the hosts the client named as destinations, as the node's
	// end resolved them; the zero address for one it could not.
	names map[string]netip.Addr

	// sent and got count the packets passed to the node and back.
	sent, got atomic.Int64
}

// end closes the session's way through the node, which ends its copying.
func (s *udpSession) end() {
	s.cancel()
	s.mu.Lock()
	pc := s.pc
	s.mu.Unlock()
	if pc != nil {
		_ = pc.Close()
	}
}

// through keeps pc as the session's way through the node, unless the
// session ended while the node was being reached.
func (s *udpSession) through(pc C.PacketConn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return false
	}
	s.pc = pc
	return true
}

// run reaches the node at the socket's first packet and passes on what the
// socket sends, in the order it was sent, until the session ends: nothing
// comes back for udpIdle, the client's last association closes, or the
// port does.
//
// Each session is recorded as mihomo's tunnel records its own: where its
// first packet goes and by which node at info, a node that will not take
// it as a warning. After such a node the session waits udpHoldOff, with
// what the socket sends meanwhile dropped, before the socket may try again.
func (s *udpSession) run() {
	t := s.relay.t
	defer s.relay.forget(s)
	// The first packet with somewhere to go: one for a host that does not
	// resolve is dropped, and the next looked at.
	var (
		first datagram
		dest  netip.AddrPort
	)
	for {
		select {
		case first = <-s.in:
		case <-s.ctx.Done():
			return
		case <-time.After(udpIdle):
			return
		}
		var err error
		if dest, err = s.resolve(first.target); err == nil {
			break
		}
		first.drop()
	}
	metadata := s.metadata(first.target)
	where := fmt.Sprintf("%s --> %s", source(metadata), metadata.RemoteAddress())
	dial := metadata.Clone()
	dial.Host, dial.DstIP = "", dest.Addr()
	ctx, cancel := context.WithTimeout(s.ctx, C.DefaultUDPTimeout)
	pc, err := t.proxy.ListenPacketContext(ctx, dial)
	cancel()
	if err != nil {
		first.drop()
		// A port stopped, or an association closed, while it dials fails
		// for no fault of its node.
		if s.ctx.Err() == nil {
			logs.Warnf("[UDP] dial %s %s error: %s", t.using, where, err)
			select {
			case <-time.After(udpHoldOff):
			case <-s.ctx.Done():
			}
		}
		return
	}
	if !s.through(pc) {
		first.drop()
		_ = pc.Close()
		return
	}
	logs.Infof("[UDP] %s using %s", where, t.using)
	made := time.Now()
	back := make(chan udpEnd, 1)
	go func() { back <- s.returns(pc, dest) }()
	s.send(pc, first, dest)
	for {
		select {
		case d := <-s.in:
			to, err := s.resolve(d.target)
			if err != nil {
				d.drop()
				continue
			}
			s.send(pc, d, to)
		case end := <-back:
			s.silent(where, end, time.Since(made))
			return
		case <-s.ctx.Done():
			s.silent(where, udpEnd{}, time.Since(made))
			return
		}
	}
}

// metadata describes a packet's way for the log and for the node: from the
// client's socket, by this port, to target.
func (s *udpSession) metadata(target socks5.Addr) *C.Metadata {
	_, metadata := inbound.NewPacket(target, clientPacket{s}, C.SOCKS5, s.relay.adds...)
	return metadata
}

// clientPacket stands for a session's packets where mihomo wants one to
// read the client's and the port's addresses from.
type clientPacket struct{ s *udpSession }

func (p clientPacket) Data() []byte                            { return nil }
func (p clientPacket) WriteBack([]byte, net.Addr) (int, error) { return 0, net.ErrClosed }
func (p clientPacket) Drop()                                   {}
func (p clientPacket) LocalAddr() net.Addr                     { return net.UDPAddrFromAddrPort(p.s.src) }
func (p clientPacket) InAddr() net.Addr                        { return p.s.relay.pc.LocalAddr() }

// resolve is where a packet for target goes. An address is taken as it is;
// a host name is resolved by the node's end, never here, once for the
// session, and one it cannot resolve is recorded once too: the client
// sends on. Only run calls it.
func (s *udpSession) resolve(target socks5.Addr) (netip.AddrPort, error) {
	if ua := target.UDPAddr(); ua != nil {
		ap := ua.AddrPort()
		return netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port()), nil
	}
	metadata := s.metadata(target)
	host := metadata.Host
	if host == "" {
		return netip.AddrPort{}, errNoAddress
	}
	ip, known := s.names[host]
	if !known {
		t := s.relay.t
		ctx, cancel := context.WithTimeout(s.ctx, C.DefaultUDPTimeout)
		var err error
		ip, err = t.lookup(ctx, host)
		cancel()
		if s.ctx.Err() != nil {
			return netip.AddrPort{}, s.ctx.Err()
		}
		if err != nil {
			logs.Warnf("[UDP] %s --> %s using %s：节点端没能解析这个域名：%s", source(metadata), metadata.RemoteAddress(), t.using, err)
		}
		if s.names == nil {
			s.names = map[string]netip.Addr{}
		}
		s.names[host] = ip
	}
	if !ip.IsValid() {
		return netip.AddrPort{}, errNoAddress
	}
	return netip.AddrPortFrom(ip, metadata.DstPort), nil
}

// send passes one packet on to the node.
func (s *udpSession) send(pc C.PacketConn, d datagram, to netip.AddrPort) {
	defer d.drop()
	if _, err := pc.WriteTo(d.payload, net.UDPAddrFromAddrPort(to)); err != nil {
		return
	}
	s.sent.Add(1)
	s.relay.t.up.Add(int64(len(d.payload)))
	// Sending keeps the way through the node, as it does in mihomo's tunnel.
	_ = pc.SetReadDeadline(time.Now().Add(udpIdle))
}

// udpEnd is how a session's way through the node ended: by the node's
// side, with err when that was more than its closing, or not by it, when
// nothing came back for udpIdle or the session was ended here.
type udpEnd struct {
	byNode bool
	err    error
}

// returns passes back to the client what the node returns, each packet
// under the address it came from, until the way through the node ends,
// and tells how it ended. first is where the session's first packet went,
// which stands for a sender the node does not name.
func (s *udpSession) returns(pc C.PacketConn, first netip.AddrPort) udpEnd {
	defer s.end()
	client := net.UDPAddrFromAddrPort(s.src)
	for {
		_ = pc.SetReadDeadline(time.Now().Add(udpIdle))
		data, put, from, err := pc.WaitReadFrom()
		if err != nil {
			if put != nil {
				put()
			}
			var ne net.Error
			if s.ctx.Err() != nil || errors.Is(err, os.ErrDeadlineExceeded) || errors.As(err, &ne) && ne.Timeout() {
				return udpEnd{}
			}
			return udpEnd{byNode: true, err: err}
		}
		sender := first
		if ua, _ := from.(*net.UDPAddr); ua != nil {
			ap := ua.AddrPort()
			sender = netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
		}
		packet, err := socks5.EncodeUDPPacket(socks5.AddrFromStdAddrPort(sender), data)
		n := len(data)
		if put != nil {
			put()
		}
		if err != nil {
			continue
		}
		// The port's socket closing is the port closing.
		if _, err := s.relay.pc.WriteTo(packet, client); err != nil {
			return udpEnd{}
		}
		s.got.Add(1)
		s.relay.t.down.Add(int64(n))
	}
}

// silent records a session that ended with nothing come back for what the
// client sent, as the tunnel records such a TCP connection: with UDP it is
// the only sign of a node that takes packets and passes none on. The
// node's side ending it is a warning; nothing come back by the time the
// session lapsed, or its client closed it, is info.
func (s *udpSession) silent(where string, end udpEnd, took time.Duration) {
	t := s.relay.t
	if s.got.Load() > 0 || s.sent.Load() == 0 || t.stopped() {
		return
	}
	where = fmt.Sprintf("[UDP] %s using %s", where, t.using)
	switch {
	case !end.byNode:
		logs.Infof("%s：未收到远端返回的数据（发出 %d 个包，%s）", where, s.sent.Load(), lasted(took))
	case closing(end.err):
		logs.Warnf("%s：远端未返回数据就断开（%s）", where, lasted(took))
	default:
		logs.Warnf("%s：远端未返回数据就断开（%s）：%s", where, lasted(took), end.err)
	}
}
