// Package app is ENet Tools' application: its window, its views and the
// state they show, over the packages that do the work (engine, importer,
// ports, store).
package app

import (
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans" // MyGo's own strings in Chinese
	"github.com/egoist/mygo/ui"

	"enet-tools/internal/engine"
	"enet-tools/internal/logs"
	"enet-tools/internal/model"
	"enet-tools/internal/store"
)

// app is the application's state. What the views show lives in signals,
// which they bind to; work done off the main thread comes back through
// Context.Post.
type app struct {
	win *mygo.Window
	// store writes the data files; nil under tests, which write nothing.
	store *store.Store

	settings *ui.Signal[model.Settings]
	subs     *ui.Signal[[]model.Subscription]
	nodes    *ui.Signal[[]model.Node]
	maps     *ui.Signal[[]model.Mapping]
	// live holds each port the engine was asked to open: nil while it
	// listens, else what kept it from listening.
	live *ui.Signal[map[int]error]
	// running is the ports open, by port; only the main thread touches it.
	running map[int]runningPort
	// refreshing holds the subscriptions being fetched.
	refreshing *ui.Set[string]
	// delays are the nodes' last speed tests, by node, and testing the
	// nodes being tested; udps are their last UDP checks, and udpChecking
	// the nodes whose UDP is being tried; exits are the ports' exits, by
	// port, and exitChecking the ports being asked. Kept in memory only.
	delays       *ui.Signal[map[string]delay]
	testing      *ui.Set[string]
	udps         *ui.Signal[map[string]udpCheck]
	udpChecking  *ui.Set[string]
	exits        *ui.Signal[map[int]exit]
	exitChecking *ui.Set[int]
	// activity is what each port carries now, by port, the idle ones left
	// out. counted is what the engine had counted at the last reading, and
	// sampled when that was; only the main thread touches them. Kept in
	// memory only.
	activity *ui.Signal[map[int]activity]
	counted  map[int]engine.Stats
	sampled  time.Time
	// tray is the icon in the menu bar: nil until it is made, and under
	// tests. trayItems and trayTitle are the menu and the words it shows,
	// which the view draws; post runs what the menu asks for as a handler
	// of the window's, set as the view is made.
	tray      *mygo.Tray
	trayItems []*mygo.MenuItem
	trayTitle string
	post      func(func())
	// logLines is the log's last entries, as the log page lists them, and
	// logDir where its file is; "" when it has none, as under tests.
	logLines *ui.Signal[[]logs.Entry]
	logDir   string

	// page is the sidebar's choice: all, mapped, manual, a subscription's
	// ID, ports or settings.
	page  *ui.Signal[string]
	query *ui.Signal[string]
	// batch shows the check boxes, and sel holds the nodes checked.
	batch *ui.Signal[bool]
	sel   *ui.Set[string]
	// open holds whether each of the sidebar's sections is expanded.
	open [3]*ui.Signal[bool]

	// The dialogs: adding nodes (on its tab), a port for a node (its ID),
	// a port changed (its number), ports for the nodes checked.
	adding   *ui.Signal[bool]
	addTab   *ui.Signal[int]
	proxying *ui.Signal[string]
	editing  *ui.Signal[int]
	// editingNode is the node added on its own being changed, by ID.
	editingNode *ui.Signal[string]
	// qrLinks are the links read from QR codes in the add dialog, and
	// qrFailed why the last picture gave none; both empty as it opens.
	qrLinks, qrFailed *ui.Signal[string]
	batchProxy        *ui.Signal[bool]

	// flagCodes draws a node's leading flag as its country's two letters:
	// Windows' fonts have no flag glyphs.
	flagCodes bool

	// updates says that the app updates itself (useUpdater), and
	// updaterRev changes as the update plugin's state does, for what shows
	// it. updated says that a new version is installed, to run at the next
	// start; only the main thread touches it.
	updates    bool
	updaterRev *ui.Signal[int]
	updated    bool
}

