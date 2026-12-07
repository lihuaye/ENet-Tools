package app

import (
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"enet-tools/internal/importer"
	"enet-tools/internal/model"
	"enet-tools/internal/protocol"
)

// openManual opens the add dialog on its form.
func openManual(t *testing.T, tt *ui.Tester) {
	t.Helper()
	must(t, tt.Click("添加节点"))
	must(t, tt.Click("手动填写"))
}

// typeIn types text into the field labeled label, over what it holds.
func typeIn(t *testing.T, tt *ui.Tester, label, text string) {
	t.Helper()
	must(t, tt.Click(label))
	tt.Command("selectAll")
	tt.Type(text)
}

// scrollForm scrolls the dialog's form to its foot, and lets what opened
// settle.
func scrollForm(tt *ui.Tester) {
	tt.Advance(time.Second)
	tt.Scroll(ui.Point{X: 590, Y: 360}, 0, 2000)
	tt.Advance(time.Second)
}

// choose picks option in the select labeled label.
func choose(t *testing.T, tt *ui.Tester, label, option string) {
	t.Helper()
	must(t, tt.Click(label))
	tt.Key(0, ui.KeySpace)
	must(t, tt.Click(option))
}

func manualNodes(a *app) []model.Node {
	var out []model.Node
	for _, n := range a.nodes.Peek() {
		if n.Source == model.SourceManual {
			out = append(out, n)
		}
	}
	return out
}

// A node typed in is added once its required fields are filled: saving
// before says what is missing and adds nothing.
func TestManualAddsNode(t *testing.T) {
	_, undo := fakes()
	defer undo()
	a := newApp()
	tt := tester(a)
	defer tt.Close()

	openManual(t, tt)
	choose(t, tt, "协议", "Trojan")
	typeIn(t, tt, "服务器", "t.example.com")
	must(t, tt.Click("添加节点"))
	if len(a.nodes.Peek()) != 0 || !tt.HasText("还有必填项没有填。") {
		t.Fatalf("saved without a password: %+v", a.nodes.Peek())
	}
	typeIn(t, tt, "密码", "trojan-pass")
	if tt.HasText("还有必填项没有填。") {
		t.Error("still says something is missing once all is filled")
	}
	frame(t, tt, "manual-trojan")
	must(t, tt.Click("添加节点"))

	ns := manualNodes(a)
	if len(ns) != 1 {
		t.Fatalf("nodes %+v", a.nodes.Peek())
	}
	n := ns[0]
	if n.Proto != "trojan" || n.Server != "t.example.com" || n.Port != 443 || n.Config["password"] != "trojan-pass" || n.ID == "" {
		t.Errorf("node %+v", n)
	}
	if a.adding.Peek() || a.page.Peek() != model.SourceManual {
		t.Errorf("dialog open %v, page %q", a.adding.Peek(), a.page.Peek())
	}
}

// A share link fills the form, and the node saved from it is the link's
// node; the same node again is refused, naming the one here.
func TestManualFillFromLink(t *testing.T) {
	_, undo := fakes()
	defer undo()
	a := newApp()
	tt := tester(a)
	defer tt.Close()
	l := "vless://b831381d-6324-4d53-ad4f-8cda48b30811@ws.example.com:443?encryption=none&security=tls&sni=ws.example.com&type=ws&host=ws.example.com&path=%2Fray#自建 WS"

	openManual(t, tt)
	typeIn(t, tt, "分享链接", l)
	must(t, tt.Click("填充"))
	frame(t, tt, "manual-filled")
	must(t, tt.Click("添加节点"))
	want, _ := importer.Parse([]byte(l), model.SourceManual)
	ns := manualNodes(a)
	if len(ns) != 1 || ns[0].Fingerprint != want[0].Fingerprint || ns[0].Name != "自建 WS" {
		t.Fatalf("nodes %+v\nwant %+v", ns, want)
	}

	openManual(t, tt)
	typeIn(t, tt, "分享链接", l)
	must(t, tt.Click("填充"))
	must(t, tt.Click("添加节点"))
	if len(a.nodes.Peek()) != 1 || !tt.HasText("这个节点已经添加过了：「自建 WS」") {
		t.Errorf("nodes %d, texts %q", len(a.nodes.Peek()), tt.Texts())
	}
}

