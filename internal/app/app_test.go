package app

import (
	"context"
	"errors"
	"fmt"
	"image/png"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"enet-tools/internal/engine"
	"enet-tools/internal/importer"
	"enet-tools/internal/model"
	"enet-tools/internal/probe"
)

// swap sets *p to v and returns what puts it back, for a defer.
func swap[T any](p *T, v T) func() {
	old := *p
	*p = v
	return func() { *p = old }
}

// fakeEngine opens nothing: it records which ports are open, and on what.
type fakeEngine struct {
	open map[int]model.Node
	via  map[int][]model.Node  // what each open port's node is reached through
	as   map[int]model.Mapping // the mapping each open port was opened as
	fail map[int]error         // ports that will not open, and why
	// carried is what each open port says it has carried, set by a test.
	carried map[int]engine.Stats
}

type fakeRunning struct {
	e    *fakeEngine
	port int
}

func (r fakeRunning) Addr() string        { return fmt.Sprintf("127.0.0.1:%d", r.port) }
func (r fakeRunning) Stop() error         { delete(r.e.open, r.port); return nil }
func (r fakeRunning) Stats() engine.Stats { return r.e.carried[r.port] }

func (e *fakeEngine) start(m model.Mapping, n model.Node, via ...model.Node) (engine.Running, error) {
	if err := e.fail[m.Port]; err != nil {
		return nil, err
	}
	if _, ok := e.open[m.Port]; ok {
		return nil, engine.ErrPortInUse
	}
	e.open[m.Port] = n
	e.via[m.Port] = via
	e.as[m.Port] = m
	return fakeRunning{e, m.Port}, nil
}

// fakes swaps the engine and the port probe (busy are the ports other
// programs hold) and returns the engine, and what puts them back.
func fakes(busy ...int) (*fakeEngine, func()) {
	e := &fakeEngine{open: map[int]model.Node{}, via: map[int][]model.Node{}, as: map[int]model.Mapping{}, fail: map[int]error{}, carried: map[int]engine.Stats{}}
	undoStart := swap(&startPort, e.start)
	undoProbe := swap(&probePort, func(port int) error {
		if slices.Contains(busy, port) {
			return errors.New("被系统中其他程序占用")
		}
		return nil
	})
	undoHost := swap(&hostFor, func(string) string { return loopback })
	undoLook := swap(&setAppearance, func(string) {})
	// Nothing reaches the internet: a node answers in 42 ms, a port comes
	// out in Japan.
	undoDelay := swap(&measureDelay, func(context.Context, model.Node, []model.Node, string) (time.Duration, error) {
		return 42 * time.Millisecond, nil
	})
	undoExit := swap(&lookupExit, func(context.Context, string) (probe.Exit, error) {
		return probe.Exit{IP: "203.0.113.1", Country: "JP"}, nil
	})
	// A node's UDP comes out where its port does.
	undoUDP := swap(&measureUDP, func(context.Context, model.Node, []model.Node) (netip.Addr, error) {
		return netip.MustParseAddr("203.0.113.1"), nil
	})
	// Work done off the main thread runs at once, so that its result is
	// posted before the next frame.
	undoBackground := swap(&background, func(work func()) { work() })
	// No system dialog opens, and the clipboard holds no picture.
	undoOpen := swap(&openPictures, func() ([]string, error) { return nil, nil })
	undoClip := swap(&clipboardPicture, func() []byte { return nil })
	// The system is not asked to start the app at login: a variable holds
	// what it would.
	atLogin := false
	undoLogin := swap(&openAtLogin, func() bool { return atLogin })
	undoSetLogin := swap(&setOpenAtLogin, func(on bool) error { atLogin = on; return nil })
	return e, func() {
		undoStart()
		undoProbe()
		undoHost()
		undoLook()
		undoDelay()
		undoExit()
		undoUDP()
		undoBackground()
		undoOpen()
		undoClip()
		undoLogin()
		undoSetLogin()
	}
}

