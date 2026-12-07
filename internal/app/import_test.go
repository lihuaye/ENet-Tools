package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"enet-tools/internal/model"
)

// serve swaps the subscription fetch for one serving what bodies holds,
// by URL; a URL missing from it fails as a network error would. The fetch
// runs at once, so its result shows on the next frame.
func serve(bodies map[string]string) func() {
	undoBackground := swap(&background, func(work func()) { work() })
	undoFetch := swap(&fetchSubscription, func(_ context.Context, url string) ([]byte, error) {
		body, ok := bodies[url]
		if !ok {
			return nil, errors.New("拉取订阅失败：连接超时")
		}
		return []byte(body), nil
	})
	return func() { undoFetch(); undoBackground() }
}

// Links pasted are read as they come and added as nodes of their own,
// those already here (under any name) skipped.
func TestPasteLinks(t *testing.T) {
	_, undo := fakes()
	defer undo()
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com")))
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("添加节点"))
	must(t, tt.Click("粘贴链接"))
	must(t, tt.Click("分享链接"))
	tt.Type(link("Tokyo 01", "jp1.example.com") + "\n" + link("自建", "203.0.113.8") + "\nhello\n")
	frame(t, tt, "paste-tab")
	must(t, tt.Click("添加 1 个节点"))

	var manual []model.Node
	for _, n := range a.nodes.Peek() {
		if n.Source == model.SourceManual {
			manual = append(manual, n)
		}
	}
	if len(manual) != 1 || manual[0].Name != "自建" || manual[0].ID == "" {
		t.Fatalf("manual nodes %+v", manual)
	}
	if a.page.Peek() != model.SourceManual || a.adding.Peek() {
		t.Errorf("page %q, dialog open %v", a.page.Peek(), a.adding.Peek())
	}
}

// A subscription is added with its nodes once it serves some; one that
// fails says why in the dialog and adds nothing.
func TestSubscribe(t *testing.T) {
	_, undo := fakes()
	defer undo()
	defer serve(map[string]string{
		"https://a.example.com/sub": link("东京 01", "jp1.example.com") + "\n" + link("洛杉矶 01", "us1.example.com"),
	})()
	a := newApp()
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("导入订阅"))
	must(t, tt.Click("订阅地址"))
	tt.Type("https://down.example.com/sub")
	must(t, tt.Click("导入"))
	tt.Frame() // the fetch comes back
	if !tt.HasText("连接超时") || len(a.subs.Peek()) != 0 || !a.adding.Peek() {
		t.Fatalf("a failed fetch: subs %+v, texts %q", a.subs.Peek(), tt.Texts())
	}

	must(t, tt.Click("订阅地址"))
	tt.Command("selectAll")
	tt.Type("https://a.example.com/sub")
	must(t, tt.Click("导入"))
	tt.Frame()
	subs := a.subs.Peek()
	if len(subs) != 1 || subs[0].Name != "a.example.com" || len(a.nodes.Peek()) != 2 {
		t.Fatalf("subs %+v, nodes %d", subs, len(a.nodes.Peek()))
	}
	if a.page.Peek() != subs[0].ID || a.adding.Peek() {
		t.Errorf("page %q, dialog open %v", a.page.Peek(), a.adding.Peek())
	}
}

