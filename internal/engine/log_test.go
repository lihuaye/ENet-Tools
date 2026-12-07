package engine_test

import (
	"fmt"
	"maps"
	"net"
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
