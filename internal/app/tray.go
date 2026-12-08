package app

import (
	_ "embed"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"enet-tools/internal/logs"
	"enet-tools/internal/model"
)

// trayIcon is the app's globe with its E, black on clear: macOS tints it
// for the menu bar. icon/build.sh renders it from icon/tray.svg.
//
//go:embed resources/tray.png
var trayIcon []byte

// trayTitled reports a tray that shows words beside its icon: macOS's menu
// bar. The notification areas of Windows and Linux show the icon alone.
var trayTitled = runtime.GOOS == "darwin"

// trayPlace is what the system calls where the tray's icon is.
var trayPlace = func() string {
	if runtime.GOOS == "darwin" {
		return "菜单栏"
	}
	return "托盘"
}()

// keepInTray keeps the app in the menu bar (the notification area on
// Windows) with its window closed: the ports a browser profile uses go on
// working. Closing the window hides it, and takes the app out of the Dock
// (dockFollowsWindows); the tray's menu or starting the app again brings
// it back, and the menu quits. It reports whether there is a tray: a
// system may have none to give.
func (a *app) keepInTray() bool {
	quitting := false // OnBeforeQuit and OnClose run on the main thread
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { quitting = true })
	off := a.win.OnClose(func(e *mygo.CloseEvent) {
		if !quitting {
			e.PreventDefault()
			a.win.Hide()
		}
	})
	mygo.App.OnActivate(func(visible bool) {
		if !visible {
			a.show()
		}
	})
	// The view draws the menu and it may have drawn one already. Before it
	// has, the menu is the two things a tray must do.
	menu := a.trayItems
	if menu == nil {
		menu = []*mygo.MenuItem{
			{Label: "显示主窗口", Click: func(*mygo.MenuItem, *mygo.Window) { a.show() }},
			mygo.Separator(),
			{Label: "退出 ENet Tools", Role: mygo.RoleQuit},
		}
	}
	t, err := mygo.NewTray(mygo.TrayOptions{
		Icon:           trayIcon,
		IconIsTemplate: true,
		Title:          a.trayTitle,
		// A speed keeps its width as its digits change.
		MonospacedTitle: true,
		ToolTip:         "ENet Tools",
		Menu:            mygo.NewMenu(menu),
	})
	if err != nil {
		// Without a tray, closing the window would leave no way back.
		logs.Warnf("托盘图标无法显示，关闭窗口时不再隐藏到托盘：%v", err)
		off()
		return false
	}
	a.tray = t
	// Only with a tray: it is the way back to a window that left the Dock.
	if runtime.GOOS == "darwin" {
		dockFollowsWindows()
	}
	return true
}

// dockFollowsWindows keeps the app in the Dock while one of its windows
// shows, and takes it out with the last of them, as apps of the menu bar
// do: out of the Dock, the app is out of the app switcher too, and its
// icon in the menu bar is what is left of it. The update window counts as
// the main one does, and so does a minimized window, which the Dock holds.
// On macOS only: elsewhere a hidden window is already off the taskbar.
func dockFollowsWindows() {
	follow := func(w *mygo.Window) {
		w.OnShow(syncDock)
		w.OnHide(syncDock)
		w.OnClosed(syncDock)
	}
	for _, w := range mygo.Windows() {
		follow(w)
	}
	mygo.App.OnWindowCreated(func(w *mygo.Window) {
		follow(w)
		// A window is made to be shown, as the update window is: the app
		// is in the Dock before it shows, and out of it again should the
		// window close unseen.
		intoDock()
	})
	syncDock()
}

// intoDock puts the app in the Dock ahead of a window that is about to
// show. Not as the window shows: showing makes the app the active one, and
// an app that turns regular while it is active is not given the menu bar,
// which goes on showing the menus of the app before it. An app in the Dock
// is left alone: MyGo brings an app to the front as it puts it there. Main
// thread only.
func intoDock() {
	if mygo.App.ActivationPolicy() != mygo.ActivationPolicyRegular {
		mygo.App.Dock.Show()
	}
}

// syncDock puts the app in the Dock if a window shows and takes it out if
// none does. Main thread only.
func syncDock() {
	if slices.ContainsFunc(mygo.Windows(), (*mygo.Window).IsVisible) {
		intoDock()
	} else if mygo.App.ActivationPolicy() == mygo.ActivationPolicyRegular {
		mygo.App.Dock.Hide()
	}
}

// show brings the window back and to the front.
func (a *app) show() {
	if a.win != nil {
		intoDock()
		a.win.Show()
		a.win.Focus()
	}
}

