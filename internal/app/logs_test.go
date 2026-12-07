package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"enet-tools/internal/logs"
	"enet-tools/internal/model"
)

// freshLog empties the app's log, which the tests share, and returns what
// puts its level back.
func freshLog() func() {
	l := logs.Default()
	level := l.Level()
	l.SetLevel(logs.Info)
	l.Clear()
	return func() { l.SetLevel(level) }
}

// logged counts the app's log's entries at level that hold part.
func logged(level logs.Level, part string) (n int) {
	for _, e := range logs.Default().Entries() {
		if e.Level == level && strings.Contains(e.Text, part) {
			n++
		}
	}
	return n
}

// logTexts is what the app's log holds, for a failure to show.
func logTexts() (out []string) {
	for _, e := range logs.Default().Entries() {
		out = append(out, e.Level.String()+": "+e.Text)
	}
	return out
}

func rowTexts(a *app) []string {
	var out []string
	for _, e := range ui.Untrack(a.logRows) {
		out = append(out, e.Text)
	}
	return out
}

// The log page lists what was recorded before it opened and what is
// recorded while it shows, the newest last. The level in its top bar is
// the least recorded from then on, and listed, and is kept in the
// settings; the search narrows the list; clearing empties it.
func TestLogPage(t *testing.T) {
	_, undo := fakes()
	defer undo()
	defer freshLog()()
	a := newApp()
	tt := tester(a)
	defer tt.Close()

	logs.Infof("端口 20001 已开启：Mixed，节点 东京 01")
	must(t, tt.Click("日志"))
	logs.Warnf("[TCP] dial 东京 01 127.0.0.1:50000(端口 20001) --> example.com:443 error: timeout")
	logs.Infof("端口 20002 已开启：Mixed，节点 香港 01")
	tt.Frame()
	frame(t, tt, "logs")
	if got := rowTexts(a); len(got) != 3 || !strings.HasPrefix(got[0], "端口 20001") || !strings.HasPrefix(got[2], "端口 20002") {
		t.Fatalf("listed %q", got)
	}
	if !tt.HasText("example.com:443 error: timeout") {
		t.Errorf("the entry recorded while the page shows is not on it: %q", tt.Texts())
	}

	must(t, tt.Click("搜索日志"))
	tt.Type("20002")
	if got := rowTexts(a); len(got) != 1 || !strings.HasPrefix(got[0], "端口 20002") {
		t.Errorf("searching 20002 lists %q", got)
	}
	tt.Command("selectAll")
	tt.Type("警告")
	if got := rowTexts(a); len(got) != 1 || !strings.HasPrefix(got[0], "[TCP] dial") {
		t.Errorf("searching 警告 lists %q", got)
	}
	a.query.Set("")
	tt.Frame()

	must(t, tt.Click("日志级别"))
	must(t, tt.Click("警告"))
	if a.settings.Peek().LogLevel != "warning" || logs.Default().Level() != logs.Warning {
		t.Fatalf("settings %q, the log at %s", a.settings.Peek().LogLevel, logs.Default().Level())
	}
	logs.Infof("端口 20003 已开启")
	logs.Errorf("端口 20004 无法开启：端口已被占用")
	tt.Frame()
	frame(t, tt, "logs-warning")
	if got := rowTexts(a); len(got) != 2 || !strings.HasPrefix(got[0], "[TCP] dial") || !strings.HasPrefix(got[1], "端口 20004") {
		t.Errorf("at 警告 the page lists %q", got)
	}

	must(t, tt.Click("清空日志"))
	tt.Frame()
	if got := rowTexts(a); len(got) != 0 || len(logs.Default().Entries()) != 0 {
		t.Errorf("cleared, the page lists %q", got)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside any binding at %v", u)
	}
}

// Copying the log puts the entries listed on the clipboard, a line each in
// the file's form; the folder button opens the directory the file is in.
func TestLogCopyAndFolder(t *testing.T) {
	_, undo := fakes()
	defer undo()
	defer freshLog()()
	var opened []string
	defer swap(&openFolder, func(dir string) error { opened = append(opened, dir); return nil })()
	a := newApp()
	a.logDir = "/logs/ENet Tools"
	tt := tester(a)
	defer tt.Close()

	logs.Infof("端口 20001 已开启")
	logs.Warnf("订阅「机场 A」更新失败")
	must(t, tt.Click("日志"))
	must(t, tt.Click("复制日志"))
	lines := strings.Split(strings.TrimSpace(tt.Clipboard()), "\n")
	if len(lines) != 2 || !strings.HasSuffix(lines[0], `level=info msg="端口 20001 已开启"`) || !strings.Contains(lines[1], "level=warning") {
		t.Errorf("copied %q", lines)
	}
	must(t, tt.Click("打开日志目录"))
	if len(opened) != 1 || opened[0] != a.logDir {
		t.Errorf("opened %q", opened)
	}
}

