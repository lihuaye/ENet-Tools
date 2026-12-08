package engine

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"slices"
	"sync/atomic"

	"github.com/metacubex/mihomo/adapter/inbound"
	N "github.com/metacubex/mihomo/common/net"
	"github.com/metacubex/mihomo/component/auth"
	C "github.com/metacubex/mihomo/constant"
	mhttp "github.com/metacubex/mihomo/listener/http"
	"github.com/metacubex/mihomo/listener/socks"
	"github.com/metacubex/mihomo/transport/socks4"
	"github.com/metacubex/mihomo/transport/socks5"

	"enet-tools/internal/logs"
)

// A SOCKS5 or mixed port's listener. mihomo's own answer every UDP
// ASSOCIATE with yes and name the port itself as the relay, whether or not
// anything reads UDP there: a fingerprint browser that checks a proxy's UDP
// is then told of a relay that refuses its packets. The engine answers
// SOCKS5 itself, to say no where the port relays no UDP, and to know which
// clients asked where it does. SOCKS4 and HTTP stay mihomo's.

// inlet is the listener: what it accepts is served by its tunnel.
type inlet struct {
	ln     net.Listener
	addr   string
	closed atomic.Bool
}

var _ C.Listener = (*inlet)(nil)

func (l *inlet) RawAddress() string { return l.addr }
func (l *inlet) Address() string    { return l.ln.Addr().String() }

func (l *inlet) Close() error {
	l.closed.Store(true)
	return l.ln.Close()
}

// listen binds addr for a SOCKS5 port, without accepting yet: what Start
// sets up after it (the port's UDP) must be there for the first client.
func listen(addr string) (*inlet, error) {
	ln, err := inbound.NewListenConfig().Listen(context.Background(), "tcp", addr)
	if err != nil {
		return nil, err
	}
	return &inlet{ln: ln, addr: addr}, nil
}

