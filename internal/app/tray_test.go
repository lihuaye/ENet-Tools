package app

import (
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"enet-tools/internal/engine"
	"enet-tools/internal/model"
)

// pick finds an item of the tray's menu by the labels on the way to it.
func pick(t *testing.T, items []*mygo.MenuItem, path ...string) *mygo.MenuItem {
	t.Helper()
	var found *mygo.MenuItem
	for _, label := range path {
		found = nil
		for _, it := range items {
			if it.Label == label {
				found = it
				break
			}
		}
		if found == nil {
			t.Fatalf("no %q in the tray's menu on the way to %q", label, path)
		}
		items = found.Submenu
	}
	return found
}

// chooseTray chooses an item of the tray's menu, as a click on it does, and
// lets the window do what it asked for.
func chooseTray(t *testing.T, tt *ui.Tester, a *app, path ...string) {
	t.Helper()
	it := pick(t, a.trayItems, path...)
	if it.Disabled || it.Click == nil {
		t.Fatalf("%q cannot be chosen", path)
	}
	it.Click(it, nil)
	tt.Frame()
}

// walk calls see for every item of a menu and of the menus under it.
func walk(items []*mygo.MenuItem, see func(*mygo.MenuItem)) {
	for _, it := range items {
		see(it)
		walk(it.Submenu, see)
	}
}

// A port's rates are what it carried between two readings over the time
// between them. A port read for the first time has its connections and no
// rate yet, an idle one is left out, and one opened again, whose counts
// start over, is not taken to have carried less than nothing.
func TestSampleRates(t *testing.T) {
	e, undo := fakes()
	defer undo()
	a := newApp()
	a.running[20001] = runningPort{r: fakeRunning{e, 20001}}
	a.running[20002] = runningPort{r: fakeRunning{e, 20002}}
	at := time.Unix(1_000_000, 0)
	check := func(when string, want map[int]activity) {
		t.Helper()
		if got := a.activity.Peek(); !maps.Equal(got, want) {
			t.Errorf("%s: %+v; want %+v", when, got, want)
		}
	}

	e.carried[20001] = engine.Stats{Conns: 2, Up: 1000, Down: 5000}
	a.sample(at)
	check("first reading", map[int]activity{20001: {conns: 2}})

	e.carried[20001] = engine.Stats{Conns: 3, Up: 3000, Down: 5000 + 4096}
	a.sample(at.Add(2 * time.Second))
	check("two seconds on", map[int]activity{20001: {conns: 3, up: 1000, down: 2048}})

	e.carried[20001] = engine.Stats{Conns: 1, Up: 500}
	a.sample(at.Add(3 * time.Second))
	check("opened again", map[int]activity{20001: {conns: 1, up: 500}})

	e.carried[20001] = engine.Stats{Up: 500}
	a.sample(at.Add(4 * time.Second))
	check("gone quiet", map[int]activity{})
}

// What a port carries shows a second after it carries it, on the ports
// page and in the tray's menu, under the port and added up over them all;
// a port with nothing through it says so on the page and nothing in the menu.
func TestTrafficShows(t *testing.T) {
	e, undo := fakes()
	defer undo()
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com"), link("洛杉矶 01", "us1.example.com")))
	ns := a.nodes.Peek()
	a.maps.Set([]model.Mapping{
		{Port: 20001, Type: model.Mixed, NodeID: ns[0].ID, Listen: loopback, Enabled: true},
		{Port: 20002, Type: model.Mixed, NodeID: ns[1].ID, Listen: loopback, Enabled: true},
	})
	a.page.Set("ports")
	tt := tester(a)
	defer tt.Close()
	tt.Frame()
	row := pick(t, a.trayItems, "东京 01")
	if !tt.HasText("空闲") || row.Subtitle != "" {
		t.Fatalf("ports with nothing through them: page %q, menu %q", tt.Texts(), row.Subtitle)
	}

	e.carried[20001] = engine.Stats{Conns: 2}
	tt.Advance(time.Second)
	e.carried[20001] = engine.Stats{Conns: 2, Up: 512 << 10, Down: 3 << 20}
	tt.Advance(time.Second)
	frame(t, tt, "ports-traffic")
	const note = "2 个连接 · ↓ 3.0 MB/s · ↑ 512 KB/s"
	if !tt.HasText("2 个连接") || !tt.HasText("↓ 3.0 MB/s · ↑ 512 KB/s") {
		t.Errorf("the ports page does not say what 20001 carries: %q", tt.Texts())
	}
	if got := pick(t, a.trayItems, "东京 01").Subtitle; got != note {
		t.Errorf("the menu says %q under 20001; want %q", got, note)
	}
	if got := pick(t, a.trayItems, "端口映射"); got.Subtitle != note || got.Badge != "2/2 在线" {
		t.Errorf("the menu's heading says %q, %q", got.Subtitle, got.Badge)
	}
	if got := pick(t, a.trayItems, "洛杉矶 01").Subtitle; got != "" {
		t.Errorf("the menu says %q under an idle port", got)
	}
}

