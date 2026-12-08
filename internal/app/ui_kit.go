package app

import (
	"fmt"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"enet-tools/internal/model"
)

// palette holds the app's colors for one appearance.
//
// Text colors are solid, each at least 4.5:1 on every background it sits
// on. Neutrals that lie over something (lines, hovers, presses, wells) are
// black or white with some alpha, so they look the same over the content,
// the sidebar's material or a dark window. Color says status (a port's
// dot), never category: a node's protocol is one quiet gray.
type palette struct {
	dark     bool
	bgHex    string  // the content's background, as the window's too
	bg       s.Color // the content's background
	sidebar  s.Color // under the sidebar where no material shows
	text     s.Color
	sub      s.Color // secondary text
	faint    s.Color // tertiary text: counts, column titles, addresses
	line     s.Color
	hover    s.Color // the pointer over an icon button
	press    s.Color
	rowHover s.Color // the pointer over a row
	well     s.Color // a port pill's recess, a protocol's badge
	chip     s.Color // the type tag in a port pill
	toggled  s.Color // a mode turned on in the top bar
	// accent is the icon's cobalt on the light side and, on the dark one,
	// the same blue lifted until it reads as text.
	accent s.Color
	// onAccent is text on the accent: white on the light side's cobalt,
	// dark ink on the dark side's lifted blue (white there reads at 2.5:1).
	onAccent s.Color
	ok       s.Color
	warn     s.Color
	err      s.Color
	ledOff   s.Color
	// ink is the batch bar's ground: a mode the user turned on stands
	// apart from the rows it floats over.
	ink s.Color
}

var lightPalette = palette{
	bgHex:    "#ffffff",
	bg:       s.Hex("#ffffff"),
	sidebar:  s.Hex("#eef1f4"),
	text:     s.Hex("#171c21"),
	sub:      s.Hex("#4f5963"),
	faint:    s.Hex("#656f79"),
	line:     s.RGBA(0, 0, 0, 0.08),
	hover:    s.RGBA(0, 0, 0, 0.06),
	press:    s.RGBA(0, 0, 0, 0.1),
	rowHover: s.RGBA(0, 0, 0, 0.03),
	well:     s.RGBA(0, 0, 0, 0.04),
	chip:     s.Hex("#ffffff"),
	toggled:  s.Hex("#e6edfd"),
	accent:   s.Hex("#2457e6"),
	onAccent: s.Hex("#ffffff"),
	ok:       s.Hex("#1f8f50"),
	warn:     s.Hex("#975d09"),
	err:      s.Hex("#c93c35"),
	ledOff:   s.Hex("#b3bcc4"),
	ink:      s.Hex("#171c21"),
}

var darkPalette = palette{
	dark:     true,
	bgHex:    "#15191d",
	bg:       s.Hex("#15191d"),
	sidebar:  s.Hex("#1c2126"),
	text:     s.Hex("#e8ecef"),
	sub:      s.Hex("#a3adb7"),
	faint:    s.Hex("#828d98"),
	line:     s.RGBA(255, 255, 255, 0.08),
	hover:    s.RGBA(255, 255, 255, 0.08),
	press:    s.RGBA(255, 255, 255, 0.12),
	rowHover: s.RGBA(255, 255, 255, 0.04),
	well:     s.RGBA(255, 255, 255, 0.06),
	chip:     s.Hex("#2a3138"),
	toggled:  s.Hex("#1a2d5c"),
	accent:   s.Hex("#7ba4ff"),
	onAccent: s.Hex("#0a1736"),
	ok:       s.Hex("#3fc77f"),
	warn:     s.Hex("#e0a03c"),
	err:      s.Hex("#f0675f"),
	ledOff:   s.Hex("#59636d"),
	ink:      s.Hex("#2b3339"),
}

// pal resolves to the light or the dark palette as it paints, so styles
// follow the appearance without bindings.
var pal = palette{
	bg:       s.LightDark(lightPalette.bg, darkPalette.bg),
	sidebar:  s.LightDark(lightPalette.sidebar, darkPalette.sidebar),
	text:     s.LightDark(lightPalette.text, darkPalette.text),
	sub:      s.LightDark(lightPalette.sub, darkPalette.sub),
	faint:    s.LightDark(lightPalette.faint, darkPalette.faint),
	line:     s.LightDark(lightPalette.line, darkPalette.line),
	hover:    s.LightDark(lightPalette.hover, darkPalette.hover),
	press:    s.LightDark(lightPalette.press, darkPalette.press),
	rowHover: s.LightDark(lightPalette.rowHover, darkPalette.rowHover),
	well:     s.LightDark(lightPalette.well, darkPalette.well),
	chip:     s.LightDark(lightPalette.chip, darkPalette.chip),
	toggled:  s.LightDark(lightPalette.toggled, darkPalette.toggled),
	accent:   s.LightDark(lightPalette.accent, darkPalette.accent),
	onAccent: s.LightDark(lightPalette.onAccent, darkPalette.onAccent),
	ok:       s.LightDark(lightPalette.ok, darkPalette.ok),
	warn:     s.LightDark(lightPalette.warn, darkPalette.warn),
	err:      s.LightDark(lightPalette.err, darkPalette.err),
	ledOff:   s.LightDark(lightPalette.ledOff, darkPalette.ledOff),
	ink:      s.LightDark(lightPalette.ink, darkPalette.ink),
}