// The config edited as YAML is what is saved, with what the form has no
// field for; the form no longer writes over it once edited.
func TestManualYAMLEdited(t *testing.T) {
	_, undo := fakes()
	defer undo()
	a := newApp()
	tt := tester(a)
	defer tt.Close()

	openManual(t, tt)
	choose(t, tt, "协议", "Shadowsocks")
	typeIn(t, tt, "服务器", "ss.example.com")
	typeIn(t, tt, "密码", "ss-pass")
	scrollForm(tt)
	must(t, tt.Click("配置（mihomo YAML，可直接编辑）"))
	scrollForm(tt)
	must(t, tt.Click("配置"))
	tt.Command("selectAll")
	tt.Type("name: 改过的\ntype: ss\nserver: ss.example.com\nport: 8388\ncipher: aes-256-gcm\npassword: ss-pass\nsmux:\n  enabled: true\n")
	tt.Scroll(ui.Point{X: 590, Y: 360}, 0, -2000)
	tt.Advance(time.Second)
	typeIn(t, tt, "服务器", "other.example.com") // after the edit: not written into the YAML
	if v := a.nodes.Peek(); len(v) != 0 {
		t.Fatalf("nodes %+v", v)
	}
	must(t, tt.Click("添加节点"))

	ns := manualNodes(a)
	if len(ns) != 1 {
		t.Fatalf("nodes %+v, texts %q", a.nodes.Peek(), tt.Texts())
	}
	n := ns[0]
	if n.Name != "改过的" || n.Server != "ss.example.com" || n.Port != 8388 || n.Config["smux"] == nil {
		t.Errorf("node %+v", n)
	}
}

// Changing a node added on its own keeps its ID, so its port stays its,
// and opens again on the node as changed.
func TestEditNodeKeepsPort(t *testing.T) {
	e, undo := fakes()
	defer undo()
	a := newApp()
	a.nodes.Set(nodesOf(t, model.SourceManual, link("自建", "203.0.113.8")))
	n := a.nodes.Peek()[0]
	a.maps.Set([]model.Mapping{{Port: 20001, Type: model.Mixed, NodeID: n.ID, Listen: loopback, Enabled: true}})
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("更多"))
	must(t, tt.Click("编辑节点…"))
	frame(t, tt, "edit-node")
	typeIn(t, tt, "服务器", "203.0.113.9")
	must(t, tt.Click("保存"))

	got := a.nodes.Peek()
	if len(got) != 1 || got[0].ID != n.ID || got[0].Server != "203.0.113.9" {
		t.Fatalf("nodes %+v", got)
	}
	if open := e.open[20001]; open.ID != n.ID || open.Server != "203.0.113.9" {
		t.Errorf("20001 open on %+v", open)
	}
}

