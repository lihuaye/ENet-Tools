package app

import (
	_ "embed"

	"github.com/egoist/mygo"

	"enet-tools/internal/logs"
)

// trayIcon is the app's globe with its E, black on clear: macOS tints it
// for the menu bar. icon/build.sh renders it from icon/tray.svg.
//
//go:embed resources/tray.png
var trayIcon []byte

// keepInTray keeps the app in the menu bar (the notification area on
// Windows) with its window closed: the ports a browser profile uses go on
// working. Closing the window hides it; the tray's menu, the Dock's icon
// or starting the app again brings it back, and the menu quits.
func (a *app) keepInTray() {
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
	_, err := mygo.NewTray(mygo.TrayOptions{
		Icon:           trayIcon,
		IconIsTemplate: true,
		ToolTip:        "ENet Tools",
		Menu: mygo.NewMenu([]*mygo.MenuItem{
			{Label: "打开 ENet Tools", Click: func(*mygo.MenuItem, *mygo.Window) { a.show() }},
			mygo.Separator(),
			{Label: "退出 ENet Tools", Role: mygo.RoleQuit},
		}),
	})
	if err != nil {
		// Without a tray, closing the window would leave no way back.
		logs.Warnf("托盘图标无法显示，关闭窗口时不再隐藏到托盘：%v", err)
		off()
	}
}

// show brings the window back and to the front.
func (a *app) show() {
	if a.win != nil {
		a.win.Show()
		a.win.Focus()
	}
}
