// Package app is ENet Tools' application: its window, its views and the
// state they show, over the packages that do the work (engine, importer,
// ports, store).
package app

import (
	"fmt"
	"log"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans" // MyGo's own strings in Chinese
	"github.com/egoist/mygo/ui"

	"enet-tools/internal/model"
	"enet-tools/internal/store"
)

// app is the application's state. What the views show lives in signals,
// which they bind to; work done off the main thread comes back through
// Window.Update.
type app struct {
	win      *mygo.Window
	store    *store.Store
	settings model.Settings
}

// Run starts the application and returns once it quits.
func Run() error {
	// The app is written in Chinese: MyGo's controls say their own strings
	// in it, and Han characters take Chinese glyphs on a Windows set to
	// another locale.
	mygo.App.SetLanguages("zh-Hans")
	a := &app{settings: model.DefaultSettings()}
	mygo.App.WhenReady(func() {
		if err := a.load(); err != nil {
			log.Printf("enet: %v", err)
		}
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
			Content:         ui.View(a.view),
		})
	})
	return mygo.App.Run()
}

// load opens the data directory and reads the settings.
func (a *app) load() error {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return fmt.Errorf("找不到数据目录：%w", err)
	}
	if a.store, err = store.Open(dir); err != nil {
		return err
	}
	s, err := a.store.LoadSettings()
	if err != nil {
		return err
	}
	a.settings = s
	return nil
}
