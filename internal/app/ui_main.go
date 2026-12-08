package app

import (
	"fmt"
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"enet-tools/internal/model"
)

const (
	// topBarHeight is the strip along the top of the content, which the
	// window's buttons center on.
	topBarHeight = 52
	// sidebarWidth runs the window's full height, edge to edge.
	sidebarWidth = 228
)

var (
	countText = s.Of(s.FontSize(12), s.TextColor(pal.faint), s.FontFeatures("tnum"), s.MarginStart(6))
	barTitle  = s.Of(s.FontSize(16), s.FontWeight(650), s.TextColor(pal.text), s.NoWrap(true), s.MarginEnd(4))
	sideFoot  = s.Of(s.Gap(7), s.Align(s.Center), s.Padding(10, 18, 14), s.FontSize(11.5), s.TextColor(pal.sub))
)

// sectionFold is a sidebar section's items as it opens and closes: they
// grow in from nothing and fade, and shrink away. MyGo's SidebarSection
// shows and hides them at once; the items, a column of their own, take
// its gap. Under reduced motion the size jumps and the fade stays.
var sectionFold = s.Of(s.Gap(2), s.Width(s.Fill),
	ui.Animate(&ui.Transition{Animation: ui.Smooth, Size: true, Opacity: true}),
	s.Enter(s.Collapse(true), s.Opacity(0)), s.Exit(s.Collapse(true), s.Opacity(0)))

// folding makes a section's items fold as it opens and closes.
func folding(items func()) func() {
	return func() { ui.Column().Style(sectionFold).Children(items) }
}

// view is the window: the sidebar and the page beside it, under the dialogs.
func (a *app) view() {
	c := ui.Current()
	c.SetThemes(themes())
	ui.Watch(func() string { return a.settings.Get().Appearance }, func(v, _ string) { setAppearance(v) })
	// Checks belong to the list in view: another page leaves batch editing.
	ui.Watch(a.page.Get, func(_, _ string) { a.endBatch() })
	// A search belongs to one kind of page: going from nodes to ports (or
	// settings) starts with an empty one; within the node lists it stays.
	ui.Watch(func() string { return pageKind(a.page.Get()) }, func(_, _ string) { a.query.Set("") })
	a.followLog()
	// The tray lives outside the window: its menu asks through post, and
	// an effect draws it, and the speed beside its icon, as the ports change.
	a.post = c.Post
	a.followTraffic()
	ui.Effect(func() { a.showTray(a.trayMenu(), a.traySpeed()) })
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
			// No rule under the bar: a table's header stays at the top and
			// rows scroll under it, never under the bar, so its line is enough.
			a.topBar()
			ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.DynamicOn(func() string { return pageKind(a.page.Get()) }, func(kind string) {
					switch kind {
					case "ports":
						a.portsPage()
					case "logs":
						a.logsPage()
					case "settings":
						a.settingsPage()
					default:
						a.nodesPage()
					}
				})
			})
		})
	})
	a.addDialog()
	a.proxyDialog()
	a.editDialog()
	a.batchDialog()
	a.editNodeDialog()
	// The ports open once the window is up, outside the view's making,
	// which only reads.
	c.Post(a.reconcile)
}