// Refreshing a subscription keeps every port on its number: a port whose
// node the airport renamed follows it, one whose node changed address
// (same name) opens again on it, and one whose node is gone waits.
func TestRefreshKeepsPorts(t *testing.T) {
	e, undo := fakes()
	defer undo()
	const url = "https://a.example.com/sub"
	bodies := map[string]string{}
	defer serve(bodies)()
	a := newApp()
	a.subs.Set([]model.Subscription{{ID: "s1", Name: "机场 A", URL: url}})
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com"), link("香港 01", "hk1.example.com"), link("首尔", "kr.example.com")))
	ns := a.nodes.Peek()
	a.maps.Set([]model.Mapping{
		{Port: 20001, Type: model.Mixed, NodeID: ns[0].ID, Listen: loopback, Enabled: true},
		{Port: 20002, Type: model.Mixed, NodeID: ns[1].ID, Listen: loopback, Enabled: true},
		{Port: 20003, Type: model.Mixed, NodeID: ns[2].ID, Listen: loopback, Enabled: true},
	})
	a.page.Set("s1")
	tt := tester(a)
	defer tt.Close()

	bodies[url] = strings.Join([]string{
		link("东京 01 | IPLC", "jp1.example.com"), // renamed
		link("香港 01", "hk2.example.com"),        // moved
	}, "\n")
	must(t, tt.Click("更新订阅"))
	tt.Frame()

	if got := e.open[20001]; got.ID != ns[0].ID || got.Name != "东京 01 | IPLC" {
		t.Errorf("20001 on %+v", got)
	}
	if got := e.open[20002]; got.ID != ns[1].ID || got.Server != "hk2.example.com" {
		t.Errorf("20002 on %+v", got)
	}
	if _, ok := e.open[20003]; ok {
		t.Error("20003 open with its node gone")
	}
	if ms := a.maps.Peek(); len(ms) != 3 || ms[2].Port != 20003 || ms[2].NodeID != ns[2].ID {
		t.Errorf("mappings %+v", ms)
	}
	if !tt.HasText("1 个端口的节点已失效") {
		t.Errorf("texts %q", tt.Texts())
	}
}

// Deleting a subscription takes its nodes and leaves their ports waiting;
// undoing brings both back.
func TestRemoveSubscriptionUndo(t *testing.T) {
	e, undo := fakes()
	defer undo()
	a := newApp()
	a.subs.Set([]model.Subscription{{ID: "s1", Name: "机场 A", URL: "https://a.example.com/sub"}})
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com")))
	a.maps.Set([]model.Mapping{{Port: 20001, Type: model.Mixed, NodeID: a.nodes.Peek()[0].ID, Listen: loopback, Enabled: true}})
	tt := tester(a)
	defer tt.Close()

	must(t, tt.RightClick("机场 A"))
	if err := tt.ChooseMenuItem("删除订阅"); err != nil {
		must(t, tt.Click("删除订阅"))
	}
	if len(a.subs.Peek()) != 0 || len(a.nodes.Peek()) != 0 || len(e.open) != 0 || len(a.maps.Peek()) != 1 {
		t.Fatalf("subs %+v, nodes %d, open %v, maps %+v", a.subs.Peek(), len(a.nodes.Peek()), e.open, a.maps.Peek())
	}
	must(t, tt.Click("撤销"))
	if len(a.subs.Peek()) != 1 || len(a.nodes.Peek()) != 1 {
		t.Fatal("not back")
	}
	if _, ok := e.open[20001]; !ok {
		t.Error("its port not open again")
	}
}

// A port range edited in the settings is kept once it is valid; one that
// is not says why and changes nothing.
func TestSettingsPortRange(t *testing.T) {
	_, undo := fakes()
	defer undo()
	a := newApp()
	a.page.Set("settings")
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("起始端口"))
	tt.Command("selectAll")
	tt.Type("40000")
	if !tt.HasText("起始端口不能大于结束端口") || a.settings.Peek().PortFrom != 20000 {
		t.Fatalf("from %d, texts %q", a.settings.Peek().PortFrom, tt.Texts())
	}
	must(t, tt.Click("结束端口"))
	tt.Command("selectAll")
	tt.Type("40999")
	if st := a.settings.Peek(); st.PortFrom != 40000 || st.PortTo != 40999 {
		t.Errorf("range %d–%d", st.PortFrom, st.PortTo)
	}
}

// A search that finds nothing in a list says so, and searches all nodes
// from there.
func TestSearchElsewhere(t *testing.T) {
	_, undo := fakes()
	defer undo()
	a := newApp()
	a.nodes.Set(append(nodesOf(t, "s1", link("东京 01", "jp1.example.com")), nodesOf(t, model.SourceManual, link("自建", "203.0.113.8"))...))
	a.page.Set(model.SourceManual)
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("搜索节点"))
	tt.Type("东京")
	if !tt.HasText("没有找到「东京」") {
		t.Fatalf("texts %q", tt.Texts())
	}
	must(t, tt.Click("在全部节点中搜索"))
	if a.page.Peek() != "all" || a.query.Peek() != "东京" || len(ui.Untrack(a.visible)) != 1 {
		t.Errorf("page %q, query %q", a.page.Peek(), a.query.Peek())
	}
}

