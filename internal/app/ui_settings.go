package app

import (
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"enet-tools/internal/model"
	"enet-tools/internal/ports"
)

var appearances = []string{"system", "light", "dark"}

// settingsPage changes the settings as they are edited: each valid change
// is saved at once, and one that is not says why beside it.
func (a *app) settingsPage() {
	st := a.settings.Peek()
	from, to := ui.NewSignal(strconv.Itoa(st.PortFrom)), ui.NewSignal(strconv.Itoa(st.PortTo))
	typ := ui.NewSignal(max(0, indexType(st.DefaultType)))
	auto := ui.NewSignal(st.Autostart)
	look := ui.NewSignal(max(0, indexOfString(appearances, st.Appearance)))
	testURL := ui.NewSignal(st.TestURL)

	set := func(change func(*model.Settings)) {
		v := a.settings.Peek()
		change(&v)
		if v == a.settings.Peek() {
			return
		}
		a.settings.Set(v)
		a.saveSettings()
	}
	rangeError := func() string {
		f, err1 := strconv.Atoi(strings.TrimSpace(from.Get()))
		t, err2 := strconv.Atoi(strings.TrimSpace(to.Get()))
		switch {
		case err1 != nil || err2 != nil:
			return "请输入端口号"
		case f < ports.Min || t > ports.Max:
			return fmt.Sprintf("端口需在 %d–%d 之间", ports.Min, ports.Max)
		case f > t:
			return "起始端口不能大于结束端口"
		}
		return ""
	}
	ui.Watch(func() [2]string { return [2]string{from.Get(), to.Get()} }, func(v, _ [2]string) {
		if ui.Untrack(rangeError) != "" {
			return
		}
		f, _ := strconv.Atoi(strings.TrimSpace(v[0]))
		t, _ := strconv.Atoi(strings.TrimSpace(v[1]))
		set(func(s *model.Settings) { s.PortFrom, s.PortTo = f, t })
	})
	ui.Watch(typ.Get, func(v, _ int) { set(func(s *model.Settings) { s.DefaultType = proxyTypes[v] }) })
	ui.Watch(auto.Get, func(v, _ bool) { set(func(s *model.Settings) { s.Autostart = v }) })
	ui.Watch(look.Get, func(v, _ int) { set(func(s *model.Settings) { s.Appearance = appearances[v] }) })
	urlError := func() string {
		if !isURL(testURL.Get()) {
			return "请输入 http:// 或 https:// 开头的地址"
		}
		return ""
	}
	ui.Watch(testURL.Get, func(v, _ string) {
		if isURL(v) {
			set(func(s *model.Settings) { s.TestURL = strings.TrimSpace(v) })
		}
	})

	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Padding(12, 32, 32, 20), s.Gap(16), s.MaxWidth(640)).Children(func() {
			ui.Form(func() {
				ui.Field("自动分配端口", func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.TextInput(from).Style(s.Width(96)).Label("起始端口")
						ui.Text("到").Style(noteText)
						ui.TextInput(to).Style(s.Width(96)).Label("结束端口")
					})
				}).Description("转为代理时，从这个范围里找第一个空闲端口。已经分配的端口不受影响。").Error(rangeError)
				ui.Field("默认类型", func() {
					ui.Segmented(typ, "Mixed", "SOCKS5", "HTTP").Label("默认代理类型").Style(s.AlignSelf(s.Start))
				})
				ui.Field("测速地址", func() {
					ui.TextInput(testURL).Style(s.Width(360)).Label("测速地址")
				}).Description("测速时经节点请求这个地址，计算从连接到收到回应的时间。").Error(urlError)
				ui.Field("启动时", func() {
					ui.Switch(auto, "自动开启上次在运行的端口")
				}).Description("关掉后，打开程序时所有端口都是停止的，需要手动开启。")
				ui.Field("外观", func() {
					ui.Segmented(look, "跟随系统", "浅色", "深色").Label("外观").Style(s.AlignSelf(s.Start))
				})
				if a.store != nil {
					ui.Field("数据目录", func() {
						ui.Text(a.store.Dir).Style(addrText, s.SingleLine(false)).Selectable()
					}).Description("节点、端口和设置以 JSON 文件保存在这里，每个文件都保留上一次的备份（.bak）。")
				}
			})
		})
	})
}

func indexOfString(xs []string, x string) int {
	for i, v := range xs {
		if v == x {
			return i
		}
	}
	return -1
}
