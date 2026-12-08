package app

import (
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"enet-tools/internal/logs"
)

// The log page: the log's last entries, the newest at the foot, which the
// list keeps in view while it shows it. The level in the top bar is
// Mihomo's log-level: the least that is recorded, here and in the file.

var logColumns = []ui.TableColumn{
	{Title: "时间", ID: "time", Width: 128},
	{Title: "级别", ID: "level", Width: 64},
	{Title: "内容", ID: "text", MinWidth: 240},
}

var logText = s.Of(s.FontSize(12.5), s.TextColor(pal.text), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))

// levelNames are the levels as the page calls them, in logs.Levels' order.
var levelNames = []string{"调试", "信息", "警告", "错误", "静默"}

func levelName(l logs.Level) string {
	if int(l) >= 0 && int(l) < len(levelNames) {
		return levelNames[l]
	}
	return l.String()
}

// levelInk is a level's color: what went wrong in red, what may have in
// amber, the rest quiet. The word beside it says the same.
func levelInk(l logs.Level) s.Color {
	switch l {
	case logs.Error:
		return pal.err
	case logs.Warning:
		return pal.warn
	case logs.Debug:
		return pal.faint
	}
	return pal.sub
}

// openFolder shows a directory in the system's file manager; tests swap it.
var openFolder = func(dir string) error { return mygo.Shell.OpenPath(dir) }

// logLevel is the least level recorded, read in a binding.
func (a *app) logLevel() logs.Level { return logs.ParseLevel(a.settings.Get().LogLevel) }

// setLogLevel sets the least level recorded from now on, and keeps it.
// Settings that name no level, saved before there was a log, are at info
// already: showing them their level is no change to save.
func (a *app) setLogLevel(l logs.Level) {
	logs.Default().SetLevel(l)
	st := a.settings.Peek()
	if logs.ParseLevel(st.LogLevel) == l {
		return
	}
	st.LogLevel = l.String()
	a.settings.Set(st)
	a.saveSettings()
}

// followLog keeps logLines in step with the log while its page shows.
// Whoever records an entry, on any goroutine, has the list read again on
// the main thread, once for all the entries recorded before it gets there:
// a browser opening makes hundreds in a moment. Away from the page nothing
// is read; coming to it reads what was recorded meanwhile.
func (a *app) followLog() {
	c := ui.Current()
	var shown, asked atomic.Bool
	read := func() {
		asked.Store(false)
		a.logLines.Set(logs.Default().Entries())
	}
	ui.OnCleanup(logs.Default().OnChange(func() {
		if shown.Load() && asked.CompareAndSwap(false, true) {
			c.Post(read)
		}
	}))
	ui.Watch(func() bool { return a.page.Get() == "logs" }, func(on, _ bool) {
		shown.Store(on)
		if on {
			read()
		}
	})
}

// logRows are the entries the page lists: those at the level set or above
// that the search lets through, by what they say, their level or their
// time.
func (a *app) logRows() []logs.Entry {
	q, least := strings.ToLower(strings.TrimSpace(a.query.Get())), a.logLevel()
	var out []logs.Entry
	for _, e := range a.logLines.Get() {
		if e.Level < least {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(logTime(e)+" "+levelName(e.Level)+" "+e.Level.String()+" "+e.Text), q) {
			continue
		}
		out = append(out, e)
	}
	return out
}

func logTime(e logs.Entry) string { return e.Time.Format("01-02 15:04:05") }

func (a *app) logsPage() {
	tbl := ui.Table(a.logRows, func(e logs.Entry) uint64 { return e.Seq }, logColumns, func(e logs.Entry, col int) {
		switch logColumns[col].ID {
		case "time":
			ui.Text(logTime(e)).Style(addrText)
		case "level":
			ui.Text(levelName(e.Level)).Style(s.FontSize(12.5), s.TextColor(levelInk(e.Level)), s.NoWrap(true))
		case "text":
			ui.Text(e.Text).Style(logText).TooltipTruncated()
		}
	}).CellMenu(func(m *ui.Menu, e logs.Entry, _ int) {
		m.Item("复制这一行").OnClick(func() {
			c := ui.Current()
			c.WriteClipboard(e.Line())
			c.Toast("已复制")
		})
	}).RowHeight(30).Label("日志").Style(s.Grow(1))
	tbl.Rows.RowStyle(s.Of(s.Hover(s.Background(pal.rowHover)), fadeColors)).FollowEnd()
	a.logsEmpty()
}

// logsEmpty fills the table's body when it lists no entry, and says which
// of the three reasons it is.
func (a *app) logsEmpty() {
	ui.Show(func() bool { return len(a.logRows()) == 0 }, func() {
		ui.Column().Style(overBody, emptyStyle).Children(func() {
			ui.Dynamic(func() {
				switch q := a.query.Get(); {
				case a.logLevel() == logs.Silent:
					emptyState("日志已关闭", "级别是「静默」时不记录任何内容，日志文件也不再写入。", func() {
						ui.Button("改为「信息」").OnClick(func() { a.setLogLevel(logs.Info) })
					})
				case q != "":
					emptyState(fmt.Sprintf("没有找到「%s」", q), "换个关键词，或者清除搜索。", func() {
						ui.Button("清除搜索").OnClick(func() { a.query.Set("") })
					})
				default:
					emptyState("还没有日志", "端口的开启和关闭、订阅的更新，以及经过端口的每一条连接，都会记录在这里。", func() {})
				}
			})
		})
	})
}

// levelSelect is the select of the least level recorded, which the log
// page's bar and the settings both show. It holds the level's name; the
// settings hold the level, which the empty page's button changes too, and
// each of the two selects for the other.
func (a *app) levelSelect() ui.Element {
	name := ui.NewSignal(levelName(logs.ParseLevel(a.settings.Peek().LogLevel)))
	ui.Watch(func() string { return levelName(a.logLevel()) }, func(v, _ string) { name.Set(v) })
	ui.Watch(name.Get, func(v, _ string) {
		if i := indexOfString(levelNames, v); i >= 0 {
			a.setLogLevel(logs.Levels[i])
		}
	})
	return ui.Select(name, levelNames).Label("日志级别").
		Tooltip("只记录这个级别和比它更严重的日志，和 Mihomo 的 log-level 一样")
}

// logTools are the log page's tools in the top bar: the search, the level,
// and what to do with the list.
func (a *app) logTools() {
	ui.SearchField(a.query).Placeholder("搜索内容、端口或级别").Style(s.Width(240)).Label("搜索日志")
	ui.Spacer()
	ui.Text("级别").Style(noteText, s.NoWrap(true))
	a.levelSelect().Style(s.MinWidth(88), s.Height(30), s.MarginEnd(4))
	iconBtn(icCopy, "复制日志", "复制列表里的日志", a.copyLog)
	iconBtn(icEraser, "清空日志", "清空这里的列表，日志文件不受影响", logs.Default().Clear)
	if a.logDir != "" {
		iconBtn(icFolder, "打开日志目录", "打开日志文件所在的目录", func() { showFolder(a.logDir) })
	}
}

// copyLog puts the entries listed on the clipboard, a line each, as the
// file holds them.
func (a *app) copyLog() {
	rows := ui.Untrack(a.logRows)
	var b strings.Builder
	for _, e := range rows {
		b.WriteString(e.Line())
		b.WriteByte('\n')
	}
	c := ui.Current()
	if len(rows) == 0 {
		c.Toast("没有可复制的日志")
		return
	}
	c.WriteClipboard(b.String())
	c.Toast(fmt.Sprintf("已复制 %d 行日志", len(rows)))
}