// themes are MyGo's light and dark themes in the app's colors. The accent's
// hover and press are derived from it rather than picked: darker in light
// mode, lighter on hover in dark mode.
func themes() (light, dark *ui.Theme) {
	return theme(ui.LightTheme(), lightPalette), theme(ui.DarkTheme(), darkPalette)
}

func theme(t *ui.Theme, p palette) *ui.Theme {
	black, white := s.Hex("#000000"), s.Hex("#ffffff")
	t.Background = p.bg
	t.Text, t.TextMuted, t.Border = p.text, p.faint, p.line
	t.Accent, t.AccentText = p.accent, p.onAccent
	t.AccentHover, t.AccentPressed = p.accent.MixOklab(black, 0.1), p.accent.MixOklab(black, 0.2)
	if p.dark {
		t.AccentHover, t.AccentPressed = p.accent.MixOklab(white, 0.15), p.accent.MixOklab(black, 0.15)
	}
	t.Success, t.Warning, t.Danger = p.ok, p.warn, p.err
	t.Selection = p.accent.Alpha(0.3)
	return t
}

// setAppearance makes the whole app light, dark, or follow the system
// ("system"), as the settings say: its windows, their title bars and the
// sidebar's material with them. The view's themes follow it, as they
// follow the system (SetThemes). Only giving the view a theme left the
// window and its material in the system's appearance: a dark sidebar
// under light ink. A variable, which tests swap.
var setAppearance = func(appearance string) {
	mygo.Theme.SetSource(mygo.ThemeSource(appearance))
}

// Motion: colors fade in about 120 ms, a press gives a little; sizes and
// moves take about 200 ms. Under reduced motion sizes and moves jump and
// fades stay (MyGo does this for every Transition).
var (
	fadeColors = ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true})
	pressGive  = ui.Animate(&ui.Transition{Animation: ui.Snappy, Colors: true, Pose: true})
)

