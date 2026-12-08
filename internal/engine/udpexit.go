package engine

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"time"

	C "github.com/metacubex/mihomo/constant"

	"enet-tools/internal/model"
)

// Whether a node carries UDP, tried the way a browser's WebRTC tries it:
// a STUN request through the node, whose answer says the address the
// packet came out of.

var (
	// ErrNoUDP is a node that carries no UDP: its protocol has none, or
	// its 「允许 UDP」 is off.
	ErrNoUDP = errors.New("节点不支持 UDP")
	// ErrNoUDPAnswer is a node that took a packet and returned no answer:
	// its UDP leads nowhere.
	ErrNoUDPAnswer = errors.New("UDP 没有回应")
)

// stunWait is how long each STUN request waits for its answer. UDP loses
// packets, so a request that gets none is sent once more.
var stunWait = 1500 * time.Millisecond

// UDPExit is the address n's UDP comes out of, as the STUN server at stun
// (host:port) sees it: n does carry UDP, from there. The server's name is
// resolved by the node's end, and the request goes from it; nothing goes
// direct. ErrNoUDP is a node that carries none by its own settings, found
// without asking anything; ErrNoUDPAnswer one whose UDP gets no answer.
func (*Mihomo) UDPExit(ctx context.Context, n model.Node, via []model.Node, stun string) (netip.Addr, error) {
	proxy, chain, err := chainOf(n, via)
	if err != nil {
		return netip.Addr{}, err
	}
	defer func() {
		for _, p := range chain {
			_ = p.Close()
		}
	}()
	if !proxy.SupportUDP() {
		return netip.Addr{}, ErrNoUDP
	}
	host, portText, err := net.SplitHostPort(stun)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("STUN 服务器地址无效：%w", err)
	}
	port, err := strconv.ParseUint(portText, 10, 16)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("STUN 服务器地址无效：%w", err)
	}
	ip, err := lookup(ctx, proxy, host)
	if err != nil {
		if ctx.Err() != nil {
			return netip.Addr{}, ErrTimeout
		}
		return netip.Addr{}, fmt.Errorf("经节点解析 %s 失败：%w", host, err)
	}
	server := netip.AddrPortFrom(ip, uint16(port))
	pc, err := proxy.ListenPacketContext(ctx, &C.Metadata{NetWork: C.UDP, DstIP: server.Addr(), DstPort: server.Port()})
	if err != nil {
		if ctx.Err() != nil {
			return netip.Addr{}, ErrTimeout
		}
		return netip.Addr{}, fmt.Errorf("UDP 检测失败：%w", err)
	}
	defer pc.Close()
	// A context that ends closes the connection, which ends a read on it.
	stop := context.AfterFunc(ctx, func() { _ = pc.Close() })
	defer stop()
	exit, err := stunAsk(pc, net.UDPAddrFromAddrPort(server))
	if err != nil && ctx.Err() != nil {
		return netip.Addr{}, ErrTimeout
	}
	return exit, err
}

// STUN's message types, attributes and magic cookie (RFC 8489).
const (
	stunBindingRequest      = 0x0001
	stunBindingSuccess      = 0x0101
	stunMappedAddress       = 0x0001
	stunXorMapped           = 0x0020
	stunCookie              = 0x2112A442
	stunHeader              = 20
	stunFamilyIPv4     byte = 0x01
	stunFamilyIPv6     byte = 0x02
)

// stunAsk sends a Binding request to server over pc and returns the
// address the answer says it came from, sending once more when no answer
// comes in stunWait.
func stunAsk(pc net.PacketConn, server net.Addr) (netip.Addr, error) {
	request := make([]byte, stunHeader)
	binary.BigEndian.PutUint16(request[0:], stunBindingRequest)
	binary.BigEndian.PutUint32(request[4:], stunCookie)
	_, _ = rand.Read(request[8:])
	buf := make([]byte, 1500)
	for range 2 {
		if _, err := pc.WriteTo(request, server); err != nil {
			return netip.Addr{}, fmt.Errorf("UDP 检测失败：%w", err)
		}
		_ = pc.SetReadDeadline(time.Now().Add(stunWait))
		for {
			n, _, err := pc.ReadFrom(buf)
			if err != nil {
				var ne net.Error
				if errors.As(err, &ne) && ne.Timeout() {
					break // no answer to this request: the next
				}
				// The connection closed: the context ended, or the node's
				// side did.
				return netip.Addr{}, fmt.Errorf("%w：%s", ErrNoUDPAnswer, err)
			}
			// Anything else on the way is not the answer.
			if ip, ok := stunMapped(buf[:n], request[8:]); ok {
				return ip, nil
			}
		}
	}
	return netip.Addr{}, ErrNoUDPAnswer
}

// stunMapped reads the address a Binding success response to the request
// with id says the request came from: XOR-MAPPED-ADDRESS, or the
// MAPPED-ADDRESS of servers older than it.
func stunMapped(b, id []byte) (netip.Addr, bool) {
	if len(b) < stunHeader || binary.BigEndian.Uint16(b) != stunBindingSuccess ||
		binary.BigEndian.Uint32(b[4:]) != stunCookie || !bytes.Equal(b[8:stunHeader], id) {
		return netip.Addr{}, false
	}
	attrs := b[stunHeader:]
	if size := int(binary.BigEndian.Uint16(b[2:])); size <= len(attrs) {
		attrs = attrs[:size]
	}
	var plain netip.Addr
	for len(attrs) >= 4 {
		typ, size := binary.BigEndian.Uint16(attrs), int(binary.BigEndian.Uint16(attrs[2:]))
		if size > len(attrs)-4 {
			break
		}
		value := attrs[4 : 4+size]
		// Each attribute is padded to four bytes.
		attrs = attrs[min(len(attrs), 4+(size+3)&^3):]
		if typ != stunXorMapped && typ != stunMappedAddress || len(value) < 8 {
			continue
		}
		var raw []byte
		switch {
		case value[1] == stunFamilyIPv4:
			raw = bytes.Clone(value[4:8])
		case value[1] == stunFamilyIPv6 && len(value) >= 20:
			raw = bytes.Clone(value[4:20])
		default:
			continue
		}
		if typ == stunXorMapped {
			// Against the cookie, then the transaction's ID.
			for i := range raw {
				raw[i] ^= b[4+i]
			}
		}
		ip, _ := netip.AddrFromSlice(raw)
		if typ == stunXorMapped {
			return ip.Unmap(), true
		}
		plain = ip.Unmap()
	}
	return plain, plain.IsValid()
}
