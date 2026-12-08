package app

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"

	"enet-tools/internal/logs"
	"enet-tools/internal/model"
)

// What the app asks of MyGo's update plugin, which tests swap: without the
// plugin in use, its functions panic.
var (
	updatesEnabled     = func() bool { return mygo.Updater.Enabled() }
	checkForUpdates    = updater.CheckForUpdates
	updateChecks       = updater.AutomaticChecks
	setUpdateChecks    = updater.SetAutomaticChecks
	updateDownloads    = updater.AutomaticDownloads
	setUpdateDownloads = updater.SetAutomaticDownloads
	lastUpdateCheck    = updater.LastCheck
	availableUpdate    = updater.AvailableVersion
)

// now is the time, which tests set.
var now = time.Now

// relaunchWithin is how soon after quitting for an update the app must
// start again for the ports to come back as they were: a relaunch takes
// seconds, a user who quit and comes back later gets what the settings say.
const relaunchWithin = time.Minute

// useUpdater has the app check GitHub's releases for a new version, ten
// seconds after it starts and then once a day, and offer it in MyGo's
// update window: its release notes, and buttons to install it, skip it or
// be reminded later. It must run before App.Run. An app that cannot update
// itself, as a development build or one a package manager installed, does
// without: the settings say so.
func (a *app) useUpdater() {
	if !updatesEnabled() {
		return
	}
	mygo.Use(updater.New(updater.Options{Language: "zh-Hans"}))
	a.updates = true
	// A check, or an answer in the update window, changes what the
	// settings show.
	updater.OnChange(func() { a.updaterRev.Set(a.updaterRev.Peek() + 1) })
	updater.OnInstalled(func() {
		a.updated = true
		logs.Infof("新版本 %s 已安装，重新启动后生效", availableUpdate())
	})
	// Relaunched into the new version, the app opens the ports that were
	// open, even without Autostart: browser profiles rely on them.
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		if a.updated && a.store != nil {
			if err := a.store.SaveRelaunch(now()); err != nil {
				logs.Warnf("没能记下为更新而退出：%v", err)
			}
		}
	})
}

// keepRunning reports whether the ports that were open when the app quit
// open again as it starts: with Autostart, or when it quit for an update at
// quitAt and starts again soon after.
func keepRunning(st model.Settings, quitAt, at time.Time) bool {
	if st.Autostart {
		return true
	}
	since := at.Sub(quitAt)
	return !quitAt.IsZero() && since >= 0 && since < relaunchWithin
}

// lastChecked says when the app last checked for updates. Read in a
// binding, which follows the update window's changes.
func (a *app) lastChecked() string {
	a.updaterRev.Get()
	t := lastUpdateCheck()
	if t.IsZero() {
		return "每天检查一次 GitHub 上有没有新版本。还没有检查过。"
	}
	return "每天检查一次 GitHub 上有没有新版本。上次检查：" + t.Local().Format("2006-01-02 15:04")
}