// A port opening and closing is recorded, and one that will not open is
// recorded with why, once: every change to anything tries it again, which
// would fill the log with the same line.
func TestPortsAreLogged(t *testing.T) {
	e, undo := fakes()
	defer undo()
	defer freshLog()()
	a := newApp()
	a.nodes.Set(nodesOf(t, "s1", link("东京 01", "jp1.example.com")))
	tt := tester(a)
	defer tt.Close()

	e.fail[20001] = errors.New("端口已被占用：127.0.0.1:20001")
	a.maps.Set([]model.Mapping{{Port: 20001, Type: model.Mixed, NodeID: a.nodes.Peek()[0].ID, Listen: loopback, Enabled: true}})
	for range 3 {
		a.reconcile()
	}
	if n := logged(logs.Error, "端口 20001 无法开启：端口已被占用"); n != 1 {
		t.Errorf("the port that would not open is recorded %d times", n)
	}

	delete(e.fail, 20001)
	a.reconcile()
	a.reconcile()
	if n := logged(logs.Info, "端口 20001 已开启：Mixed，节点 东京 01"); n != 1 {
		t.Errorf("opening is recorded %d times: %q", n, logTexts())
	}
	e.fail[20001] = errors.New("端口已被占用：127.0.0.1:20001")
	a.nodes.Set(nil) // its node goes: the port closes for that
	a.reconcile()
	if n := logged(logs.Warning, "端口 20001 已关闭：节点已失效"); n != 1 {
		t.Errorf("closing for a node gone is recorded %d times: %q", n, logTexts())
	}
}

// A subscription that will not update is recorded under its name, with
// why, and without its address: the address holds the token, and Go's
// network errors quote the whole of it.
func TestSubscriptionFailureIsLoggedWithoutItsAddress(t *testing.T) {
	_, undo := fakes()
	defer undo()
	defer freshLog()()
	const secret = "k3Pq9xT0ken"
	link := "https://a.example.com/api/sub?token=" + secret
	defer swap(&fetchSubscription, func(_ context.Context, u string) ([]byte, error) {
		return nil, fmt.Errorf("拉取订阅失败：%w", &url.Error{Op: "Get", URL: u, Err: errors.New("i/o timeout")})
	})()
	a := newApp()
	a.subs.Set([]model.Subscription{{ID: "s1", Name: "机场 A", URL: link}})
	a.page.Set("s1")
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("更新订阅"))
	tt.Frame()
	if n := logged(logs.Warning, "订阅「机场 A」更新失败：拉取订阅失败：Get \"https://a.example.com/…\": i/o timeout"); n != 1 {
		t.Errorf("recorded %d times: %q", n, logTexts())
	}
	for _, e := range logs.Default().Entries() {
		if strings.Contains(e.Text, secret) {
			t.Errorf("the token is in the log: %s", e.Text)
		}
	}
}

// With more entries than its page holds, the list shows the newest, and
// goes on showing the newest as more are recorded: a log is read from its
// end.
func TestLogShowsTheNewest(t *testing.T) {
	_, undo := fakes()
	defer undo()
	defer freshLog()()
	a := newApp()
	tt := tester(a)
	defer tt.Close()

	for i := range 200 {
		logs.Infof("第 %03d 条", i)
	}
	must(t, tt.Click("日志"))
	tt.Frame()
	if !tt.HasExactText("第 199 条") || tt.HasExactText("第 000 条") {
		t.Fatalf("opened on %q", tt.Texts())
	}
	for i := 200; i < 260; i++ {
		logs.Infof("第 %03d 条", i)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasExactText("第 259 条") {
		t.Errorf("more recorded, the page shows %q", tt.Texts())
	}
}

// The log is written to enet.log in the system's directory for logs, a
// line an entry, which is the directory the page's folder button opens.
func TestLogFile(t *testing.T) {
	defer freshLog()()
	defer swap(&logEcho, io.Discard)()
	dir := t.TempDir()
	mygo.App.SetPath(mygo.PathLogs, dir)
	defer mygo.App.SetPath(mygo.PathLogs, "")
	a := newApp()
	closeLog := a.openLog()
	logs.Infof("端口 20001 已开启")
	logs.Debugf("below the level: not written")
	closeLog()
	logs.Infof("after it closed: not written")

	b, err := os.ReadFile(filepath.Join(dir, "enet.log"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 1 || !strings.HasSuffix(lines[0], `level=info msg="端口 20001 已开启"`) {
		t.Errorf("the file holds %q", lines)
	}
	if a.logDir != dir {
		t.Errorf("the folder button would open %q, the file is in %q", a.logDir, dir)
	}
}
