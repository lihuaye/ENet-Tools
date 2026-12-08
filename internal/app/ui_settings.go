package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"enet-tools/internal/logs"
	"enet-tools/internal/model"
	"enet-tools/internal/ports"
)

var appearances = []string{"system", "light", "dark"}

// Whether the system starts the app as the user logs in: the system keeps
// it (macOS's login items, Windows' Run entries, an autostart entry on
// Linux), not the settings' file. Variables, which tests swap.
var (
	openAtLogin    = func() bool { return mygo.App.OpenAtLogin() }
	setOpenAtLogin = func(on bool) error { return mygo.App.SetOpenAtLogin(on) }
)

// The settings page is groups of cards: a heading, and under it a card
// with a row for each setting, what it sets at the row's start and its
// control at the end, where the controls of a card line up.
var (
	groupTitle = s.Of(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(pal.text), s.Padding(0, 4, 6))
	groupCard  = s.Of(s.Width(s.Fill), s.Radius(10), s.Background(pal.well))
	cardRule   = s.Of(s.Height(1), s.MarginX(14), s.Background(pal.line))
	cardRow    = s.Of(s.Width(s.Fill), s.MinHeight(44), s.Padding(9, 14), s.Gap(16), s.Align(s.Center))
)

// group is a heading over a card of rows, a line between one row and the
// next. A row that is nil is left out: some settings are for one system.
func group(title string, rows ...func()) {
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Text(title).Style(groupTitle)
		ui.Column().Style(groupCard).Children(func() {
			first := true
			for _, row := range rows {
				if row == nil {
					continue
				}
				if !first {
					ui.Box().Style(cardRule)
				}
				first = false
				row()
			}
		})
	})
}

// setting is a row of a card: what it sets, under that what that means
// (note, "" for none) and what is wrong with what was typed (fail, nil for
// a setting that cannot be wrong), and its control at the row's end.
func setting(title, note string, fail func() string, control func()) func() {
	var showNote func()
	if note != "" {
		showNote = func() { ui.Text(note).Style(noteText) }
	}
	return settingRow(title, showNote, fail, control)
}

// liveSetting is a setting whose note follows what it reads.
func liveSetting(title string, note func() string, control func()) func() {
	return settingRow(title, func() { ui.Text(note).Style(noteText) }, nil, control)
}

// settingRow is a setting's row: showNote, nil for none, makes what is
// under the title.
func settingRow(title string, showNote func(), fail func() string, control func()) func() {
	return func() {
		ui.Row().Style(cardRow).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(title).Style(s.TextColor(pal.text))
				if showNote != nil {
					showNote()
				}
				if fail != nil {
					ui.Show(func() bool { return fail() != "" }, func() { ui.Text(fail).Style(rowError) })
				}
			})
			ui.Row().Style(s.NoShrink(true), s.Gap(8), s.Align(s.Center)).Children(control)
		})
	}
}

// folder is a row that says where files are kept, with a button that
// shows the place in the system's file manager.
func folder(title, dir, note, button string) func() {
	return func() {
		ui.Row().Style(cardRow).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(title).Style(s.TextColor(pal.text))
				ui.Text(dir).Style(addrText, s.SingleLine(false)).Selectable()
				if note != "" {
					ui.Text(note).Style(noteText)
				}
			})
			ui.Button("打开目录").Label(button).Style(s.NoShrink(true)).OnClick(func() { showFolder(dir) })
		})
	}
}

// showFolder shows dir in the system's file manager, or says why not.
func showFolder(dir string) {
	if err := openFolder(dir); err != nil {
		ui.Current().Toast("打不开目录：" + err.Error())
	}
}