// showTray has the tray show a menu and the words beside its icon. It is
// the effect of the view's that follows the ports; under tests, which have
// no tray, the menu is kept all the same, to be chosen from.
//
// The tray is given a new menu each time, which a menu that is open does
// not show: it says what the ports carried as it was opened. Its items
// could take the new numbers in place (MenuItem.SetSubtitle, SetBadge),
// and an open menu would follow them, but for what that does on macOS
// with MyGo v1.0.0-beta.5: at the first such change every row of the open
// menu loses the line under its name, and keeps the room for it.
func (a *app) showTray(items []*mygo.MenuItem, title string) {
	a.trayItems = items
	if a.tray != nil {
		a.tray.SetMenu(mygo.NewMenu(items))
	}
	if title != a.trayTitle {
		a.trayTitle = title
		if a.tray != nil {
			a.tray.SetTitle(title)
		}
	}
}

// traySpeed is the words beside the tray's icon: what the ports download
// and what they upload, all together, each while the settings ask for it,
// written briefly. Read in a binding.
func (a *app) traySpeed() string {
	st := a.settings.Get()
	if !trayTitled || !st.TrayDown && !st.TrayUp {
		return ""
	}
	sum := total(a.activity.Get())
	var words []string
	if st.TrayDown {
		words = append(words, "↓"+brief(sum.down))
	}
	if st.TrayUp {
		words = append(words, "↑"+brief(sum.up))
	}
	return strings.Join(words, " ")
}

// trayListed is the most ports the tray's menu lists itself. With more it
// lists those that need fixing and keeps them all in a submenu: a menu
// longer than the screen scrolls, and hides what it is for.
const trayListed = 20

// trayMenu is the tray's menu, of the ports as they are: the window, each
// port with what it carries, all of them at once, and the way out. Read in
// a binding, which makes it again as the ports change.
func (a *app) trayMenu() []*mygo.MenuItem {
	ms := a.sortedMappings()
	stopped, started := false, false
	for _, m := range ms {
		stopped, started = stopped || !m.Enabled, started || m.Enabled
	}
	items := []*mygo.MenuItem{
		{Label: "显示主窗口", Click: func(*mygo.MenuItem, *mygo.Window) { a.show() }},
		mygo.Separator(),
	}
	items = append(items, a.trayPorts(ms)...)
	items = append(items,
		mygo.Separator(),
		&mygo.MenuItem{Label: "全部启动", Disabled: !stopped, Click: a.fromTray(func() { a.setEnabled(true) })},
		&mygo.MenuItem{Label: "全部停止", Disabled: !started, Click: a.fromTray(func() { a.setEnabled(false) })},
		mygo.Separator(),
		&mygo.MenuItem{Label: "设置…", Click: a.inWindow(func() { a.page.Set("settings") })},
		&mygo.MenuItem{Label: "日志", Click: a.inWindow(func() { a.page.Set("logs") })},
	)
	if a.updates {
		// The update window opens on its own, the main window left as it is.
		items = append(items, &mygo.MenuItem{Label: "检查更新…", Click: func(*mygo.MenuItem, *mygo.Window) { checkForUpdates() }})
	}
	return append(items,
		mygo.Separator(),
		&mygo.MenuItem{Label: "退出 ENet Tools", Role: mygo.RoleQuit},
	)
}

// trayPorts is the menu's part about the ports: a heading that counts them,
// then a row for each, by port.
func (a *app) trayPorts(ms []model.Mapping) []*mygo.MenuItem {
	if len(ms) == 0 {
		return []*mygo.MenuItem{{Label: "还没有端口", Disabled: true}}
	}
	act := a.activity.Get()
	on := 0
	var rows, troubled []*mygo.MenuItem
	for _, m := range ms {
		st, _ := a.state(m)
		rows = append(rows, a.trayPort(m, st, act[m.Port]))
		switch st {
		case stateOn:
			on++
		case stateBusy, stateMissing, stateFailed:
			// A row of its own: an item belongs to one menu.
			troubled = append(troubled, a.trayPort(m, st, act[m.Port]))
		}
	}
	items := []*mygo.MenuItem{{
		Label:    "端口映射",
		Subtitle: total(act).note(),
		Badge:    fmt.Sprintf("%d/%d 在线", on, len(ms)),
		Disabled: true,
	}}
	if len(rows) <= trayListed {
		return append(items, rows...)
	}
	items = append(items, troubled...)
	return append(items, &mygo.MenuItem{Label: "全部端口", Badge: fmt.Sprint(len(rows)), Submenu: rows})
}

// trayNameMost is the most of a node's name a row shows: names run long,
// and the menu is as wide as its longest row.
const trayNameMost = 28