var (
	iconSize = s.Of(s.Width(16), s.Height(16))
	// iconButton has no border: a soft circle under the pointer, and it
	// gives a little as it is pressed.
	iconButton = s.Of(s.Width(32), s.Height(32), s.Radius(999), s.Align(s.Center), s.Justify(s.Center),
		s.TextColor(pal.sub), s.Background(s.Transparent),
		s.Hover(s.Background(pal.hover), s.TextColor(pal.text)), s.Pressed(s.Background(pal.press), s.Scale(0.88)), pressGive)
	// toggledOn is a mode turned on: the accent's tint.
	toggledOn = s.Checked(s.Background(pal.toggled), s.TextColor(pal.accent))
	// labeledButton is a button with an icon before its words.
	labeledButton = s.Of(s.Height(30), s.Gap(6), s.Padding(0, 14, 0, 11), s.Align(s.Center))
	titleText     = s.Of(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(pal.text))
	noteText      = s.Of(s.FontSize(12.5), s.TextColor(pal.sub))
	// Names run long ("东京 01 | IPLC | 0.5x | 解锁 …"): one line, ending in
	// "…", the whole name in a tooltip while it is cut.
	nameText = s.Of(s.FontWeight(550), s.TextColor(pal.text), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
	addrText = s.Of(s.FontSize(12.5), s.TextColor(pal.faint), s.FontFeatures("tnum"), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
	badge    = s.Of(s.FontSize(10.5), s.FontWeight(650), s.Padding(2, 7), s.Radius(5), s.Background(pal.well), s.TextColor(pal.sub))
)

// iconBtn is an icon button: Tab reaches it, Enter and Space press it.
func iconBtn(ic *ui.SVG, label, tip string, onClick func()) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(tip).Style(iconButton).OnClick(onClick).
		Children(func() { ui.Icon(ic).Style(iconSize) })
}

// withIcon is a button's content with its icon before its words (a
// button's own label comes after its children).
func withIcon(ic *ui.SVG, words string) func() {
	return func() {
		ui.Icon(ic).Style(iconSize)
		ui.Text(words)
	}
}

// Ports show as a recessed pill: a status dot, the port, its type, and a
// copy button. A node with no port shows a quiet "+ 转为代理" in its place.
// (A drawn socket was tried first and dropped: at this size it read as a
// tiny screen, and its empty state looked like a check box.)
var (
	pillStyle = s.Of(s.Height(30), s.Padding(0, 4, 0, 9), s.Gap(8), s.Align(s.Center), s.Radius(9), s.NoShrink(true),
		s.Background(pal.well),
		s.Shadow(s.BoxShadow{Inset: true, Y: 1, Blur: 2, Color: s.RGBA(16, 24, 32, 0.07)},
			s.BoxShadow{Inset: true, Spread: 1, Color: pal.line}))
	portNum    = s.Of(s.FontSize(13.5), s.FontWeight(650), s.FontFeatures("tnum"), s.TextColor(pal.text))
	typeTag    = s.Of(s.FontSize(11), s.TextColor(pal.sub), s.Padding(1, 6), s.Radius(5), s.Background(pal.chip), s.BorderWidth(1), s.BorderColor(pal.line))
	copyButton = s.Of(s.Width(24), s.Height(24), s.Radius(6), s.Justify(s.Center), s.Align(s.Center), s.TextColor(pal.faint),
		s.Hover(s.Background(pal.chip), s.TextColor(pal.accent)), fadeColors)

	// Most nodes have no port: hundreds of dashed boxes would outweigh the
	// few pills. At rest only a faint "+" shows; the words take the row's
	// color (clear, faint under the pointer, see nodeTable), and the dashed
	// box shows under the pointer on the button itself, or with the focus.
	emptyPill = s.Of(s.Height(30), s.Padding(0, 10, 0, 8), s.Gap(6), s.Align(s.Center), s.Radius(9),
		s.BorderWidth(1), s.BorderStyle(s.Dashed), s.BorderColor(s.Transparent), s.FontSize(12),
		s.Hover(s.BorderColor(pal.accent), s.TextColor(pal.accent)),
		s.FocusVisible(s.BorderColor(pal.line), s.TextColor(pal.sub)), fadeColors)
	emptyPlus = s.Of(s.Width(14), s.Height(14), s.TextColor(pal.faint), s.GroupHover(s.TextColor(pal.accent)))
)

func typeLabel(t model.ProxyType) string {
	switch t {
	case model.SOCKS5:
		return "SOCKS5"
	case model.HTTP:
		return "HTTP"
	}
	return "Mixed"
}

// dotColor and stateText say a port's state: the dot's color, and the
// words for those who cannot tell the colors apart (tooltip, screen
// readers).
func dotColor(st portState) s.Color {
	switch st {
	case stateOn:
		return pal.ok
	case stateBusy, stateFailed:
		return pal.err
	case stateMissing:
		return pal.warn
	}
	return pal.ledOff
}

func stateText(st portState) string {
	switch st {
	case stateOn:
		return "在线"
	case stateBusy:
		return "端口被占用"
	case stateMissing:
		return "节点失效"
	case stateFailed:
		return "启动失败"
	}
	return "已停止"
}

// stateInk is a state's words' color: fixing needed in amber or red,
// stopped in gray, online in the ink.
func stateInk(st portState) s.Color {
	switch st {
	case stateBusy, stateFailed:
		return pal.err
	case stateMissing:
		return pal.warn
	case stateOff:
		return pal.faint
	}
	return pal.text
}

// statusDot is the pill's light: a soft halo around it unless stopped.
func statusDot(st portState) {
	ui.Box().Style(s.Width(8), s.Height(8), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		if st != stateOff {
			p.Shadow(r, 4, 0, 0, 6, 1, dotColor(st).Alpha(0.45))
		}
		p.Fill(r, dotColor(st), 4)
	})
}

// portPill shows m's port in a binding of its state.
func (a *app) portPill(m model.Mapping) {
	ui.Dynamic(func() {
		st, err := a.state(m)
		tip := stateText(st) + "：" + proxyURL(m)
		kind := typeLabel(m.Type)
		if m.UDP {
			// Said here: the column that says it goes first in a narrow window.
			tip += "，转发 UDP"
			kind += "，转发 UDP"
		}
		if err != nil {
			tip = stateText(st) + "：" + err.Error()
		}
		ui.Row().Style(pillStyle).Tooltip(tip).
			Label(fmt.Sprintf("端口 %d，%s，%s", m.Port, kind, stateText(st))).
			Children(func() {
				statusDot(st)
				ui.Text(fmt.Sprint(m.Port)).Style(portNum)
				ui.Text(typeLabel(m.Type)).Style(typeTag)
				ui.ButtonBase().Style(copyButton).Label("复制代理地址").Tooltip("复制代理地址").
					OnClick(func() { copyURL(m) }).
					Children(func() { ui.Icon(icCopy).Style(s.Width(14), s.Height(14)) })
			})
	})
}

// emptyPillButton gives the node named name a port; it is named after the
// node, so that a screen reader (and a test) tells one row's from another's.
func emptyPillButton(name string, onClick func()) {
	ui.ButtonBase().Group().Style(emptyPill).Label("转为代理：" + name).Tooltip("转为本地代理").OnClick(onClick).Children(func() {
		ui.Icon(icPlus).Style(emptyPlus)
		ui.Text("转为代理")
	})
}

// emptyStyle centers a page's empty state in what is left of it.
var emptyStyle = s.Of(s.Align(s.Center), s.Justify(s.Center), s.Gap(6), s.PaddingBottom(48))

// emptyState says why a list is empty and what to do next.
func emptyState(title, note string, actions func()) {
	ui.Text(title).Style(titleText)
	ui.Text(note).Style(noteText, s.MaxWidth(380), s.TextAlign(s.Center))
	ui.Row().Style(s.Gap(8), s.MarginTop(10)).Children(actions)
}
