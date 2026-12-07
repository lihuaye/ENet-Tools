package app

import (
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// topBarHeight is the strip along the top of the content, which the
	// window's buttons center on.
	topBarHeight = 52
	// sidebarWidth runs the window's full height, edge to edge.
	sidebarWidth = 228
)

// view is the window: the sidebar and the content beside it. The pages fill
// them in (step 2).
func (a *app) view() {
	c := ui.Current()
	c.SetThemes(themes())
	// Where the window shows its material, the root paints nothing, so the
	// sidebar shows it; the content paints its own background.
	vib := c.Vibrancy()
	c.Root().Style(s.Dynamic(func() s.Attr {
		if vib.Get() {
			return s.Background(s.Transparent)
		}
		return s.Attr{}
	}))
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch)).Children(func() {
		a.sidebar(vib)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Background(pal.bg)).Children(func() {
			a.topBar()
		})
	})
}

// sidebar starts below the traffic lights, over the system's material where
// the window shows it, else on a solid gray. Where nothing in it takes the
// press, it moves the window, as the title bar it reaches into would.
func (a *app) sidebar(vib ui.Reader[bool]) {
	bar := ui.Current().TitleBar()
	ui.Column().DragWindow().Style(s.Width(sidebarWidth), s.NoShrink(true), s.PaddingX(8), s.Dynamic(func() s.Attr {
		top := bar.Get().Bottom
		if top == 0 && runtime.GOOS == "darwin" {
			top = 28 // under a Tester there are no lights; keep their room
		}
		bg := pal.sidebar
		if vib.Get() {
			bg = s.Transparent
		}
		return s.Of(s.PaddingTop(top+8), s.Background(bg))
	}))
}

// topBar is the title bar and the page's toolbar in one strip, which drags
// the window; it leaves room for the window's buttons where they sit in it.
func (a *app) topBar() {
	bar := ui.Current().TitleBar()
	ui.Row().DragWindow().Style(s.Align(s.Center), s.Gap(8), s.Dynamic(func() s.Attr {
		b := bar.Get()
		return s.Of(s.Height(max(b.Height, topBarHeight)), s.Padding(0, b.Right+16, 0, 20))
	}))
}