// trayPort is a port's row: its light, its node, what it carries or why it
// is not working under that, and its number at the row's end, where the
// numbers of all the rows line up. What can be done with it is its submenu.
func (a *app) trayPort(m model.Mapping, st portState, v activity) *mygo.MenuItem {
	name := "（节点已不在订阅里）"
	if n, ok := findNode(a.nodes.Get(), m.NodeID); ok {
		name = n.Name
	}
	if r := []rune(name); len(r) > trayNameMost {
		name = string(r[:trayNameMost-1]) + "…"
	}
	row := &mygo.MenuItem{
		ID:      fmt.Sprintf("port-%d", m.Port),
		Label:   name,
		Badge:   fmt.Sprint(m.Port),
		Icon:    trayDots()[st],
		Submenu: a.trayPortMenu(m, st, v),
	}
	switch st {
	case stateOn:
		row.Subtitle = v.note()
	case stateBusy, stateMissing, stateFailed:
		row.Subtitle = stateText(st)
	}
	return row
}

// trayPortMenu is what a port's row opens: what it is and carries, to read,
// then what the ports page does with it, but removing it, which is done
// where it can be undone by looking.
func (a *app) trayPortMenu(m model.Mapping, st portState, v activity) []*mygo.MenuItem {
	told := func(label, value string) *mygo.MenuItem {
		return &mygo.MenuItem{Label: label, Badge: value, Disabled: true}
	}
	// The address without its password: a menu is read over a shoulder.
	// Copying it gives the whole of it.
	bare := m
	bare.Auth = nil
	items := []*mygo.MenuItem{told(proxyURL(bare), "")}
	switch st {
	case stateOn:
		items = append(items, told("连接", fmt.Sprint(v.conns)), told("下载", speed(v.down)), told("上传", speed(v.up)))
		if e, ok := a.exits.Get()[m.Port]; ok && e.err == nil {
			items = append(items, told("出口", e.where()))
		}
	case stateBusy, stateMissing, stateFailed:
		items = append(items, told(stateText(st), ""))
	}
	items = append(items, mygo.Separator(),
		&mygo.MenuItem{Label: "复制代理地址", Click: a.fromTray(func() { copyURL(m) })})
	edit := a.inWindow(func() { a.editing.Set(m.Port) })
	switch st {
	case stateOn:
		items = append(items,
			&mygo.MenuItem{Label: "停止", Click: a.fromTray(func() { a.setEnabled(false, m.Port) })},
			&mygo.MenuItem{Label: "查询出口 IP", Disabled: a.exitChecking.Has(m.Port), Click: a.fromTray(func() { a.checkExits(m.Port) })})
	case stateOff:
		items = append(items, &mygo.MenuItem{Label: "启动", Click: a.fromTray(func() { a.setEnabled(true, m.Port) })})
	case stateBusy, stateFailed:
		items = append(items,
			&mygo.MenuItem{Label: "重试", Click: a.fromTray(a.retry)},
			&mygo.MenuItem{Label: "停止", Click: a.fromTray(func() { a.setEnabled(false, m.Port) })})
	case stateMissing:
		items = append(items, &mygo.MenuItem{Label: "更换节点…", Click: edit})
	}
	return append(items, mygo.Separator(), &mygo.MenuItem{Label: "修改…", Click: edit})
}

// fromTray makes a menu item do fn as a handler of the window's does: on
// the main thread, between frames, where signals change and a toast shows.
func (a *app) fromTray(fn func()) func(*mygo.MenuItem, *mygo.Window) {
	return func(*mygo.MenuItem, *mygo.Window) {
		if a.post != nil {
			a.post(fn)
		}
	}
}

// inWindow makes a menu item bring the window back and do fn in it.
func (a *app) inWindow(fn func()) func(*mygo.MenuItem, *mygo.Window) {
	do := a.fromTray(fn)
	return func(item *mygo.MenuItem, win *mygo.Window) {
		a.show()
		do(item, win)
	}
}

// trayDots are the lights before the menu's ports, by state, in the colors
// of the pills' lights: a menu draws no shapes, so they are pictures. One
// color each for a light menu and a dark one, which a picture cannot tell
// apart; a stopped port's is a ring, told from the others without color.
var trayDots = sync.OnceValue(func() map[portState]*mygo.MenuIcon {
	dot := func(shape string) *mygo.MenuIcon {
		svg, err := ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16">` + shape + `</svg>`))
		if err != nil {
			return nil
		}
		icon, err := mygo.NewMenuIconSVG(svg, false)
		if err != nil {
			return nil
		}
		return icon
	}
	filled := func(color string) *mygo.MenuIcon {
		return dot(`<circle cx="8" cy="8" r="4" fill="` + color + `"/>`)
	}
	bad := filled("#e0524a")
	return map[portState]*mygo.MenuIcon{
		stateOff:     dot(`<circle cx="8" cy="8" r="3.25" fill="none" stroke="#8b95a0" stroke-width="1.5"/>`),
		stateOn:      filled("#2aa866"),
		stateBusy:    bad,
		stateFailed:  bad,
		stateMissing: filled("#d48a1c"),
	}
})