func newApp() *app {
	a := &app{
		settings:     ui.NewSignal(model.DefaultSettings()),
		subs:         ui.NewSignalFunc[[]model.Subscription](nil, nil),
		nodes:        ui.NewSignalFunc[[]model.Node](nil, nil),
		maps:         ui.NewSignalFunc[[]model.Mapping](nil, nil),
		live:         ui.NewSignalFunc(map[int]error{}, nil),
		running:      map[int]runningPort{},
		refreshing:   ui.NewSet[string](),
		delays:       ui.NewSignalFunc(map[string]delay{}, nil),
		testing:      ui.NewSet[string](),
		udps:         ui.NewSignalFunc(map[string]udpCheck{}, nil),
		udpChecking:  ui.NewSet[string](),
		exits:        ui.NewSignalFunc(map[int]exit{}, nil),
		exitChecking: ui.NewSet[int](),
		activity:     ui.NewSignalFunc(map[int]activity{}, func(x, y map[int]activity) bool { return maps.Equal(x, y) }),
		logLines:     ui.NewSignalFunc[[]logs.Entry](nil, nil),
		page:         ui.NewSignal("all"),
		query:        ui.NewSignal(""),
		batch:        ui.NewSignal(false),
		sel:          ui.NewSet[string](),
		adding:       ui.NewSignal(false),
		addTab:       ui.NewSignal(0),
		proxying:     ui.NewSignal(""),
		editing:      ui.NewSignal(0),
		editingNode:  ui.NewSignal(""),
		qrLinks:      ui.NewSignal(""),
		qrFailed:     ui.NewSignal(""),
		batchProxy:   ui.NewSignal(false),
		flagCodes:    runtime.GOOS == "windows",
		updaterRev:   ui.NewSignal(0),
	}
	for i := range a.open {
		a.open[i] = ui.NewSignal(true)
	}
	return a
}

// Run starts the application and returns once it quits.
func Run() error {
	// Two copies would fight over the same ports and data files: a second
	// one hands over to the first and quits.
	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	// The app is written in Chinese: MyGo's controls say their own strings
	// in it, and Han characters take Chinese glyphs on a Windows set to
	// another locale.
	mygo.App.SetLanguages("zh-Hans")
	a := newApp()
	a.useUpdater()
	mygo.App.OnSecondInstance(func([]string, string) { a.show() })
	mygo.App.WhenReady(func() {
		err := a.load()
		// The level first: at silent, nothing is written at all.
		logs.Default().SetLevel(logs.ParseLevel(a.settings.Peek().LogLevel))
		_ = a.openLog() // open for as long as the app runs
		logs.Infof("%s %s 已启动", mygo.App.Name(), mygo.App.Version())
		if err != nil {
			logs.Errorf("读取数据失败：%v", err)
		}
		// The window opens in the appearance the user chose, not the
		// system's first.
		setAppearance(a.settings.Peek().Appearance)
		// Started by the system as the user logged in, the app stays in the
		// menu bar: nobody asked for its window. Its view is made all the
		// same, and with it the ports open.
		quiet := mygo.App.WasOpenedAtLogin()
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     mygo.App.Name(),
			Width:     1180,
			Height:    740,
			MinWidth:  900,
			MinHeight: 560,
			// The window comes back where it was left.
			StateKey:      "main",
			TitleBarStyle: mygo.TitleBarHidden,
			// As tall as the top bar on Windows and Linux, so what sits in it
			// centers on the system's buttons.
			TitleBarHeight: topBarHeight,
			// The lights centered on the top bar, over the sidebar.
			TrafficLightPosition: &mygo.Point{X: 20, Y: 20},
			// The sidebar shows the system's material (macOS; Windows 11
			// 22H2 and later); the content paints its own background.
			Vibrancy: mygo.VibrancySidebar,
			// The window's color before the view draws: no white flash on a
			// dark desktop.
			BackgroundColor: fmt.Sprintf("light-dark(%s, %s)", lightPalette.bgHex, darkPalette.bgHex),
			Hidden:          quiet,
			Content:         ui.View(a.view),
		})
		// Without a tray nothing would lead to a window that never showed.
		if !a.keepInTray() && quiet {
			a.show()
		}
	})
	return mygo.App.Run()
}

