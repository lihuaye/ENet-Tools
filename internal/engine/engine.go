// Package engine runs mappings: a local socks5 / http / mixed listener whose
// every connection goes out through one node, and whose UDP does too where
// the mapping says so.
//
// It uses mihomo's outbound adapters and its local listeners, and nothing of
// its tunnel, rules, DNS or TUN: the app opens ports and takes over no other
// traffic. SOCKS5 it answers itself (socks.go), for what mihomo's listeners
// do with UDP ASSOCIATE; a port's UDP is relayed by udp.go.
package engine

import (
	"errors"
	"net"
	"strconv"

	"enet-tools/internal/model"
)

var (
	// ErrPortInUse is a port another program (or mapping) listens on.
	ErrPortInUse = errors.New("端口已被占用")
	// ErrAuthRequired is a mapping listening beyond this computer without a
	// user name and password, which the engine refuses to open.
	ErrAuthRequired = errors.New("监听局域网时必须设置账号密码")
)

// Engine starts mappings.
type Engine interface {
	// Start opens m's port and forwards what comes in through n. via are
	// the nodes n is reached through, nearest first: n's upstream, then
	// that one's, and so on.
	Start(m model.Mapping, n model.Node, via ...model.Node) (Running, error)
}

// Running is a mapping open.
type Running interface {
	// Addr is where it listens, as host:port.
	Addr() string
	// Stop closes the port and every connection through it.
	Stop() error
	// Stats is what the port carries now and has carried since it opened.
	Stats() Stats
}

// Stats counts a port's traffic.
type Stats struct {
	// Conns is the connections open: those a client made that have not
	// ended, the ones still reaching their node among them.
	Conns int
	// Up is the bytes sent to the node since the port opened, and Down
	// those come back from it.
	Up, Down int64
}

// listenAddr is where m listens, refusing to open beyond this computer
// without credentials.
func listenAddr(m model.Mapping) (string, error) {
	host := m.Listen
	if host == "" {
		host = "127.0.0.1"
	}
	ip := net.ParseIP(host)
	if (ip == nil || !ip.IsLoopback()) && (m.Auth == nil || m.Auth.User == "" || m.Auth.Pass == "") {
		return "", ErrAuthRequired
	}
	return net.JoinHostPort(host, strconv.Itoa(m.Port)), nil
}
