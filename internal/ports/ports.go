// Package ports gives out local ports for mappings and checks a port the
// user picks: in range, not another mapping's, not held by another program.
//
// A port belongs to its mapping for as long as the mapping lives (stopped
// or not), since a fingerprint browser's profile holds it: callers pass the
// ports of every mapping as taken.
package ports

import (
	"errors"
	"fmt"
	"net"
	"strconv"
)

// The ports a user may pick: none of the well-known ones below 1024, which
// need privileges.
const (
	Min = 1024
	Max = 65535
)

var (
	// ErrOutOfRange is a port outside Min–Max.
	ErrOutOfRange = fmt.Errorf("端口需在 %d–%d 之间", Min, Max)
	// ErrBusy is a port another program listens on.
	ErrBusy = errors.New("被系统中其他程序占用")
	// ErrNoFree is a range with no free port left.
	ErrNoFree = errors.New("范围内没有空闲端口")
)

// TakenError is a port another mapping has.
type TakenError struct {
	Port int
	By   string // what the mapping forwards to, for the message
}

func (e *TakenError) Error() string { return fmt.Sprintf("已被映射「%s」使用", e.By) }

// Taken is the ports mappings hold, each with what it forwards to.
type Taken map[int]string

// Checker checks and gives out ports.
type Checker struct {
	// From and To bound the ports Next gives out.
	From, To int
	// Probe reports whether another program holds port. The default tries
	// to listen on it.
	Probe func(port int) error
}

// New returns a Checker giving out ports from from to to.
func New(from, to int) *Checker {
	return &Checker{From: from, To: to, Probe: Listening}
}

// Check reports why port cannot be a mapping's, or nil when it can. A
// mapping changing its own port passes that port as own, which counts as
// free.
func (c *Checker) Check(port int, taken Taken, own int) error {
	if port < Min || port > Max {
		return ErrOutOfRange
	}
	if by, ok := taken[port]; ok && port != own {
		return &TakenError{Port: port, By: by}
	}
	if port == own {
		return nil // ours already: it may be listening, on us
	}
	return c.probe(port)
}

// Next is the first port from from that Check passes, within the Checker's
// range, beside those in taken.
func (c *Checker) Next(from int, taken Taken) (int, error) {
	for p := max(from, c.From, Min); p <= min(c.To, Max); p++ {
		if _, ok := taken[p]; ok {
			continue
		}
		if c.probe(p) == nil {
			return p, nil
		}
	}
	return 0, ErrNoFree
}

func (c *Checker) probe(port int) error {
	if c.Probe == nil {
		return Listening(port)
	}
	return c.Probe(port)
}

// Listening reports ErrBusy when another program holds port. It tries both
// the loopback and every address: on macOS a program on 127.0.0.1:N leaves
// 0.0.0.0:N free to bind, so one try alone misses it.
func Listening(port int) error {
	for _, host := range []string{"127.0.0.1", "0.0.0.0"} {
		ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			return ErrBusy
		}
		_ = ln.Close()
	}
	return nil
}