// load opens the data directory and reads what is in it.
func (a *app) load() error {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return fmt.Errorf("找不到数据目录：%w", err)
	}
	return a.loadFrom(dir)
}

// loadFrom reads the data in dir. Without Autostart the ports wait for the
// user, they load stopped, unless the app quit for an update a moment ago.
func (a *app) loadFrom(dir string) error {
	var err error
	if a.store, err = store.Open(dir); err != nil {
		return err
	}
	quitAt, err := a.store.TakeRelaunch()
	if err != nil {
		logs.Warnf("读取更新前的状态失败：%v", err)
	}
	st, err := a.store.LoadSettings()
	if err != nil {
		return err
	}
	ns, err := a.store.LoadNodes()
	if err != nil {
		return err
	}
	ms, err := a.store.LoadMappings()
	if err != nil {
		return err
	}
	switch {
	case !keepRunning(st, quitAt, now()):
		for i := range ms {
			ms[i].Enabled = false
		}
	case !st.Autostart:
		logs.Infof("更新后重新启动，开启更新前开着的端口")
	}
	a.settings.Set(st)
	a.subs.Set(ns.Subscriptions)
	a.nodes.Set(ns.Nodes)
	a.maps.Set(ms)
	return nil
}

// The data files, written after each change. A write that fails says so;
// what is on screen stays as the user left it.
func (a *app) saveNodes() {
	if a.store != nil {
		a.report(a.store.SaveNodes(store.Nodes{Subscriptions: a.subs.Peek(), Nodes: a.nodes.Peek()}))
	}
}

func (a *app) saveMappings() {
	if a.store != nil {
		a.report(a.store.SaveMappings(a.maps.Peek()))
	}
}

func (a *app) saveSettings() {
	if a.store != nil {
		a.report(a.store.SaveSettings(a.settings.Peek()))
	}
}

func (a *app) report(err error) {
	if err != nil {
		logs.Errorf("保存失败：%v", err)
		ui.Current().Toast("保存失败：" + err.Error())
	}
}

// The log's file: logKeep files before it are kept beside it, each up to
// logMax, so the log takes 15 MB at most.
const (
	logName = "enet.log"
	logMax  = 5 << 20
	logKeep = 2
)

// logEcho is where the log is written beside its file: standard error,
// which `mygo dev` shows and a packaged app sends nowhere. Tests swap it.
var logEcho io.Writer = os.Stderr

// openLog has the log written to its file, in the system's directory for
// logs (beside MyGo's crash.log), and to logEcho, until the function it
// returns is called.
func (a *app) openLog() (closeLog func()) {
	l := logs.Default()
	unecho := l.AddOutput(logEcho)
	dir, err := mygo.App.Path(mygo.PathLogs)
	if err == nil {
		var f *logs.File
		if f, err = logs.OpenFile(filepath.Join(dir, logName), logMax, logKeep); err == nil {
			unfile := l.AddOutput(f)
			a.logDir = dir
			return func() {
				unecho()
				unfile()
				_ = f.Close()
			}
		}
	}
	logs.Errorf("日志文件无法写入：%v", err)
	return unecho
}

// startPort opens a mapping's port; tests swap it for one that opens nothing.
var startPort = func(m model.Mapping, n model.Node, via ...model.Node) (engine.Running, error) {
	return mihomo().Start(m, n, via...)
}

// mihomo is made on first use: making it takes Mihomo's log into the
// app's, once.
var mihomo = sync.OnceValue(engine.NewMihomo)
