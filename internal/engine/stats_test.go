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

// settle waits, not long, for the port to have counted want, and fails
// unless it has counted just that. A byte is counted a moment after it is
// passed on, and a connection counted out a moment after its client has
// seen it end: a client that has read an answer may look before the
// answer's last bytes are counted, as it did on a Windows runner, where
// this test read 99559 of 100000.
func settle(t *testing.T, r engine.Running, want engine.Stats) {
	t.Helper()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	late := time.After(5 * time.Second)
	for {
		got := r.Stats()
		if got.Conns == want.Conns && got.Up >= want.Up && got.Down >= want.Down {
			if got != want {
				t.Errorf("the port counts %+v; want %+v", got, want)
			}
			return
		}
		select {
		case <-tick.C:
		case <-late:
			t.Fatalf("the port counts %+v; want %+v", got, want)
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
			settle(t, r, want)
			c.Close()
			want.Conns = 0
			settle(t, r, want)
		})
	}
}
