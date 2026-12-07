package app

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"enet-tools/internal/model"
	"enet-tools/internal/probe"
)

// The top bar's speed test tests the nodes in view, through their
// upstreams, and each shows its time, or 超时 for one that failed; a row's
// test tests that node alone.
func TestSpeedTest(t *testing.T) {
	_, undo := fakes()
	defer undo()
	var (
		mu      sync.Mutex // tests run side by side
		tested  []string
		through [][]model.Node
	)
	defer swap(&measureDelay, func(_ context.Context, n model.Node, via []model.Node, _ string) (time.Duration, error) {
		mu.Lock()
		defer mu.Unlock()
		tested = append(tested, n.Name)
		through = append(through, via)
		if n.Name == "东京 02" {
			return 0, errors.New("timeout")
		}
		return 87 * time.Millisecond, nil
	})()
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com"), link("东京 02", "jp2.example.com"), link("洛杉矶 01", "us1.example.com")))
	home := nodesOf(t, model.SourceManual, "socks5://u:p@203.0.113.9:1080#住宅")[0]
	home.Upstream = a.nodes.Peek()[0].ID
	a.nodes.Set(append(a.nodes.Peek(), home))
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("搜索节点"))
	tt.Type("东京")
	must(t, tt.Click("测速"))
	slices.Sort(tested)
	if !slices.Equal(tested, []string{"东京 01", "东京 02"}) {
		t.Fatalf("tested %q", tested)
	}
	if !tt.HasExactText("87 ms") || !tt.HasExactText("超时") {
		t.Errorf("texts %q", tt.Texts())
	}

	must(t, tt.Click("搜索节点"))
	tt.Command("selectAll")
	tt.Type("住宅")
	tested, through = nil, nil
	must(t, tt.Click("测速：住宅"))
	if len(tested) != 1 || len(through[0]) != 1 || through[0][0].Name != "东京 01" {
		t.Errorf("tested %q through %+v", tested, through)
	}
}

// A port made says where its traffic comes out, asked through the port
// itself; opened anew on another node, it forgets that until asked again.
func TestExitIP(t *testing.T) {
	_, undo := fakes()
	defer undo()
	var asked []string
	defer swap(&lookupExit, func(_ context.Context, proxyURL string) (probe.Exit, error) {
		asked = append(asked, proxyURL)
		return probe.Exit{IP: "203.0.113.1", Country: "JP"}, nil
	})()
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com"), link("东京 02", "jp2.example.com")))
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("转为代理：东京 01"))
	must(t, tt.Click("创建并复制地址"))
	if !slices.Equal(asked, []string{"socks5://127.0.0.1:20000"}) {
		t.Fatalf("asked %q", asked)
	}
	a.page.Set("ports")
	tt.Frame()
	if !tt.HasExactText("JP 203.0.113.1") {
		t.Fatalf("texts %q", tt.Texts())
	}

	m := a.maps.Peek()[0]
	m.NodeID = a.nodes.Peek()[1].ID
	must(t, a.updateMapping(m.Port, m))
	tt.Frame()
	if tt.HasExactText("JP 203.0.113.1") {
		t.Error("the exit of the node before still shows")
	}
	must(t, tt.Click("更多"))
	must(t, tt.Click("查询出口 IP"))
	if len(asked) != 2 || !tt.HasExactText("JP 203.0.113.1") {
		t.Errorf("asked %q, texts %q", asked, tt.Texts())
	}
}
