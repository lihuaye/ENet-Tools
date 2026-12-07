package engine_test

import (
	"bufio"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	mlog "github.com/metacubex/mihomo/log"

	"enet-tools/internal/engine"
	"enet-tools/internal/logs"
	"enet-tools/internal/model"
)

// mark is where the app's log is now: since tells what came after.
func mark() uint64 {
	es := logs.Default().Entries()
	if len(es) == 0 {
		return 0
	}
	return es[len(es)-1].Seq
}

// since finds the entry recorded after from, at level, that holds every
// one of parts.
func since(from uint64, level logs.Level, parts ...string) (logs.Entry, bool) {
next:
	for _, e := range logs.Default().Entries() {
		if e.Seq <= from || e.Level != level {
			continue
		}
		for _, p := range parts {
			if !strings.Contains(e.Text, p) {
				continue next
			}
		}
		return e, true
	}
	return logs.Entry{}, false
}

func texts(from uint64) (out []string) {
	for _, e := range logs.Default().Entries() {
		if e.Seq > from {
			out = append(out, e.Level.String()+": "+e.Text)
		}
	}
	return out
}

// A connection through a port is recorded as it is made, at info: the port
// it came in by, where it goes, and the nodes it goes through, the
// upstream first. One whose node cannot be reached is recorded as a
// warning, with why. Before this the engine dropped a failed dial without
// a word, and a browser that would not load had nothing to show for it.
func TestRecordsConnections(t *testing.T) {
	addr, page := website(t)
	_, sitePort, _ := net.SplitHostPort(addr)
	nodes := startNodes(t, addr)
	e := engine.NewMihomo()
	from := mark()

	last, first := nodes["trojan"].node, nodes["ss"].node
	last.Name, first.Name = "住宅 01", "东京 01"
	r, err := e.Start(model.Mapping{Type: model.Mixed, Listen: "127.0.0.1"}, last, first)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	if _, err := via("socks5://"+r.Addr(), page); err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(r.Addr())
	want := fmt.Sprintf("(端口 %s) --> %s:%s using 东京 01 → 住宅 01", port, target, sitePort)
	if _, ok := since(from, logs.Info, "[TCP] 127.0.0.1:", want); !ok {
		t.Errorf("no info entry with %q in %q", want, texts(from))
	}

	dead := nodes["ss"].node
	dead.Name = "已下线"
	dead.Config = maps.Clone(dead.Config)
	dead.Config["port"] = 1 // nothing listens there
	bad := start(t, e, model.Mapping{Type: model.Mixed}, dead)
	from = mark()
	if _, err := via("socks5://"+bad.Addr(), page); err == nil {
		t.Fatal("a request got through a node with nothing behind it")
	}
	_, port, _ = net.SplitHostPort(bad.Addr())
	want = fmt.Sprintf("(端口 %s) --> %s:%s error: ", port, target, sitePort)
	if _, ok := since(from, logs.Warning, "[TCP] dial 已下线 127.0.0.1:", want); !ok {
		t.Errorf("no warning with %q in %q", want, texts(from))
	}
	if e, ok := since(from, logs.Info, "[TCP]"); ok {
		t.Errorf("a connection that failed is recorded as made: %q", e.Text)
	}
}

// What mihomo itself says goes to the app's log, at the level it said it:
// its own printing, to a stdout nobody reads, is off.
func TestPassesOnMihomoLog(t *testing.T) {
	engine.NewMihomo()
	if mlog.Level() != mlog.SILENT {
		t.Errorf("mihomo still prints at %s", mlog.Level())
	}
	l := logs.Default()
	defer l.SetLevel(l.Level())
	l.SetLevel(logs.Debug)

	came := make(chan struct{}, 16)
	defer l.OnChange(func() {
		select {
		case came <- struct{}{}:
		default:
		}
	})()
	from := mark()
	mlog.Debugln("said at %s", "debug")
	mlog.Errorln("said at %s", "error")
	// They come by a goroutine of the engine's: wait for both, not long.
	for {
		_, d := since(from, logs.Debug, "said at debug")
		_, e := since(from, logs.Error, "said at error")
		if d && e {
			return
		}
		select {
		case <-came:
		case <-time.After(5 * time.Second):
			t.Fatalf("mihomo's lines did not come: %q", texts(from))
		}
	}
}

// waitLogged waits, not long, for an entry recorded after from, at level,
// that holds part: what a connection's end records comes after the client
// has seen it end.
func waitLogged(t *testing.T, from uint64, level logs.Level, part string) {
	t.Helper()
	came := make(chan struct{}, 64)
	defer logs.Default().OnChange(func() {
		select {
		case came <- struct{}{}:
		default:
		}
	})()
	for {
		if _, ok := since(from, level, part); ok {
			return
		}
		select {
		case <-came:
		case <-time.After(5 * time.Second):
			t.Fatalf("no %s entry with %q in %q", level, part, texts(from))
		}
	}
}

