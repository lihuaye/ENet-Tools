package app

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"enet-tools/internal/engine"
	"enet-tools/internal/model"
)

// Giving a node a port from its row opens the port on that node at the
// first free port of the range, skipping one another program holds, and
// copies its address.
func TestProxyNodeFromRow(t *testing.T) {
	e, undo := fakes(20000)
	defer undo()
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com"), link("洛杉矶 01", "us1.example.com")))
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("转为代理：洛杉矶 01"))
	frame(t, tt, "proxy-dialog")
	must(t, tt.Click("创建并复制地址"))

	ms := a.maps.Peek()
	us := a.nodes.Peek()[1]
	if len(ms) != 1 || ms[0].Port != 20001 || ms[0].NodeID != us.ID || !ms[0].Enabled {
		t.Fatalf("mappings %+v, want 20001 on %s", ms, us.ID)
	}
	if n, ok := e.open[20001]; !ok || n.ID != us.ID {
		t.Errorf("port 20001 open on %+v", e.open)
	}
	if got := tt.Clipboard(); got != "socks5://127.0.0.1:20001" {
		t.Errorf("clipboard %q", got)
	}
	if a.proxying.Peek() != "" {
		t.Error("the dialog stays open")
	}
}

// A port typed in the dialog that another mapping has is refused there,
// naming that mapping's node, and nothing is created.
func TestProxyDialogRefusesTakenPort(t *testing.T) {
	_, undo := fakes()
	defer undo()
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com"), link("洛杉矶 01", "us1.example.com")))
	tokyo := a.nodes.Peek()[0]
	must(t, a.addMappingNow(model.Mapping{Port: 20005, Type: model.Mixed, NodeID: tokyo.ID, Listen: loopback}))
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("转为代理：洛杉矶 01"))
	must(t, tt.Click("端口")) // the field's label focuses its input
	tt.Command("selectAll")
	tt.Type("20005")
	if !tt.HasText("已被映射「东京 01」使用") {
		t.Errorf("no clash shown; texts %q", tt.Texts())
	}
	_ = tt.Click("创建并复制地址")
	if len(a.maps.Peek()) != 1 {
		t.Errorf("mappings %+v", a.maps.Peek())
	}
}

// addMappingNow adds a mapping outside the view, as one loaded from disk.
func (a *app) addMappingNow(m model.Mapping) error {
	if err := a.checkMapping(m, 0); err != nil {
		return err
	}
	m.Enabled = true
	a.maps.Set(append(a.maps.Peek(), m))
	return nil
}

// A port on the local network is never saved without a user name and a
// password: the engine would refuse it, and the app refuses it first.
func TestLANPortNeedsCredentials(t *testing.T) {
	_, undo := fakes()
	defer undo()
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com")))
	id := a.nodes.Peek()[0].ID
	for _, auth := range []*model.Auth{nil, {User: "ads"}, {Pass: "k3"}} {
		err := a.checkMapping(model.Mapping{Port: 20001, Type: model.Mixed, NodeID: id, Listen: anyAddress, Auth: auth}, 0)
		if !errors.Is(err, engine.ErrAuthRequired) {
			t.Errorf("auth %+v: %v", auth, err)
		}
	}
}

// Choosing the local network in the dialog fills in credentials, so the
// port it creates carries them, and its address too.
func TestProxyDialogLANFillsCredentials(t *testing.T) {
	_, undo := fakes()
	defer undo()
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com")))
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("转为代理：东京 01"))
	must(t, tt.Click("局域网"))
	must(t, tt.Click("创建并复制地址"))
	ms := a.maps.Peek()
	if len(ms) != 1 || ms[0].Listen != anyAddress || ms[0].Auth == nil || ms[0].Auth.User == "" || len(ms[0].Auth.Pass) < 8 {
		t.Fatalf("mappings %+v", ms)
	}
	if want := proxyURL(ms[0]); tt.Clipboard() != want {
		t.Errorf("clipboard %q, want %q", tt.Clipboard(), want)
	}
}

// Batch editing gives each node checked a port, from the first free one
// up, skipping a port another program holds and a node that has a port
// already; it copies the new addresses and leaves batch editing.
func TestBatchProxy(t *testing.T) {
	e, undo := fakes(20001)
	defer undo()
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com"), link("东京 02", "jp2.example.com"), link("洛杉矶 01", "us1.example.com")))
	ns := a.nodes.Peek()
	must(t, a.addMappingNow(model.Mapping{Port: 20000, Type: model.Mixed, NodeID: ns[0].ID, Listen: loopback}))
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("批量操作"))
	tt.Advance(time.Second)
	must(t, tt.Click("全选"))
	if a.sel.PeekLen() != 3 {
		t.Fatalf("checked %v", a.sel.PeekKeys())
	}
	must(t, tt.Click("批量转代理"))
	frame(t, tt, "batch-dialog")
	must(t, tt.Click("创建 2 个端口"))

	got := map[string]int{}
	for _, m := range a.maps.Peek() {
		got[m.NodeID] = m.Port
	}
	if got[ns[0].ID] != 20000 || got[ns[1].ID] != 20002 || got[ns[2].ID] != 20003 {
		t.Errorf("ports %v", got)
	}
	if len(e.open) != 3 {
		t.Errorf("open %v", e.open)
	}
	if want := "socks5://127.0.0.1:20002\nsocks5://127.0.0.1:20003\n"; tt.Clipboard() != want {
		t.Errorf("clipboard %q", tt.Clipboard())
	}
	if a.batch.Peek() || a.sel.PeekLen() != 0 {
		t.Error("still batch editing")
	}
}

