package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"enet-tools/internal/model"
	"enet-tools/internal/store"
)

// fakeUpdater stands for MyGo's update plugin, which panics unless the app
// runs: the user's choices, and the checks asked for.
type fakeUpdater struct {
	checks, downloads bool
	asked             int
}

// useFakeUpdater has a updated through a fake plugin, until undone.
func useFakeUpdater(a *app) (*fakeUpdater, func()) {
	u := &fakeUpdater{checks: true}
	a.updates = true
	undo := []func(){
		swap(&checkForUpdates, func() { u.asked++ }),
		swap(&updateChecks, func() bool { return u.checks }),
		swap(&setUpdateChecks, func(on bool) { u.checks = on }),
		swap(&updateDownloads, func() bool { return u.downloads }),
		swap(&setUpdateDownloads, func(on bool) { u.downloads = on }),
		swap(&lastUpdateCheck, func() time.Time { return time.Time{} }),
	}
	return u, func() {
		for _, f := range undo {
			f()
		}
	}
}

// The settings' switches change the plugin's choices, and follow those the
// update window changes; with checks off nothing downloads. The settings'
// button and the tray's item check for updates.
func TestUpdateChoices(t *testing.T) {
	_, undo := fakes()
	defer undo()
	a := newApp()
	u, undoUpdater := useFakeUpdater(a)
	defer undoUpdater()
	a.page.Set("settings")
	tt := tester(a)
	defer tt.Close()
	// The updates are at the page's foot.
	tt.Scroll(ui.Point{X: 700, Y: 400}, 0, 4000)
	tt.Advance(time.Second)
	frame(t, tt, "settings-updates")

	must(t, tt.Click("自动下载并安装"))
	tt.Frame()
	if !u.downloads {
		t.Fatal("自动下载并安装 did not turn automatic downloads on")
	}
	must(t, tt.Click("自动检查更新"))
	tt.Frame()
	if u.checks {
		t.Fatal("自动检查更新 did not turn checks off")
	}
	must(t, tt.Click("自动下载并安装"))
	tt.Frame()
	if !u.downloads {
		t.Error("自动下载并安装 changed with checks off")
	}

	// The update window turns checks back on: the switch shows it, so a
	// click turns them off.
	u.checks = true
	a.updaterRev.Set(a.updaterRev.Peek() + 1)
	tt.Frame()
	must(t, tt.Click("自动检查更新"))
	tt.Frame()
	if u.checks {
		t.Error("the switch did not follow the update window")
	}

	must(t, tt.Click("检查更新"))
	chooseTray(t, tt, a, "检查更新…")
	if u.asked != 2 {
		t.Errorf("checks asked for: %d; want 2", u.asked)
	}
}

// Without Autostart, the ports that were open come back only when the app
// quit for an update a moment before it started again.
func TestPortsReopenAfterUpdate(t *testing.T) {
	at := time.Unix(1_000_000, 0)
	defer swap(&now, func() time.Time { return at })()
	for _, c := range []struct {
		name   string
		quitAt time.Time // zero: it did not quit for an update
		open   bool
	}{
		{"just updated", at.Add(-5 * time.Second), true},
		{"updated long ago", at.Add(-2 * relaunchWithin), false},
		{"not updated", time.Time{}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "data")
			s, err := store.Open(dir)
			must(t, err)
			st := model.DefaultSettings()
			st.Autostart = false
			must(t, s.SaveSettings(st))
			must(t, s.SaveMappings([]model.Mapping{{Port: 20001, Type: model.Mixed, NodeID: "a", Listen: loopback, Enabled: true}}))
			if !c.quitAt.IsZero() {
				must(t, s.SaveRelaunch(c.quitAt))
			}

			a := newApp()
			must(t, a.loadFrom(dir))
			if got := a.maps.Peek()[0].Enabled; got != c.open {
				t.Errorf("port enabled: %v; want %v", got, c.open)
			}
		})
	}
}