// nodesOf reads share links as a subscription (or the user, for
// model.SourceManual) would add them.
func nodesOf(t *testing.T, source string, links ...string) []model.Node {
	t.Helper()
	text := ""
	for _, l := range links {
		text += l + "\n"
	}
	nodes, errs := importer.Parse([]byte(text), source)
	if len(errs) > 0 {
		t.Fatalf("parse: %v", errs)
	}
	return importer.Refresh(nil, nodes).Nodes
}

func link(name, host string) string {
	return fmt.Sprintf("trojan://pass@%s:443?sni=%s#%s", host, host, name)
}

// tester shows a's window at the default size.
func tester(a *app) *ui.Tester {
	tt := ui.NewTester(a.view, 1180, 740)
	tt.Frame()
	return tt
}

// frame saves what tt shows as name.png in ENET_FRAMES, to look at; it
// does nothing without it.
func frame(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("ENET_FRAMES")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

// clickBelow clicks the element labeled label on a page longer than the
// window, scrolling the page down to it: the settings page has more rows
// than fit.
func clickBelow(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	err := tt.Click(label)
	for range 20 {
		if err == nil {
			return
		}
		tt.Scroll(ui.Point{X: 700, Y: 400}, 0, 120)
		err = tt.Click(label)
	}
	t.Fatal(err)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Every page builds in both appearances; every signal it reads it reads in
// a binding, so what it shows follows the state, and it writes none while
// it is made (opening the ports did, once).
func TestPagesBuild(t *testing.T) {
	for _, dark := range []bool{false, true} {
		_, undo := fakes()
		a := newApp()
		a.subs.Set([]model.Subscription{{ID: "s1", Name: "机场 A", URL: "https://a.example.com/sub"}})
		a.nodes.Set(nodesOf(t, "s1", link("🇯🇵 东京 01", "jp1.example.com"), link("🇺🇸 洛杉矶 01", "us1.example.com")))
		a.maps.Set([]model.Mapping{{Port: 20001, Type: model.Mixed, NodeID: a.nodes.Peek()[0].ID, Listen: loopback, Enabled: true},
			{Port: 20002, Type: model.HTTP, NodeID: "gone", Listen: loopback, Enabled: true}})
		tt := ui.NewTesterWith(a.view, 1180, 740, ui.TesterOptions{Dark: dark})
		for _, page := range []string{"all", "s1", "mapped", "manual", "ports", "logs", "settings"} {
			a.page.Set(page)
			tt.Frame()
			frame(t, tt, fmt.Sprintf("page-%s-dark-%v", page, dark))
		}
		if u := tt.Untracked(); len(u) > 0 {
			t.Errorf("dark %v: signals read outside any binding at %v", dark, u)
		}
		if w := tt.OwnedWrites(); len(w) > 0 {
			t.Errorf("dark %v: signals written where views only read, at %v", dark, w)
		}
		tt.Close()
		undo()
	}
}

// Folding a sidebar section moves what is below it up smoothly, as its
// items shrink away, and opening it moves it back; under reduced motion
// it moves at once.
func TestSidebarSectionFolds(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		_, undo := fakes()
		a := newApp()
		a.subs.Set([]model.Subscription{{ID: "s1", Name: "机场 A", URL: "https://a.example.com/sub"}})
		tt := tester(a)
		tt.SetReduceMotion(reduced)
		y := func() float32 {
			r, ok := tt.Find("代理")
			if !ok {
				t.Fatal("no 代理 section")
			}
			return r.Y
		}
		open := y()
		must(t, tt.Click("节点"))
		tt.Advance(60 * time.Millisecond)
		mid := y()
		tt.Advance(time.Second)
		shut := y()
		if a.open[0].Peek() || shut >= open-60 {
			t.Fatalf("reduced %v: not folded: open %v, shut %v", reduced, open, shut)
		}
		if moving := mid > shut+1 && mid < open-1; moving == reduced {
			t.Errorf("reduced %v: 60 ms in, 代理 at %v (open %v, shut %v)", reduced, mid, open, shut)
		}
		must(t, tt.Click("节点"))
		tt.Advance(time.Second)
		if got := y(); got != open {
			t.Errorf("reduced %v: opened again, 代理 at %v, was %v", reduced, got, open)
		}
		tt.Close()
		undo()
	}
}