// Checking rows and the header's box stay in step both ways, over the rows
// in view: all checked shows checked, some mixed, and leaving batch editing
// clears the checks.
func TestCheckAllFollowsRows(t *testing.T) {
	_, undo := fakes()
	defer undo()
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com"), link("东京 02", "jp2.example.com")))
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("批量操作"))
	tt.Advance(time.Second)
	must(t, tt.Click("选择 东京 01"))
	if info, _ := tt.AccessNamed("全选"); !info.Mixed {
		t.Errorf("header %+v, want mixed", info)
	}
	must(t, tt.Click("选择 东京 02"))
	if !tt.Checked("全选") {
		t.Error("header not checked with every row checked")
	}
	must(t, tt.Click("完成"))
	if a.sel.PeekLen() != 0 || a.batch.Peek() {
		t.Error("checks outlive batch editing")
	}
}

// A port another program holds shows so, and opens once retried after it
// is freed: a port never moves to another number on its own.
func TestBusyPortRetried(t *testing.T) {
	e, undo := fakes()
	defer undo()
	e.fail[20001] = engine.ErrPortInUse
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com")))
	a.maps.Set([]model.Mapping{{Port: 20001, Type: model.Mixed, NodeID: a.nodes.Peek()[0].ID, Listen: loopback, Enabled: true}})
	a.page.Set("ports")
	tt := tester(a)
	defer tt.Close()

	if !tt.HasText("端口被占用") {
		t.Fatalf("texts %q", tt.Texts())
	}
	delete(e.fail, 20001)
	must(t, tt.Click("重试"))
	if _, ok := e.open[20001]; !ok || a.maps.Peek()[0].Port != 20001 {
		t.Errorf("open %v, mappings %+v", e.open, a.maps.Peek())
	}
	if !tt.HasExactText("在线") {
		t.Errorf("texts %q", tt.Texts())
	}
}

// The switch on a port's row stops it, keeping its number, and starts it
// again.
func TestPortSwitch(t *testing.T) {
	e, undo := fakes()
	defer undo()
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com")))
	a.maps.Set([]model.Mapping{{Port: 20001, Type: model.Mixed, NodeID: a.nodes.Peek()[0].ID, Listen: loopback, Enabled: true}})
	a.page.Set("ports")
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("端口 20001 开关"))
	if _, ok := e.open[20001]; ok || a.maps.Peek()[0].Enabled {
		t.Fatalf("still open: %v %+v", e.open, a.maps.Peek())
	}
	must(t, tt.Click("端口 20001 开关"))
	if _, ok := e.open[20001]; !ok || len(a.maps.Peek()) != 1 {
		t.Errorf("not open again: %v %+v", e.open, a.maps.Peek())
	}
}

// Deleting a port closes and frees it; undoing brings it back, open, on
// the same number.
func TestDeletePortUndo(t *testing.T) {
	e, undo := fakes()
	defer undo()
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com")))
	a.maps.Set([]model.Mapping{{Port: 20001, Type: model.Mixed, NodeID: a.nodes.Peek()[0].ID, Listen: loopback, Enabled: true}})
	a.page.Set("ports")
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("更多"))
	must(t, tt.Click("删除"))
	if len(a.maps.Peek()) != 0 || len(e.open) != 0 {
		t.Fatalf("not deleted: %+v %v", a.maps.Peek(), e.open)
	}
	must(t, tt.Click("撤销"))
	if ms := a.maps.Peek(); len(ms) != 1 || ms[0].Port != 20001 {
		t.Fatalf("not back: %+v", ms)
	}
	if _, ok := e.open[20001]; !ok {
		t.Error("back but not open")
	}
}

// A port whose node is gone gets another node from its row, keeping its
// number, and opens on it.
func TestMissingNodeGetsAnother(t *testing.T) {
	e, undo := fakes()
	defer undo()
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com")))
	a.maps.Set([]model.Mapping{{Port: 20001, Type: model.Mixed, NodeID: "gone", Listen: loopback, Enabled: true}})
	a.page.Set("ports")
	tt := tester(a)
	defer tt.Close()

	if !tt.HasText("节点失效") || len(e.open) != 0 {
		t.Fatalf("texts %q, open %v", tt.Texts(), e.open)
	}
	must(t, tt.Click("更换节点"))
	must(t, tt.Click("节点")) // the field's label focuses its select
	tt.Key(0, ui.KeySpace)
	must(t, tt.Click("东京 01（jp1.example.com:443）"))
	frame(t, tt, "edit-dialog")
	must(t, tt.Click("保存"))
	tokyo := a.nodes.Peek()[0]
	if ms := a.maps.Peek(); len(ms) != 1 || ms[0].Port != 20001 || ms[0].NodeID != tokyo.ID {
		t.Fatalf("mappings %+v", ms)
	}
	if n, ok := e.open[20001]; !ok || n.ID != tokyo.ID {
		t.Errorf("open %v", e.open)
	}
}