// A node given an upstream opens its port through it; with the upstream
// deleted the port says so rather than going direct.
func TestUpstreamChain(t *testing.T) {
	e, undo := fakes()
	defer undo()
	a := newApp()
	a.nodes.Set(append(nodesOf(t, "s1", link("机场 东京", "jp1.example.com")),
		nodesOf(t, model.SourceManual, "socks5://user:pass@203.0.113.9:1080#住宅 IP")...))
	airport, home := a.nodes.Peek()[0], a.nodes.Peek()[1]
	a.maps.Set([]model.Mapping{{Port: 20001, Type: model.Mixed, NodeID: home.ID, Listen: loopback, Enabled: true}})
	a.page.Set(model.SourceManual)
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("更多"))
	must(t, tt.Click("编辑节点…"))
	if !tt.HasText("高级选项") {
		t.Fatalf("texts %q", tt.Texts())
	}
	scrollForm(tt)
	must(t, tt.Click("高级选项"))
	scrollForm(tt)
	choose(t, tt, "前置节点", "机场 东京（jp1.example.com:443）")
	must(t, tt.Click("保存"))

	if got := a.nodes.Peek()[1]; got.Upstream != airport.ID {
		t.Fatalf("upstream %q", got.Upstream)
	}
	if via := e.via[20001]; len(via) != 1 || via[0].ID != airport.ID {
		t.Fatalf("20001 via %+v", via)
	}

	a.nodes.Set(a.nodes.Peek()[1:])
	a.reconcile()
	a.page.Set("ports")
	tt.Frame()
	if _, ok := e.open[20001]; ok || !tt.HasText("启动失败") {
		t.Errorf("open %v, texts %q", e.open, strings.Join(tt.Texts(), " "))
	}
}

// The form's controls start at one place whatever protocol and choices
// show: the column of labels kept the width of the longest label showing,
// so a long one coming in (跳过证书验证（不安全）) moved every control.
func TestManualControlsStayPut(t *testing.T) {
	_, undo := fakes()
	defer undo()
	a := newApp()
	tt := tester(a)
	defer tt.Close()
	openManual(t, tt)

	left := func(name string) float32 {
		t.Helper()
		info, ok := tt.AccessByRole(ui.RoleTextField, name)
		if !ok {
			t.Fatalf("no field %q", name)
		}
		return info.Bounds.X
	}
	want := left("服务器")
	// check compares fields whose labels differ in length: 服务器 and
	// the others of the protocol in view.
	check := func(step string, others ...string) {
		t.Helper()
		tt.Advance(time.Second)
		for _, name := range append([]string{"服务器"}, others...) {
			if got := left(name); got != want {
				t.Errorf("%s: %s starts at %v, 服务器 at first %v", step, name, got, want)
			}
		}
	}
	check("VLESS", "名称", "端口", "UUID")
	choose(t, tt, "安全", "TLS") // brings 跳过证书验证 in
	check("VLESS over TLS", "SNI")
	choose(t, tt, "协议", "AnyTLS")
	check("AnyTLS", "SNI")
	scrollForm(tt)
	must(t, tt.Click("高级选项")) // its rows are indented: their labels make up for it
	scrollForm(tt)
	check("AnyTLS, advanced", "最少空闲会话")
	tt.Scroll(ui.Point{X: 590, Y: 360}, 0, -4000)
	choose(t, tt, "协议", "WireGuard")
	check("WireGuard", "本机 IPv4")
	choose(t, tt, "协议", "HTTP(S)")
	check("HTTP(S)", "用户名")
}

// Every label of the form fits its column in the fonts at hand, those
// folded under 高级选项 with the fold's indent: a width written down for
// macOS's fonts cut labels on Windows and Linux, whose fonts are wider.
func TestManualLabelsFit(t *testing.T) {
	room := map[string]float32{"协议": 0, "名称": 0, "服务器": 0, "端口": 0, "前置节点": foldIndent}
	for _, p := range protocol.All() {
		for _, f := range p.Fields {
			if f.Kind == protocol.Bool {
				continue
			}
			indent := float32(0)
			if f.Section == protocol.Advanced {
				indent = foldIndent
			}
			room[f.Label] = max(room[f.Label], indent)
		}
	}
	var column float32
	tt := ui.NewTester(func() {
		column = labelColumn(ui.Current())
		ui.Column().Style(s.Align(s.Start)).Children(func() {
			for l := range room {
				ui.Text(l).Style(rowLabel)
			}
		})
	}, 600, 4000)
	defer tt.Close()
	tt.Frame()
	for l, indent := range room {
		if r, ok := tt.Find(l); !ok || r.W > column-indent {
			t.Errorf("%q is %v wide, its column %v", l, r.W, column-indent)
		}
	}
}