// settingsPage changes the settings as they are edited: each valid change
// is saved at once, and one that is not says why under its name.
func (a *app) settingsPage() {
	st := a.settings.Peek()
	from, to := ui.NewSignal(strconv.Itoa(st.PortFrom)), ui.NewSignal(strconv.Itoa(st.PortTo))
	typ := ui.NewSignal(max(0, indexType(st.DefaultType)))
	udp := ui.NewSignal(st.DefaultUDP)
	auto := ui.NewSignal(st.Autostart)
	look := ui.NewSignal(max(0, indexOfString(appearances, st.Appearance)))
	trayDown, trayUp := ui.NewSignal(st.TrayDown), ui.NewSignal(st.TrayUp)
	testURL := ui.NewSignal(st.TestURL)
	login := ui.NewSignal(openAtLogin())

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
	ui.Watch(udp.Get, func(v, _ bool) { set(func(s *model.Settings) { s.DefaultUDP = v }) })
	ui.Watch(auto.Get, func(v, _ bool) { set(func(s *model.Settings) { s.Autostart = v }) })
	ui.Watch(look.Get, func(v, _ int) { set(func(s *model.Settings) { s.Appearance = appearances[v] }) })
	ui.Watch(trayDown.Get, func(v, _ bool) { set(func(s *model.Settings) { s.TrayDown = v }) })
	ui.Watch(trayUp.Get, func(v, _ bool) { set(func(s *model.Settings) { s.TrayUp = v }) })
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
	// The system may refuse, as it does an app that is not installed: the
	// switch goes back to what the system has, and says why.
	ui.Watch(login.Get, func(on, _ bool) {
		if on == openAtLogin() {
			return
		}
		if err := setOpenAtLogin(on); err != nil {
			logs.Warnf("登录时启动没有设置成功：%v", err)
			ui.Current().Toast("登录时启动没有设置成功：" + err.Error())
			login.Set(!on)
		}
	})

	toggle := func(on *ui.Signal[bool], name string) func() {
		return func() { ui.Switch(on, "").Label(name) }
	}
	defaultURL := model.DefaultSettings().TestURL
	version := mygo.App.Version()
	versionNote := ""
	switch {
	case version == "":
		version = "开发版"
	case !a.updates:
		versionNote = "这个安装方式不能自动更新（由软件包管理器安装，或安装位置不可写），新版本请到 GitHub 的 Releases 页面下载。"
	}
	var updates func()
	if a.updates {
		updates = a.updateSettings()
	}
	// Rows for one system, or for an app that keeps files, are nil elsewhere.
	var trayDownRow, trayUpRow, logFolder, dataFolder func()
	if trayTitled {
		trayDownRow = setting("显示下载速度", "所有端口加起来的下载速度，显示在菜单栏图标旁。", nil, toggle(trayDown, "显示下载速度"))
		trayUpRow = setting("显示上传速度", "所有端口加起来的上传速度。", nil, toggle(trayUp, "显示上传速度"))
	}
	if a.logDir != "" {
		logFolder = folder("日志文件", a.logDir, "", "打开日志目录")
	}
	if a.store != nil {
		dataFolder = folder("数据目录", a.store.Dir, "节点、端口和设置以 JSON 文件保存在这里，每个文件都保留上一次的备份（.bak）。", "打开数据目录")
	}

	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Padding(8, 32, 32, 20), s.Gap(20), s.MaxWidth(760)).Children(func() {
			group("通用",
				setting("登录时启动 "+mygo.App.Name(), "登录后自动启动，只待在"+trayPlace+"，不打开窗口。", nil, toggle(login, "登录时启动")),
				setting("启动时自动开启端口", "关掉后，打开程序时所有端口都是停止的，需要手动开启；为安装更新而重新启动时，原来开着的端口照样开启。", nil, toggle(auto, "启动时自动开启端口")),
				setting("外观", "", nil, func() {
					ui.Segmented(look, "跟随系统", "浅色", "深色").Label("外观")
				}),
			)
			if trayTitled {
				group("菜单栏", trayDownRow, trayUpRow)
			}
			group("端口",
				setting("自动分配范围", "转为代理时，从这个范围里找第一个空闲端口。已经分配的端口不受影响。", rangeError, func() {
					ui.TextInput(from).Style(s.Width(84)).Label("起始端口")
					ui.Text("到").Style(noteText)
					ui.TextInput(to).Style(s.Width(84)).Label("结束端口")
				}),
				setting("默认类型", "Mixed 同时支持 SOCKS5 和 HTTP，一般选它。", nil, func() {
					ui.Segmented(typ, "Mixed", "SOCKS5", "HTTP").Label("默认代理类型")
				}),
				setting("默认转发 UDP", "新端口是否也转发 UDP（如浏览器的 WebRTC），创建时可以更改；已有的端口不受影响。", nil, toggle(udp, "默认转发 UDP")),
			)
			group("测速",
				setting("测速地址", "测速时经节点请求这个地址，计算从连接到收到回应的时间。", urlError, func() {
					ui.TextInput(testURL).Style(s.Width(300)).Label("测速地址")
					ui.Button("恢复默认").Label("恢复默认测速地址").
						Disabled(func() bool { return strings.TrimSpace(testURL.Get()) == defaultURL }).
						OnClick(func() { testURL.Set(defaultURL) })
				}),
			)
			group("日志",
				setting("记录级别", "只记录这个级别和比它更严重的日志，和 Mihomo 的 log-level 一样。", nil, func() {
					a.levelSelect().Style(s.MinWidth(96))
				}),
				logFolder,
			)
			if dataFolder != nil {
				group("数据", dataFolder)
			}
			if updates != nil {
				updates()
			}
			group("关于",
				setting("版本", versionNote, nil, func() {
					ui.Text(version).Style(noteText, s.FontFeatures("tnum")).Selectable()
					if a.updates {
						ui.Button("检查更新").OnClick(func() { checkForUpdates() })
					}
				}),
			)
		})
	})
}

// updateSettings is the group of the update plugin's choices, kept in its
// own file: whether the app checks for new versions, and whether it
// installs them without asking. They follow the update window, which
// offers the second too.
func (a *app) updateSettings() func() {
	checks, downloads := ui.NewSignal(updateChecks()), ui.NewSignal(updateDownloads())
	ui.Watch(checks.Get, func(on, _ bool) {
		if on != updateChecks() {
			setUpdateChecks(on)
		}
	})
	ui.Watch(downloads.Get, func(on, _ bool) {
		if on != updateDownloads() {
			setUpdateDownloads(on)
		}
	})
	ui.Watch(a.updaterRev.Get, func(int, int) {
		checks.Set(updateChecks())
		downloads.Set(updateDownloads())
	})
	return func() {
		group("更新",
			liveSetting("自动检查更新", a.lastChecked, func() {
				ui.Switch(checks, "").Label("自动检查更新")
			}),
			setting("自动下载并安装", "在后台下载新版本，下次打开程序时生效；不再每次询问。", nil, func() {
				ui.Switch(downloads, "").Label("自动下载并安装").Disabled(func() bool { return !checks.Get() })
			}),
		)
	}
}

func indexOfString(xs []string, x string) int {
	for i, v := range xs {
		if v == x {
			return i
		}
	}
	return -1
}