// pageKind sorts the sidebar's pages into the four the top bar and the
// content differ by: the node lists, the ports, the log, and settings.
func pageKind(page string) string {
	switch page {
	case "ports", "logs", "settings":
		return page
	}
	return "nodes"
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
	})).Children(func() {
		count := func(keep func(model.Node) bool) func() string {
			return func() string {
				n := 0
				for _, x := range a.nodes.Get() {
					if keep(x) {
						n++
					}
				}
				return fmt.Sprint(n)
			}
		}
		item := func(id string, ic *ui.SVG, label string, n func() string) ui.Element {
			el := ui.SidebarItem(id, ic, label)
			if n != nil {
				el.Children(func() { ui.Text(n).Style(countText) })
			}
			return el
		}
		ui.Sidebar(a.page, func() {
			ui.SidebarSection("节点", a.open[0], folding(func() {
				item("all", icGlobe, "全部节点", count(func(model.Node) bool { return true }))
				item("mapped", icLink, "已转代理", func() string {
					maps := a.maps.Get()
					return count(func(n model.Node) bool { _, ok := mappingOf(maps, n.ID); return ok })()
				})
				item("manual", icPencil, "单独添加", count(func(n model.Node) bool { return n.Source == model.SourceManual }))
			}))
			// Shown once there is a subscription: an empty heading would
			// be noise, and adding one is the top bar's 添加节点 and the
			// empty list's 导入订阅.
			ui.Show(func() bool { return len(a.subs.Get()) > 0 }, func() {
				// A section spaces itself from one before it only when it is
				// not its parent's first child, which, in here, it is: it
				// takes that room itself.
				ui.SidebarSection("订阅", a.open[1], folding(func() {
					ui.For(a.subs.Get, func(sub model.Subscription) string { return sub.ID }, func(sub model.Subscription) {
						id := sub.ID
						item(id, icRSS, sub.Name, count(func(n model.Node) bool { return n.Source == id })).
							PopoverMenu(func(m *ui.Menu) { a.subscriptionMenu(m, id) })
					})
				})).Style(s.PaddingTop(12))
			})
			ui.SidebarSection("代理", a.open[2], folding(func() {
				// Online of all, and an amber dot while a port needs fixing:
				// the status the top bar doesn't repeat.
				ui.SidebarItem("ports", icPlug, "端口映射").Tooltip(a.portsTip).Children(func() {
					ui.Show(func() bool { return a.troubled() > 0 }, func() {
						ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(pal.warn), s.MarginStart(6))
					})
					ui.Text(func() string {
						on := 0
						for _, m := range a.maps.Get() {
							if st, _ := a.state(m); st == stateOn {
								on++
							}
						}
						return fmt.Sprintf("%d/%d", on, len(a.maps.Get()))
					}).Style(countText)
				})
				ui.SidebarItem("logs", icLog, "日志")
			}))
		}).Label("导航").Style(s.Grow(1), s.Background(s.Transparent))
		// 设置 sits at the foot, apart from the list above, in a list of its
		// own on the same page signal: it takes the list's inset, radius and
		// choice, as an item laid out bare would not.
		ui.Sidebar(a.page, func() { ui.SidebarItem("settings", icSliders, "设置") }).
			Label("设置").Style(s.Background(s.Transparent), s.Grow(0))
		ui.Row().Style(sideFoot).Tooltip("只有填写了代理端口的程序（如 AdsPower 环境）会走节点；不创建虚拟网卡，不修改系统代理").Children(func() {
			ui.Icon(icShield).Style(s.Width(14), s.Height(14), s.TextColor(pal.ok))
			ui.Text("不接管系统流量")
		})
	})
}

// subscriptionOf is the subscription with id, read in a binding.
func (a *app) subscriptionOf(id string) (model.Subscription, bool) {
	for _, s := range a.subs.Get() {
		if s.ID == id {
			return s, true
		}
	}
	return model.Subscription{}, false
}

func (a *app) subscriptionMenu(m *ui.Menu, id string) {
	m.Item("更新订阅").Disabled(a.refreshing.PeekHas(id)).OnClick(func() { a.refresh(id) })
	m.Item("复制订阅地址").OnClick(func() {
		if sub, ok := a.subscription(id); ok {
			ui.Current().WriteClipboard(sub.URL)
			ui.Current().Toast("已复制订阅地址")
		}
	})
	m.Separator()
	m.Item("删除订阅").Danger().OnClick(func() { a.removeSubscription(id) })
}

// troubled counts the ports that need fixing: taken by another program,
// failing, or their node gone.
func (a *app) troubled() int {
	n := 0
	for _, m := range a.maps.Get() {
		if st, _ := a.state(m); st == stateBusy || st == stateMissing || st == stateFailed {
			n++
		}
	}
	return n
}

func (a *app) portsTip() string {
	if n := a.troubled(); n > 0 {
		return fmt.Sprintf("%d 个端口需要处理", n)
	}
	return "端口都正常"
}

