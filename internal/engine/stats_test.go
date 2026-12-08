package engine_test

import (
	"bytes"
	"io"
	"net"
	"testing"
	"time"

	"enet-tools/internal/engine"
	"enet-tools/internal/model"
)

// answeringHost is a destination that, sent ask, answers with answer and
// keeps the connection until its visitor ends it.
func answeringHost(t *testing.T, ask, answer []byte) (addr string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				if _, err := io.ReadFull(c, make([]byte, len(ask))); err != nil {
					return
				}
				_, _ = c.Write(answer)
				_, _ = io.Copy(io.Discard, c)
			}()
		}
	}()
	return ln.Addr().String()
}

// settle waits, not long, for the port's count of connections to be want:
// a connection is counted out a moment after its client has seen it end.
func settle(t *testing.T, r engine.Running, want int) {
	t.Helper()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	late := time.After(5 * time.Second)
	for r.Stats().Conns != want {
		select {
		case <-tick.C:
		case <-late:
			t.Fatalf("%d connections counted; want %d", r.Stats().Conns, want)
		}
	}
}

// A port counts what passes through it while it passes, for every
// protocol: the connections open, the bytes sent to the node and the bytes
// come back, a connection's own and no framing of the protocol's. A
// connection that ends is counted out, and what it carried stays counted.
func TestStats(t *testing.T) {
	ask, answer := []byte("hello"), bytes.Repeat([]byte("x"), 100_000)
	host := answeringHost(t, ask, answer)
	site, _ := website(t)
	e := engine.NewMihomo()
	for name, far := range startNodes(t, site) {
		t.Run(name, func(t *testing.T) {
			r := start(t, e, model.Mapping{Type: model.HTTP}, far.node)
			if got := r.Stats(); got != (engine.Stats{}) {
				t.Fatalf("a port just opened counts %+v", got)
			}
			c := connect(t, r.Addr(), host)
			defer c.Close()
			if _, err := c.Write(ask); err != nil {
				t.Fatal(err)
			}
			if _, err := io.ReadFull(c, make([]byte, len(answer))); err != nil {
				t.Fatal(err)
			}
			want := engine.Stats{Conns: 1, Up: int64(len(ask)), Down: int64(len(answer))}
			if got := r.Stats(); got != want {
				t.Errorf("with the answer read: %+v; want %+v", got, want)
			}
			c.Close()
			settle(t, r, 0)
			want.Conns = 0
			if got := r.Stats(); got != want {
				t.Errorf("with the connection over: %+v; want %+v", got, want)
			}
		})
	}
}