// accept serves the port's clients until it closes; a mixed port takes
// HTTP too.
func (l *inlet) accept(t *tunnel, mixed bool, store auth.AuthStore, adds []inbound.Addition) {
	// Clipped: each connection appends its user, and none may write over
	// another's.
	adds = slices.Clip(adds)
	for {
		c, err := l.ln.Accept()
		if err != nil {
			if l.closed.Load() || errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		go t.serve(c, mixed, store, adds)
	}
}

// serve tells what a client speaks by its first byte, as mihomo's
// listeners do.
func (t *tunnel) serve(c net.Conn, mixed bool, store auth.AuthStore, adds []inbound.Addition) {
	conn := N.NewBufferedConn(c)
	head, err := conn.Peek(1)
	if err != nil {
		_ = c.Close()
		return
	}
	switch {
	case head[0] == socks4.Version:
		socks.HandleSocks4(conn, t, store, adds...)
	case head[0] == socks5.Version:
		t.serveSocks5(conn, store.Authenticator(), adds)
	case mixed:
		mhttp.HandleConn(conn, t, store, adds...)
	default:
		_ = c.Close()
	}
}

// SOCKS5's replies to a request (RFC 1928, section 6).
const (
	repSucceeded           = 0
	repCommandNotSupported = 7
)

// serveSocks5 takes one SOCKS5 client: a CONNECT goes through the node, a
// UDP ASSOCIATE to the port's relay, and anything else is refused.
func (t *tunnel) serveSocks5(conn net.Conn, users auth.Authenticator, adds []inbound.Addition) {
	target, command, user, err := handshake(conn, users)
	if err != nil {
		_ = conn.Close()
		return
	}
	switch command {
	case socks5.CmdConnect:
		// Answered before the node is reached, as mihomo answers it: the
		// client's first words are what some protocols connect with.
		if err := reply(conn, repSucceeded, conn.LocalAddr()); err != nil {
			_ = conn.Close()
			return
		}
		t.HandleTCPConn(inbound.NewSocket(target, conn, C.SOCKS5, append(adds, inbound.WithInUser(user))...))
	case socks5.CmdUDPAssociate:
		t.associate(conn)
	default:
		_ = reply(conn, repCommandNotSupported, nil)
		_ = conn.Close()
	}
}

// associate answers a UDP ASSOCIATE. A port that relays UDP names its relay
// and takes the client's packets for as long as this connection stays
// open, which is how SOCKS5 ends an association; one that does not says
// that the command is not supported, so the client knows there is no UDP.
func (t *tunnel) associate(conn net.Conn) {
	defer conn.Close()
	local, _ := conn.LocalAddr().(*net.TCPAddr)
	client, ok := addrOf(conn.RemoteAddr())
	if t.udp == nil || local == nil || !ok {
		_ = reply(conn, repCommandNotSupported, nil)
		if t.udp == nil && t.udpOff != "" {
			// Once: a browser asks each time it starts.
			t.refused.Do(func() { logs.Infof("端口 %d 拒绝了 UDP 请求：%s", t.port, t.udpOff) })
		}
		return
	}
	if !t.track(conn) {
		return
	}
	defer t.untrack(conn)
	t.open.Add(1)
	defer t.open.Add(-1)
	// Admitted before it is answered: the client may send as soon as it
	// reads the relay's address.
	defer t.udp.admit(client)()
	// The relay is the port's own number, at the address the client reached.
	if err := reply(conn, repSucceeded, &net.UDPAddr{IP: local.IP, Port: t.udp.port()}); err != nil {
		return
	}
	_, _ = io.Copy(io.Discard, conn)
}

// addrOf is the IP address of a client's connection.
func addrOf(a net.Addr) (netip.Addr, bool) {
	switch a := a.(type) {
	case *net.TCPAddr:
		ip, ok := netip.AddrFromSlice(a.IP)
		return ip.Unmap(), ok
	case *net.UDPAddr:
		ip, ok := netip.AddrFromSlice(a.IP)
		return ip.Unmap(), ok
	}
	return netip.Addr{}, false
}

// SOCKS5's ways to authenticate (RFC 1928, section 3).
const (
	methodNone     = 0x00
	methodPassword = 0x02
	methodRefused  = 0xff
)

var (
	errNotSocks5 = errors.New("not SOCKS5")
	errNoMethod  = errors.New("no acceptable authentication method")
)

// handshake reads a SOCKS5 client's greeting and its request (RFC 1928),
// checking its user name and password (RFC 1929) when the port has users,
// and returns what it asks for. It leaves the request unanswered: the
// answer depends on the command, see reply.
//
// A port without users takes a client that offers a password alone, any
// password, as mihomo does: a fingerprint browser may be given credentials
// the port does not need.
func handshake(conn net.Conn, users auth.Authenticator) (target socks5.Addr, command socks5.Command, user string, err error) {
	buf := make([]byte, socks5.MaxAddrLen)
	// VER NMETHODS METHODS
	if _, err = io.ReadFull(conn, buf[:2]); err != nil {
		return
	}
	if buf[0] != socks5.Version {
		err = errNotSocks5
		return
	}
	methods := buf[:buf[1]]
	if _, err = io.ReadFull(conn, methods); err != nil {
		return
	}
	switch {
	case users != nil && slices.Contains(methods, methodPassword):
	case users == nil && slices.Contains(methods, methodNone):
	case users == nil && slices.Contains(methods, methodPassword):
		users = auth.AlwaysValid
	default:
		_, _ = conn.Write([]byte{socks5.Version, methodRefused})
		err = errNoMethod
		return
	}
	if users == nil {
		if _, err = conn.Write([]byte{socks5.Version, methodNone}); err != nil {
			return
		}
	} else {
		if _, err = conn.Write([]byte{socks5.Version, methodPassword}); err != nil {
			return
		}
		var pass string
		if user, pass, err = readCredentials(conn); err != nil {
			return
		}
		if !users.Verify(user, pass) {
			_, _ = conn.Write([]byte{1, 1})
			err = socks5.ErrAuth
			return
		}
		if _, err = conn.Write([]byte{1, 0}); err != nil {
			return
		}
	}
	// VER CMD RSV ATYP DST.ADDR DST.PORT
	if _, err = io.ReadFull(conn, buf[:3]); err != nil {
		return
	}
	command = buf[1]
	target, err = socks5.ReadAddr(conn, buf)
	return
}

// readCredentials reads the user name and password a client sends (RFC
// 1929): VER ULEN UNAME PLEN PASSWD.
func readCredentials(conn net.Conn) (user, pass string, err error) {
	head := make([]byte, 2)
	if _, err = io.ReadFull(conn, head); err != nil {
		return
	}
	field := make([]byte, 255)
	if _, err = io.ReadFull(conn, field[:head[1]]); err != nil {
		return
	}
	user = string(field[:head[1]])
	if _, err = io.ReadFull(conn, head[:1]); err != nil {
		return
	}
	if _, err = io.ReadFull(conn, field[:head[0]]); err != nil {
		return
	}
	return user, string(field[:head[0]]), nil
}

// reply answers a SOCKS5 request: rep, and the address bound for it, which
// is all zeros with a refusal.
func reply(conn net.Conn, rep byte, bound net.Addr) error {
	addr := socks5.ParseAddrToSocksAddr(bound)
	if addr == nil {
		addr = socks5.Addr{socks5.AtypIPv4, 0, 0, 0, 0, 0, 0}
	}
	_, err := conn.Write(append([]byte{socks5.Version, rep, 0}, addr...))
	return err
}
