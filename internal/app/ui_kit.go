package app

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// palette holds the app's colors for one appearance.
//
// Text colors are solid, each at least 4.5:1 on every background it sits
// on. Neutrals that lie over something (lines, hovers, presses, wells) are
// black or white with some alpha, so they look the same over the content,
// the sidebar's material or a dark window.
type palette struct {
	dark    bool
	bgHex   string      // the content's background, as the window's too
	bg      style.Color // the content's background
	sidebar style.Color // under the sidebar where no material shows
	text    style.Color
	sub     style.Color // secondary text
	faint   style.Color // tertiary text: counts, column titles, addresses
	line    style.Color
	hover   style.Color
	press   style.Color
	accent  style.Color
	// onAccent is text on the accent: white on the light side's petrol,
	// dark ink on the dark side's lifted teal (white there reads at 2.5:1).
	onAccent style.Color
}

var lightPalette = palette{
	bgHex:    "#ffffff",
	bg:       style.Hex("#ffffff"),
	sidebar:  style.Hex("#eef1f4"),
	text:     style.Hex("#171c21"),
	sub:      style.Hex("#4f5963"),
	faint:    style.Hex("#656f79"),
	line:     style.RGBA(0, 0, 0, 0.08),
	hover:    style.RGBA(0, 0, 0, 0.06),
	press:    style.RGBA(0, 0, 0, 0.1),
	accent:   style.Hex("#0e7c86"),
	onAccent: style.Hex("#ffffff"),
}

var darkPalette = palette{
	dark:     true,
	bgHex:    "#15191d",
	bg:       style.Hex("#15191d"),
	sidebar:  style.Hex("#1c2126"),
	text:     style.Hex("#e8ecef"),
	sub:      style.Hex("#a3adb7"),
	faint:    style.Hex("#828d98"),
	line:     style.RGBA(255, 255, 255, 0.08),
	hover:    style.RGBA(255, 255, 255, 0.08),
	press:    style.RGBA(255, 255, 255, 0.12),
	accent:   style.Hex("#2bb3bd"),
	onAccent: style.Hex("#0b2a2d"),
}

// pal resolves to the light or the dark palette as it paints, so styles
// follow the appearance without bindings.
var pal = palette{
	bg:       style.LightDark(lightPalette.bg, darkPalette.bg),
	sidebar:  style.LightDark(lightPalette.sidebar, darkPalette.sidebar),
	text:     style.LightDark(lightPalette.text, darkPalette.text),
	sub:      style.LightDark(lightPalette.sub, darkPalette.sub),
	faint:    style.LightDark(lightPalette.faint, darkPalette.faint),
	line:     style.LightDark(lightPalette.line, darkPalette.line),
	hover:    style.LightDark(lightPalette.hover, darkPalette.hover),
	press:    style.LightDark(lightPalette.press, darkPalette.press),
	accent:   style.LightDark(lightPalette.accent, darkPalette.accent),
	onAccent: style.LightDark(lightPalette.onAccent, darkPalette.onAccent),
}

// themes are MyGo's light and dark themes in the app's colors. The accent's
// hover and press are derived from it rather than picked: darker in light
// mode, lighter on hover in dark mode.
func themes() (light, dark *ui.Theme) {
	return theme(ui.LightTheme(), lightPalette), theme(ui.DarkTheme(), darkPalette)
}

func theme(t *ui.Theme, p palette) *ui.Theme {
	black, white := style.Hex("#000000"), style.Hex("#ffffff")
	t.Background = p.bg
	t.Text, t.TextMuted, t.Border = p.text, p.faint, p.line
	t.Accent, t.AccentText = p.accent, p.onAccent
	t.AccentHover, t.AccentPressed = p.accent.MixOklab(black, 0.1), p.accent.MixOklab(black, 0.2)
	if p.dark {
		t.AccentHover, t.AccentPressed = p.accent.MixOklab(white, 0.15), p.accent.MixOklab(black, 0.15)
	}
	t.Selection = p.accent.Alpha(0.3)
	return t
}