// Choosing from the tray's menu does what the ports page does: a port's
// own menu stops and starts it, 全部停止 and 全部启动 do them all and are
// not offered with none to stop or start, and 修改… opens the port's dialog.
func TestTrayMenuActs(t *testing.T) {
	e, undo := fakes()
	defer undo()
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com"), link("洛杉矶 01", "us1.example.com")))
	ns := a.nodes.Peek()
	a.maps.Set([]model.Mapping{
		{Port: 20001, Type: model.Mixed, NodeID: ns[0].ID, Listen: loopback, Enabled: true},
		{Port: 20002, Type: model.Mixed, NodeID: ns[1].ID, Listen: loopback, Enabled: true},
	})
	tt := tester(a)
	defer tt.Close()
	tt.Frame()
	open := func() string { return fmt.Sprint(len(e.open)) }

	chooseTray(t, tt, a, "东京 01", "停止")
	if _, on := e.open[20001]; on || open() != "1" {
		t.Fatalf("停止 on 20001 left %v open", e.open)
	}
	chooseTray(t, tt, a, "东京 01", "启动")
	if open() != "2" {
		t.Fatalf("启动 on 20001 left %v open", e.open)
	}
	if !pick(t, a.trayItems, "全部启动").Disabled {
		t.Error("全部启动 is offered with every port started")
	}
	chooseTray(t, tt, a, "全部停止")
	if open() != "0" || !pick(t, a.trayItems, "全部停止").Disabled {
		t.Fatalf("全部停止 left %v open, or is still offered", e.open)
	}
	chooseTray(t, tt, a, "全部启动")
	if open() != "2" {
		t.Fatalf("全部启动 left %v open", e.open)
	}
	chooseTray(t, tt, a, "洛杉矶 01", "修改…")
	if a.editing.Peek() != 20002 {
		t.Errorf("修改… on 20002 opened the dialog of %d", a.editing.Peek())
	}
}

// A port's menu shows its address without its password, and copies it with
// it: a menu is read over a shoulder, and a browser needs the whole address.
func TestTrayKeepsPasswordsOut(t *testing.T) {
	_, undo := fakes()
	defer undo()
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com")))
	m := model.Mapping{Port: 20001, Type: model.SOCKS5, NodeID: a.nodes.Peek()[0].ID, Listen: anyAddress,
		Auth: &model.Auth{User: "browser", Pass: "s3cret-word"}, Enabled: true}
	a.maps.Set([]model.Mapping{m})
	tt := tester(a)
	defer tt.Close()
	tt.Frame()

	walk(a.trayItems, func(it *mygo.MenuItem) {
		if said := it.Label + it.Subtitle + it.Badge + it.ToolTip; strings.Contains(said, m.Auth.Pass) {
			t.Errorf("the menu shows the port's password, in %q", said)
		}
	})
	chooseTray(t, tt, a, "东京 01", "复制代理地址")
	if got, want := tt.Clipboard(), proxyURL(m); got != want || !strings.Contains(got, m.Auth.Pass) {
		t.Errorf("copied %q; want %q", got, want)
	}
}

