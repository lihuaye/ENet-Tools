package app

import (
	"errors"
	"testing"

	"enet-tools/internal/logs"
	"enet-tools/internal/model"
)

// The switch asks the system to start the app at login, and shows what the
// system has: one the system refuses goes back, and says why.
func TestOpenAtLoginSetting(t *testing.T) {
	_, undo := fakes()
	defer undo()
	a := newApp()
	a.page.Set("settings")
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("登录时启动"))
	tt.Frame()
	if !openAtLogin() || !tt.Checked("登录时启动") {
		t.Fatalf("turned on: the system has %v, the switch %v", openAtLogin(), tt.Checked("登录时启动"))
	}
	defer swap(&setOpenAtLogin, func(bool) error { return errors.New("应用不在应用程序文件夹里") })()
	must(t, tt.Click("登录时启动"))
	tt.Frame()
	if !openAtLogin() || !tt.Checked("登录时启动") || !tt.HasText("应用不在应用程序文件夹里") {
		t.Errorf("refused: the system has %v, the switch %v, said %q", openAtLogin(), tt.Checked("登录时启动"), tt.Texts())
	}
}

// 恢复默认 puts the test address back to the one the app starts with, and
// is not offered while it is that one.
func TestRestoreTestURL(t *testing.T) {
	_, undo := fakes()
	defer undo()
	a := newApp()
	a.page.Set("settings")
	tt := tester(a)
	defer tt.Close()
	def := model.DefaultSettings().TestURL

	if err := tt.Click("恢复默认测速地址"); err == nil && a.settings.Peek().TestURL != def {
		t.Fatal("恢复默认 changed an address that was the default")
	}
	must(t, tt.Click("测速地址"))
	tt.Command("selectAll")
	tt.Type("https://example.com/ping")
	if got := a.settings.Peek().TestURL; got != "https://example.com/ping" {
		t.Fatalf("typed address not kept: %q", got)
	}
	must(t, tt.Click("恢复默认测速地址"))
	tt.Frame()
	if got := a.settings.Peek().TestURL; got != def {
		t.Errorf("after 恢复默认: %q; want %q", got, def)
	}
}

// The level chosen on the settings page is the log's level, the one the
// log page's select shows and changes.
func TestLogLevelInSettings(t *testing.T) {
	_, undo := fakes()
	defer undo()
	defer freshLog()()
	a := newApp()
	a.page.Set("settings")
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("日志级别"))
	must(t, tt.Click("警告"))
	if a.settings.Peek().LogLevel != "warning" || logs.Default().Level() != logs.Warning {
		t.Errorf("settings %q, the log at %s", a.settings.Peek().LogLevel, logs.Default().Level())
	}
}

// The settings page's button shows the log's directory in the system's
// file manager.
func TestSettingsOpensLogFolder(t *testing.T) {
	_, undo := fakes()
	defer undo()
	var opened []string
	defer swap(&openFolder, func(dir string) error { opened = append(opened, dir); return nil })()
	a := newApp()
	a.logDir = "/logs/of/the/app"
	a.page.Set("settings")
	tt := tester(a)
	defer tt.Close()

	must(t, tt.Click("打开日志目录"))
	if len(opened) != 1 || opened[0] != a.logDir {
		t.Errorf("opened %q; want %q", opened, a.logDir)
	}
}