func (a *app) title() string {
	switch p := a.page.Get(); p {
	case "all":
		return "全部节点"
	case "mapped":
		return "已转代理"
	case "manual":
		return "单独添加"
	case "ports":
		return "端口映射"
	case "logs":
		return "日志"
	case "settings":
		return "设置"
	default:
		if sub, ok := a.subscriptionOf(p); ok {
			return sub.Name
		}
	}
	return ""
}

// topBar is the title bar and the page's toolbar in one strip, which drags
// the window; it leaves room for the window's buttons where they sit in
// it. It names the list and offers what to do with it: each kind of page
// has its own tools, and settings need none.
func (a *app) topBar() {
	bar := ui.Current().TitleBar()
	ui.Row().DragWindow().Style(s.Align(s.Center), s.Gap(8), s.Dynamic(func() s.Attr {
		b := bar.Get()
		return s.Of(s.Height(max(b.Height, topBarHeight)), s.Padding(0, b.Right+16, 0, 20))
	})).Children(func() {
		ui.Text(a.title).Style(barTitle)
		ui.DynamicOn(func() string { return pageKind(a.page.Get()) }, func(kind string) {
			switch kind {
			case "ports":
				ui.SearchField(a.query).Placeholder("搜索端口或节点").Style(s.Width(240)).Label("搜索端口")
				// What all the ports carry, while they carry anything; it
				// gives way to the tools when the bar is short of room.
				ui.Text(func() string { return total(a.activity.Get()).note() }).
					Style(noteText, s.FontFeatures("tnum"), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0), s.MarginStart(4)).
					Label("全部端口的活动")
				ui.Spacer()
				iconBtn(icLocate, "查询出口 IP", "查询所有在线端口的出口 IP", func() { a.checkExits() })
				iconBtn(icPlay, "全部启动", "启动所有端口", func() { a.setEnabled(true) })
				iconBtn(icStop, "全部停止", "停止所有端口", func() { a.setEnabled(false) })
				ui.Button("").Label("复制全部").Tooltip("复制所有端口的代理地址，每行一个").Style(labeledButton, s.MarginStart(4)).
					Disabled(func() bool { return len(a.maps.Get()) == 0 }).
					OnClick(a.copyAll).Children(withIcon(icCopy, "复制全部"))
			case "logs":
				a.logTools()
			case "settings":
				ui.Spacer()
			default:
				ui.SearchField(a.query).Placeholder("搜索名称、地址或协议").Style(s.Width(240)).Label("搜索节点")
				ui.Spacer()
				// A subscription's page updates it from here too.
				ui.Show(func() bool { _, ok := a.subscriptionOf(a.page.Get()); return ok }, func() {
					ui.ButtonBase().Label("更新订阅").Tooltip("更新订阅").Style(iconButton).
						Disabled(func() bool { return a.refreshing.Has(a.page.Get()) }).
						OnClick(func() { a.refresh(a.page.Peek()) }).
						Children(func() { ui.Icon(icRefresh).Style(iconSize) })
				})
				iconBtn(icTimer, "测速", "给当前列表里的节点测速", func() {
					var ids []string
					for _, n := range a.visible() {
						ids = append(ids, n.ID)
					}
					a.testNodes(ids)
				})
				ui.ToggleBase(a.batch).Label("批量操作").Tooltip("批量操作").Style(iconButton, toggledOn).
					Children(func() { ui.Icon(icChecks).Style(iconSize) })
				ui.PrimaryButton("").Label("添加节点").Style(labeledButton, s.MarginStart(4)).
					OnClick(func() { a.openAdd(tabSubscription) }).Children(withIcon(icPlus, "添加节点"))
			}
		})
	})
}

// copyAll puts every port's address on the clipboard, one a line.
func (a *app) copyAll() {
	out := ""
	for _, m := range a.sortedMappings() {
		out += proxyURL(m) + "\n"
	}
	c := ui.Current()
	c.WriteClipboard(out)
	c.Toast(fmt.Sprintf("已复制 %d 个代理地址", len(a.maps.Peek())))
}