// With more ports than a menu lists, the tray's menu lists the ones that
// need fixing, with why, and keeps every port under 全部端口; with few, it
// lists them all itself.
func TestTrayWithManyPorts(t *testing.T) {
	for _, n := range []int{trayListed, trayListed + 5} {
		_, undo := fakes()
		a := newApp()
		a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com")))
		var ms []model.Mapping
		for i := range n {
			ms = append(ms, model.Mapping{Port: 20001 + i, Type: model.Mixed, NodeID: a.nodes.Peek()[0].ID, Listen: loopback, Enabled: true})
		}
		ms[3].NodeID = "gone"
		a.maps.Set(ms)
		tt := tester(a)
		tt.Frame()

		var listed []string
		for _, it := range a.trayItems {
			if strings.HasPrefix(it.ID, "port-") {
				listed = append(listed, it.ID+" "+it.Subtitle)
			}
		}
		if n <= trayListed {
			if len(listed) != n {
				t.Errorf("%d ports: the menu lists %d", n, len(listed))
			}
		} else {
			if want := []string{"port-20004 " + stateText(stateMissing)}; fmt.Sprint(listed) != fmt.Sprint(want) {
				t.Errorf("%d ports: the menu lists %q; want %q", n, listed, want)
			}
			if all := pick(t, a.trayItems, "全部端口").Submenu; len(all) != n {
				t.Errorf("%d ports: 全部端口 holds %d", n, len(all))
			}
		}
		tt.Close()
		undo()
	}
}

// Each of the two settings puts its own speed beside the tray's icon, where
// the system shows words there: what the ports download, what they upload,
// both, or neither, written briefly and each the right way round. Both
// settings are saved.
func TestTraySpeedSettings(t *testing.T) {
	e, undo := fakes()
	defer undo()
	defer swap(&trayTitled, true)()
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com")))
	a.maps.Set([]model.Mapping{{Port: 20001, Type: model.Mixed, NodeID: a.nodes.Peek()[0].ID, Listen: loopback, Enabled: true}})
	a.page.Set("settings")
	tt := tester(a)
	defer tt.Close()
	tt.Frame()
	e.carried[20001] = engine.Stats{Conns: 1}
	tt.Advance(time.Second)
	e.carried[20001] = engine.Stats{Conns: 1, Up: 512 << 10, Down: 3 << 20}
	tt.Advance(time.Second)

	turn := func(name, want string) {
		t.Helper()
		must(t, tt.Click(name))
		tt.Frame()
		if a.trayTitle != want {
			t.Errorf("after %s: %q beside the icon; want %q", name, a.trayTitle, want)
		}
	}
	if a.trayTitle != "" {
		t.Fatalf("words beside the icon before they are asked for: %q", a.trayTitle)
	}
	turn("显示下载速度", "↓3.0M")
	turn("显示上传速度", "↓3.0M ↑512K")
	if st := a.settings.Peek(); !st.TrayDown || !st.TrayUp {
		t.Errorf("both turned on: settings %+v", st)
	}
	turn("显示下载速度", "↑512K")
	turn("显示上传速度", "")
	if st := a.settings.Peek(); st.TrayDown || st.TrayUp {
		t.Errorf("both turned off: settings %+v", st)
	}
}

// A speed beside the tray's icon takes four characters whatever it is, so
// that what follows it in the menu bar stays where it is, and says under a
// kilobyte as none.
func TestBrief(t *testing.T) {
	for bps, want := range map[float64]string{
		0:                     "  0K",
		900:                   "  1K",
		60 << 10:              " 60K",
		999 << 10:             "999K",
		1000 << 10:            "1.0M",
		1.4 * (1 << 20):       "1.4M",
		12 << 20:              " 12M",
		999.6 * (1 << 20):     "1.0G",
		5000 * float64(1<<30): "999G",
	} {
		if got := brief(bps); got != want {
			t.Errorf("brief(%v) = %q; want %q", bps, got, want)
		}
	}
}
