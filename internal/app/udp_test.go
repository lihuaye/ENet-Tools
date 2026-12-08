package app

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"enet-tools/internal/engine"
	"enet-tools/internal/model"
)

// The dialog's switch decides whether a port relays UDP: off unless turned
// on, and the port opens as it says. Turning it on tries the node's UDP
// and says what came back. A port changed to HTTP relays none, whatever
// the switch was; a port whose switch is changed opens again as it says.
func TestProxyDialogUDP(t *testing.T) {
	e, undo := fakes()
	defer undo()
	var tried []string
	defer swap(&measureUDP, func(_ context.Context, n model.Node, _ []model.Node) (netip.Addr, error) {
		tried = append(tried, n.Name)
		return netip.MustParseAddr("198.51.100.7"), nil
	})()
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com"), link("洛杉矶 01", "us1.example.com")))
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("转为代理：东京 01"))
	must(t, tt.Click("创建并复制地址"))
	if m := e.as[20000]; m.UDP || len(tried) != 0 {
		t.Fatalf("a port made with the switch untouched: %+v, UDP tried for %q", m, tried)
	}

	must(t, tt.Click("转为代理：洛杉矶 01"))
	must(t, tt.Click("转发 UDP"))
	tt.Advance(300 * time.Millisecond) // the switch slides over
	frame(t, tt, "proxy-dialog-udp")
	if !slices.Equal(tried, []string{"洛杉矶 01"}) || !tt.HasText("这个节点的 UDP 可用，出口 198.51.100.7。") {
		t.Errorf("UDP tried for %q; texts %q", tried, tt.Texts())
	}
	must(t, tt.Click("创建并复制地址"))
	if m := e.as[20001]; !m.UDP {
		t.Fatalf("a port made with the switch on: %+v", m)
	}

	a.editing.Set(20001)
	tt.Frame()
	must(t, tt.Click("HTTP"))
	if _, ok := tt.Find("转发 UDP"); ok {
		t.Error("an HTTP port offers UDP")
	}
	must(t, tt.Click("保存"))
	if m := e.as[20001]; m.UDP || m.Type != model.HTTP {
		t.Errorf("a port changed to HTTP with the switch on opens as %+v", m)
	}

	a.editing.Set(20001)
	tt.Frame()
	must(t, tt.Click("SOCKS5"))
	must(t, tt.Click("转发 UDP"))
	must(t, tt.Click("保存"))
	if m := e.as[20001]; !m.UDP {
		t.Fatalf("back on SOCKS5 with the switch turned on: %+v", m)
	}
	a.editing.Set(20001)
	tt.Frame()
	must(t, tt.Click("转发 UDP"))
	must(t, tt.Click("保存"))
	if m := e.as[20001]; m.UDP {
		t.Errorf("the switch turned off, the port still opens as %+v", m)
	}
}

// The default in the settings is what a new port's switch starts at, in
// the dialog for one node and in the batch dialog alike; an HTTP port of a
// batch relays none all the same.
func TestDefaultUDP(t *testing.T) {
	e, undo := fakes()
	defer undo()
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com"), link("东京 02", "jp2.example.com"), link("洛杉矶 01", "us1.example.com")))
	ns := a.nodes.Peek()
	a.page.Set("settings")
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("默认转发 UDP"))
	frame(t, tt, "settings-default-udp")
	if !a.settings.Peek().DefaultUDP {
		t.Fatal("the setting did not take")
	}
	a.page.Set("all")
	tt.Frame()
	must(t, tt.Click("转为代理：东京 01"))
	must(t, tt.Click("创建并复制地址"))
	if m := e.as[20000]; !m.UDP {
		t.Errorf("a port made after the default was turned on: %+v", m)
	}

	a.batch.Set(true)
	a.sel.Add(ns[1].ID)
	a.batchProxy.Set(true)
	tt.Frame()
	frame(t, tt, "batch-dialog-udp")
	must(t, tt.Click("创建 1 个端口"))
	if m := e.as[20001]; !m.UDP {
		t.Errorf("a port of a batch made after the default was turned on: %+v", m)
	}

	a.batch.Set(true)
	a.sel.Add(ns[2].ID)
	a.batchProxy.Set(true)
	tt.Frame()
	must(t, tt.Click("HTTP"))
	must(t, tt.Click("创建 1 个端口"))
	if m := e.as[20002]; m.UDP || m.Type != model.HTTP {
		t.Errorf("an HTTP port of a batch: %+v", m)
	}
}

// A speed test tries the UDP of each node that answers, and says what
// came of it: 可用, 不支持 for a node that carries none by its own
// settings, 不通 for one whose UDP gets no answer. A node that does not
// answer the speed test has no UDP tried, and loses what was known of it.
func TestSpeedTestChecksUDP(t *testing.T) {
	_, undo := fakes()
	defer undo()
	defer swap(&measureDelay, func(_ context.Context, n model.Node, _ []model.Node, _ string) (time.Duration, error) {
		if n.Name == "超时" {
			return 0, errors.New("timeout")
		}
		return 87 * time.Millisecond, nil
	})()
	var (
		mu    sync.Mutex // tests run side by side
		tried []string
	)
	defer swap(&measureUDP, func(_ context.Context, n model.Node, _ []model.Node) (netip.Addr, error) {
		mu.Lock()
		defer mu.Unlock()
		tried = append(tried, n.Name)
		switch n.Name {
		case "不带":
			return netip.Addr{}, engine.ErrNoUDP
		case "丢包":
			return netip.Addr{}, engine.ErrNoUDPAnswer
		}
		return netip.MustParseAddr("198.51.100.7"), nil
	})()
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("正常", "a.example.com"), link("不带", "b.example.com"), link("丢包", "c.example.com"), link("超时", "d.example.com")))
	dead := a.nodes.Peek()[3].ID
	a.udps.Set(map[string]udpCheck{dead: {ip: "198.51.100.9"}})
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("测速"))
	frame(t, tt, "nodes-udp")
	slices.Sort(tried)
	if !slices.Equal(tried, []string{"不带", "丢包", "正常"}) {
		t.Errorf("UDP tried for %q", tried)
	}
	for _, want := range []string{"可用", "不支持", "不通", "超时"} {
		if !tt.HasExactText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	if _, known := a.udps.Peek()[dead]; known || a.udpChecking.Len() != 0 {
		t.Errorf("the node that did not answer keeps its UDP check: %+v, checking %d", a.udps.Peek()[dead], a.udpChecking.Len())
	}
}

// A port's exit is set against its node's UDP exit only where the two can
// differ for a reason that matters: two addresses of one family. A node
// with both IPv4 and IPv6 has one exit of each, which is no warning.
func TestOtherAddress(t *testing.T) {
	for _, c := range []struct {
		exit, udp string
		want      bool
	}{
		{"203.0.113.1", "203.0.113.1", false},
		{"203.0.113.1", "198.51.100.7", true},
		{"2001:db8::1", "198.51.100.7", false},
		{"2001:db8::1", "2001:db8::2", true},
		{"203.0.113.1", "::ffff:203.0.113.1", false},
		{"", "198.51.100.7", false},
	} {
		if got := otherAddress(c.exit, c.udp); got != c.want {
			t.Errorf("exit %q, UDP exit %q: %v, want %v", c.exit, c.udp, got, c.want)
		}
	}
}