// The appearance chosen in the settings goes to the whole app (its windows
// and the sidebar's material), not only to what the view draws: a view
// made light left the sidebar's material dark.
func TestSettingsAppearance(t *testing.T) {
	_, undo := fakes()
	defer undo()
	var got []string
	defer swap(&setAppearance, func(v string) { got = append(got, v) })()
	a := newApp()
	a.page.Set("settings")
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("浅色"))
	must(t, tt.Click("跟随系统"))
	if a.settings.Peek().Appearance != "system" || len(got) == 0 || got[len(got)-1] != "system" || !slices.Contains(got, "light") {
		t.Errorf("appearance %q, set %q", a.settings.Peek().Appearance, got)
	}
}

// The 订阅 section shows only while there are subscriptions: the first
// one added brings it in, open even if it was folded, so that the new one
// shows; deleting the last takes it away.
func TestSubscriptionsSection(t *testing.T) {
	_, undo := fakes()
	defer undo()
	defer serve(map[string]string{"https://a.example.com/sub": link("东京 01", "jp1.example.com")})()
	a := newApp()
	a.open[1].Set(false) // folded before it emptied
	tt := tester(a)
	defer tt.Close()

	if _, ok := tt.AccessNamed("订阅"); ok {
		t.Fatal("an empty 订阅 section shows")
	}
	must(t, tt.Click("添加节点"))
	must(t, tt.Click("订阅地址"))
	tt.Type("https://a.example.com/sub")
	must(t, tt.Click("导入"))
	tt.Advance(time.Second)
	if info, ok := tt.AccessNamed("订阅"); !ok || !info.Expandable || !a.open[1].Peek() {
		t.Fatalf("section %+v, open %v", info, a.open[1].Peek())
	}
	if r, ok := tt.Find("a.example.com"); !ok || r.H == 0 {
		t.Error("the subscription added does not show")
	}

	must(t, tt.RightClick("a.example.com"))
	if err := tt.ChooseMenuItem("删除订阅"); err != nil {
		must(t, tt.Click("删除订阅"))
	}
	tt.Advance(time.Second)
	if _, ok := tt.AccessNamed("订阅"); ok {
		t.Error("the 订阅 section outlives its last subscription")
	}
}

// The 订阅 section, shown or not, leaves the sections the room they have
// between them: shown or hidden anew, it lost its room above, and hidden,
// it must leave none behind.
func TestSubscriptionsSectionLayout(t *testing.T) {
	bottom := func(r ui.Rect) float32 { return r.Y + r.H }
	room := func(subs []model.Subscription) (aboveSubs, aboveProxies float32) {
		_, undo := fakes()
		defer undo()
		a := newApp()
		a.subs.Set(subs)
		tt := tester(a)
		defer tt.Close()
		manual, _ := tt.Find("单独添加")
		proxies, _ := tt.AccessNamed("代理")
		if len(subs) == 0 {
			return 0, proxies.Bounds.Y - bottom(manual)
		}
		head, _ := tt.AccessNamed("订阅")
		sub, _ := tt.Find("机场 A")
		return head.Bounds.Y - bottom(manual), proxies.Bounds.Y - bottom(sub)
	}
	subs, proxies := room([]model.Subscription{{ID: "s1", Name: "机场 A", URL: "https://a.example.com/sub"}})
	_, alone := room(nil)
	if d := subs - proxies; d > 1 || d < -1 {
		t.Errorf("%v above 订阅, %v above 代理", subs, proxies)
	}
	if d := alone - proxies; d > 1 || d < -1 {
		t.Errorf("without 订阅, %v above 代理; with it, %v", alone, proxies)
	}
}