// quietHost is a destination that takes connections and never answers. It
// tells, on heard, each time something reaches it on one, and on ended
// each time one is over.
func quietHost(t *testing.T) (addr string, heard, ended <-chan struct{}) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got, over := make(chan struct{}, 16), make(chan struct{}, 16)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				if n, _ := c.Read(make([]byte, 64)); n > 0 {
					got <- struct{}{}
					_, _ = io.Copy(io.Discard, c)
				}
				over <- struct{}{}
			}()
		}
	}()
	return ln.Addr().String(), got, over
}

// rudeHost is a destination that takes a connection, waits for what it is
// sent, and hangs up without a word: a site that would not answer, as its
// visitor sees it once the request got there.
func rudeHost(t *testing.T) (addr string) {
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
				_, _ = c.Read(make([]byte, 4096))
				c.Close()
			}()
		}
	}()
	return ln.Addr().String()
}

// await waits, not long, for what ch tells.
func await(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: not in 5 s", what)
	}
}

// connect opens a connection to dest through an HTTP proxy's CONNECT, as a
// browser does for HTTPS, and returns it once the proxy has agreed.
func connect(t *testing.T, proxyAddr, dest string) net.Conn {
	t.Helper()
	c, err := net.DialTimeout("tcp", proxyAddr, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprintf(c, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", dest, dest)
	resp, err := http.ReadResponse(bufio.NewReader(c), &http.Request{Method: http.MethodConnect})
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("CONNECT %s: %v, %v", dest, resp, err)
	}
	return c
}

// A connection that ends with nothing come back for what the client sent
// is recorded. Tried on a real port, a request for a host that does not
// exist left only "… using 节点" in the log, as a page that loads does:
// the node was reached, so no dial failed, and what failed behind it went
// unsaid. The node's side ending it is a warning; the client giving up on
// a destination that never answers is info; a connection the client sent
// nothing on, as browsers open ahead of need, is not recorded, nor is one
// that got an answer.
//
// An unused connection the node closed was recorded at first, on AnyTLS:
// its streams say their far end closed with an error, which read as the
// node failing.
//
// The destination that will not answer hangs up after it is sent
// something, not before. This test asked for a port nothing listens on,
// and failed on a Linux runner: AnyTLS names the destination as its stream
// opens, so the far end could refuse and close before the client had sent
// its request, and a connection the client sent nothing on is rightly not
// recorded.
func TestRecordsConnectionsWithNoAnswer(t *testing.T) {
	addr, page := website(t)
	nodes := startNodes(t, addr)
	e := engine.NewMihomo()
	quiet, heard, ended := quietHost(t)
	rude := rudeHost(t)
	// ss sends on at once; vless shakes hands on its first write, which the
	// engine makes for it with what the client sent first.
	for _, proto := range []string{"ss", "vless", "anytls"} {
		t.Run(proto, func(t *testing.T) {
			n := nodes[proto].node
			n.Name = "东京 01"
			r := start(t, e, model.Mapping{Type: model.Mixed}, n)
			_, port, _ := net.SplitHostPort(r.Addr())
			noAnswer := func(from uint64) (n int) {
				for _, line := range texts(from) {
					if strings.Contains(line, "远端") {
						n++
					}
				}
				return n
			}

			// The request gets there and is hung up on: the node's side
			// closes with nothing come back.
			from := mark()
			if _, err := via("socks5://"+r.Addr(), "http://"+rude+"/"); err == nil {
				t.Fatal("a request that was hung up on got an answer")
			}
			waitLogged(t, from, logs.Warning, fmt.Sprintf("(端口 %s) --> %s using 东京 01：远端未返回数据就断开（", port, rude))

			// Opened to where nothing listens and left unused, for the
			// node's side to close.
			start := mark()
			unused := connect(t, r.Addr(), "127.0.0.1:2")

			// Opened, nothing sent, closed; then opened, a hello sent that
			// is never answered, closed.
			from = mark()
			connect(t, r.Addr(), quiet).Close()
			await(t, ended, "the unused connection ending at its far end")
			c := connect(t, r.Addr(), quiet)
			fmt.Fprint(c, "hello")
			// Closed once the hello got there, as a browser that waited
			// for its answer gives up.
			await(t, heard, "the hello reaching its far end")
			c.Close()
			await(t, ended, "the connection ending at its far end")
			waitLogged(t, from, logs.Info, fmt.Sprintf("(端口 %s) --> %s using 东京 01：未等到远端返回数据，客户端已断开（", port, quiet))
			if got := noAnswer(from); got != 1 {
				t.Errorf("%d entries for two connections, one of them unused: %q", got, texts(from))
			}

			// One that is answered says nothing of the kind, nor does the
			// one left unused, over before the next is recorded.
			from = mark()
			unused.Close()
			if _, err := via("socks5://"+r.Addr(), page); err != nil {
				t.Fatal(err)
			}
			if _, err := via("socks5://"+r.Addr(), "http://"+rude+"/"); err == nil {
				t.Fatal("a request that was hung up on got an answer")
			}
			waitLogged(t, from, logs.Warning, "--> "+rude+" using")
			if got := noAnswer(from); got != 1 {
				t.Errorf("%d entries, for one connection answered, one not and one unused: %q", got, texts(from))
			}
			if e, ok := since(start, logs.Warning, "--> 127.0.0.1:2 using"); ok {
				t.Errorf("the unused connection the node closed is recorded: %q", e.Text)
			}
		})
	}
}
