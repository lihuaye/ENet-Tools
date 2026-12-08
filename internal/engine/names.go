package engine

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"sync"
	"time"

	C "github.com/metacubex/mihomo/constant"
	"golang.org/x/net/dns/dnsmessage"
)

// Host names in UDP. A connection names its destination to the node, whose
// end resolves it; mihomo's UDP takes addresses alone and would resolve a
// name on this computer, by its own DNS, where the network the browser
// profile hides from would see it. The engine asks a public resolver
// instead, over TCP through the node: the name is resolved where the
// node's traffic comes out, and nothing about it leaves this computer but
// through the node.

// nameServers are the resolvers asked, in turn. Tests point them at one of
// their own.
var nameServers = []netip.AddrPort{
	netip.MustParseAddrPort("1.1.1.1:53"),
	netip.MustParseAddrPort("8.8.8.8:53"),
}

// nameLife is how long an answer is kept: a browser's sockets ask for the
// same few hosts, each a round trip through the node.
const nameLife = 5 * time.Minute

var (
	// errNoAddress is a host with no address, or one that does not exist.
	errNoAddress = errors.New("域名没有可用的地址")
	errNameReply = errors.New("解析服务器的回应无效")
)

// names keeps what the node's end answered for each host, for nameLife.
type names struct {
	mu sync.Mutex
	m  map[string]named
}

type named struct {
	ip    netip.Addr
	until time.Time
}

func (n *names) get(host string) (netip.Addr, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	e, ok := n.m[host]
	if !ok || time.Now().After(e.until) {
		delete(n.m, host)
		return netip.Addr{}, false
	}
	return e.ip, true
}

func (n *names) put(host string, ip netip.Addr) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.m == nil {
		n.m = map[string]named{}
	}
	n.m[host] = named{ip, time.Now().Add(nameLife)}
}

// lookup is host's address as the node's end resolves it, kept for the
// port's next packets to the same host.
func (t *tunnel) lookup(ctx context.Context, host string) (netip.Addr, error) {
	if ip, ok := t.names.get(host); ok {
		return ip, nil
	}
	ip, err := lookup(ctx, t.proxy, host)
	if err != nil {
		return netip.Addr{}, err
	}
	t.names.put(host, ip)
	return ip, nil
}

// lookup asks the name servers for host through proxy: its IPv4 address,
// or its IPv6 one when it has no other. A server that cannot be asked
// gives way to the next; one that answers that there is no such host, or
// no address for it, is believed.
func lookup(ctx context.Context, proxy C.Proxy, host string) (netip.Addr, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Unmap(), nil
	}
	var last error
	for _, server := range nameServers {
		for _, typ := range []dnsmessage.Type{dnsmessage.TypeA, dnsmessage.TypeAAAA} {
			ip, err := ask(ctx, proxy, server, host, typ)
			if err == nil {
				return ip, nil
			}
			last = err
			if !errors.Is(err, errNoAddress) {
				break
			}
		}
		if errors.Is(last, errNoAddress) || ctx.Err() != nil {
			break
		}
	}
	return netip.Addr{}, last
}

// ask sends one DNS question to server over TCP through proxy (RFC 1035,
// section 4.2.2: each message after its length in two bytes) and returns
// the first address answered.
func ask(ctx context.Context, proxy C.Proxy, server netip.AddrPort, host string, typ dnsmessage.Type) (netip.Addr, error) {
	name, err := dnsmessage.NewName(host + ".")
	if err != nil {
		return netip.Addr{}, fmt.Errorf("%w：%s", errNoAddress, err)
	}
	var id [2]byte
	_, _ = rand.Read(id[:])
	question := dnsmessage.Message{
		Header:    dnsmessage.Header{ID: binary.BigEndian.Uint16(id[:]), RecursionDesired: true},
		Questions: []dnsmessage.Question{{Name: name, Type: typ, Class: dnsmessage.ClassINET}},
	}
	// Packed after two bytes left for its length.
	packet, err := question.AppendPack(make([]byte, 2, 514))
	if err != nil {
		return netip.Addr{}, fmt.Errorf("%w：%s", errNoAddress, err)
	}
	binary.BigEndian.PutUint16(packet, uint16(len(packet)-2))

	conn, err := proxy.DialContext(ctx, &C.Metadata{NetWork: C.TCP, DstIP: server.Addr(), DstPort: server.Port()})
	if err != nil {
		return netip.Addr{}, err
	}
	defer conn.Close()
	// The dial's context does not bound what is read from the connection.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if _, err := conn.Write(packet); err != nil {
		return netip.Addr{}, err
	}
	var size [2]byte
	if _, err := io.ReadFull(conn, size[:]); err != nil {
		return netip.Addr{}, err
	}
	answer := make([]byte, binary.BigEndian.Uint16(size[:]))
	if _, err := io.ReadFull(conn, answer); err != nil {
		return netip.Addr{}, err
	}
	var m dnsmessage.Message
	if err := m.Unpack(answer); err != nil || m.ID != question.ID || !m.Response {
		return netip.Addr{}, errNameReply
	}
	switch m.RCode {
	case dnsmessage.RCodeSuccess:
	case dnsmessage.RCodeNameError:
		return netip.Addr{}, errNoAddress
	default:
		return netip.Addr{}, fmt.Errorf("%w（%s）", errNameReply, m.RCode)
	}
	for _, a := range m.Answers {
		switch r := a.Body.(type) {
		case *dnsmessage.AResource:
			if typ == dnsmessage.TypeA {
				return netip.AddrFrom4(r.A), nil
			}
		case *dnsmessage.AAAAResource:
			if typ == dnsmessage.TypeAAAA {
				return netip.AddrFrom16(r.AAAA), nil
			}
		}
	}
	return netip.Addr{}, errNoAddress
}
