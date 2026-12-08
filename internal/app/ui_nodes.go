package app

import (
	"fmt"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"enet-tools/internal/model"
)

// Rows are never chosen by a click, only checked while batch-editing. The
// check boxes are not a column of their own (a table keeps every column at
// least 16 DIPs wide): each sits in a slot at the start of the name cell,
// and the header's before 名称, so that they line up and take no room at
// all outside batch editing.
var nodeColumns = []ui.TableColumn{
	{Title: "", ID: "name", MinWidth: 180}, // its header is made in HeaderCell
	{Title: "协议", ID: "proto", Width: 92},
	{Title: "服务器", ID: "server", MinWidth: 160},
	{Title: "延迟", ID: "latency", Width: 72},
	{Title: "UDP", ID: "udp", Width: 64},
	{Title: "本地代理", ID: "proxy", Width: 196},
	{Title: "", ID: "actions", Width: 72, Align: s.End},
}

// columnsFor is the columns that fit beside the sidebar, dropped in an order
// of our choosing rather than the table's: the server first (rarely what
// one looks for), then the protocol and the UDP check. The name, the delay,
// the port and the actions always stay.
func columnsFor(room float32) (set string, cols []ui.TableColumn) {
	drop := map[string]bool{}
	switch {
	case room < 560:
		set, drop["server"], drop["proto"], drop["udp"] = "compact", true, true, true
	case room < 720:
		set, drop["server"] = "no-server", true
	default:
		set = "full"
	}
	for _, c := range nodeColumns {
		if !drop[c.ID] {
			cols = append(cols, c)
		}
	}
	return set, cols
}

var (
	// Motion of batch editing: the check box slots grow in from nothing
	// and fade, pushing the names along; the batch bar rises from the
	// table's foot.
	checkSlot = s.Of(s.Width(28), s.NoShrink(true), s.Align(s.Center),
		ui.Animate(&ui.Transition{Animation: ui.Smooth, Size: true, Opacity: true}),
		s.Enter(s.Collapse(true), s.Opacity(0)), s.Exit(s.Collapse(true), s.Opacity(0)))
	// The empty state sits over the table's body, below its header row.
	overBody  = s.Of(s.Position(s.Absolute), s.Top(36), s.Left(0), s.Right(0), s.Bottom(0))
	headTitle = s.Of(s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)) // as a table header's title
	flagCode  = s.Of(s.FontSize(10), s.FontWeight(650), s.TextColor(pal.sub), s.Padding(1, 4), s.Radius(4), s.Background(pal.well), s.FontFeatures("tnum"))
	// rowButton is a row's icon button: a circle under the pointer, and the
	// focus ring when the keyboard is on it.
	rowButton = s.Of(revealButton, s.TextColor(pal.faint))
	// revealButton is a row's button that takes the row's color: clear
	// until the row is hovered (see nodeTable), darker under the pointer
	// itself, and shown with the keyboard's focus.
	revealButton = s.Of(s.Width(28), s.Height(28), s.Radius(999), s.Justify(s.Center), s.Align(s.Center),
		s.Hover(s.Background(pal.hover), s.TextColor(pal.sub)), s.FocusVisible(s.TextColor(pal.sub)),
		s.Pressed(s.Background(pal.press), s.Scale(0.88)), pressGive)
	latencyText   = s.Of(s.FontSize(12.5), s.FontFeatures("tnum"), s.NoWrap(true))
	batchBarStyle = s.Of(s.Position(s.Absolute), s.Bottom(20), s.Left(s.Percent(50)), s.TranslatePercent(-50, 0),
		s.Align(s.Center), s.Gap(8), s.Padding(8, 8, 8, 16), s.Radius(12), s.Background(pal.ink),
		s.Shadow(s.BoxShadow{Y: 10, Blur: 28, Color: s.RGBA(16, 24, 32, 0.28)}, s.BoxShadow{Y: 2, Blur: 6, Color: s.RGBA(16, 24, 32, 0.18)}),
		ui.Animate(&ui.Transition{Animation: ui.Smooth, Opacity: true, Pose: true}),
		s.Enter(s.Opacity(0), s.Y(16)), s.Exit(s.Opacity(0), s.Y(16)))
	onInk = s.Of(s.Background(s.RGBA(255, 255, 255, 0.08)), s.TextColor(s.Hex("#ffffff")), s.BorderWidth(0),
		s.Hover(s.Background(s.RGBA(255, 255, 255, 0.16))))
)

// nodesPage is a list of nodes, the empty state when it lists none, and
// the batch bar while batch editing.
func (a *app) nodesPage() {
	a.nodeTable()
	ui.Show(func() bool { return len(a.visible()) == 0 }, a.emptyView)
	a.batchBar()
}

// visible is the nodes the sidebar and the search let through.
func (a *app) visible() []model.Node {
	page, q, maps := a.page.Get(), strings.ToLower(strings.TrimSpace(a.query.Get())), a.maps.Get()
	var out []model.Node
	for _, n := range a.nodes.Get() {
		switch page {
		case "all":
		case "mapped":
			if _, ok := mappingOf(maps, n.ID); !ok {
				continue
			}
		default:
			if n.Source != page {
				continue
			}
		}
		if q != "" && !strings.Contains(strings.ToLower(n.Name+" "+n.Server+" "+n.Proto), q) {
			continue
		}
		out = append(out, n)
	}
	return out
}

func (a *app) endBatch() {
	a.sel.Clear()
	a.batch.Set(false)
}

func (a *app) nodeTable() {
	size := ui.Current().Size()
	// The table is made again only when the window crosses a width that
	// drops or brings back a column, not as it is resized.
	ui.DynamicOn(func() string {
		set, _ := columnsFor(size.Get().Width - sidebarWidth)
		return set
	}, func(string) {
		_, cols := columnsFor(ui.Untrack(size.Get).Width - sidebarWidth)
		tbl := ui.Table(a.visible, func(n model.Node) string { return n.ID }, cols, func(n model.Node, col int) { a.nodeCell(n, cols[col].ID) }).
			RowHeight(48).Label("节点").Style(s.Grow(1), s.Dynamic(func() s.Attr {
			// Room under the last row, so the batch bar never hides it.
			if a.batch.Get() {
				return s.PaddingBottom(72)
			}
			return s.PaddingBottom(0)
		})).
			HeaderCell(func(cell ui.Element, col int) {
				if cols[col].ID != "name" {
					return
				}
				// The header lays out its (empty) title, a gap, then this:
				// without the gap the slot starts where the rows' slots do.
				cell.Style(s.Gap(0))
				ui.Show(a.batch.Get, func() { ui.Row().Style(checkSlot).Children(a.checkAll) })
				ui.Text("名称").Style(headTitle)
			})
		// No row is chosen by a click, so the table shows no choice; it
		// paints no hover of its own either: a faint wash that fades in.
		//
		// The row's text color is clear at rest and faint under the
		// pointer: what in the row takes its color from the row (the words
		// of "+ 转为代理") shows only there, fading with the wash. Everything
		// else in a row sets its own color.
		tbl.Rows.RowStyle(s.Of(s.TextColor(s.Transparent), s.Hover(s.Background(pal.rowHover), s.TextColor(pal.faint)), fadeColors))
	})
}

// nodeCell makes the content of a node's column, by the column's ID.
func (a *app) nodeCell(n model.Node, col string) {
	switch col {
	case "name":
		a.nameCell(n)
	case "proto":
		ui.Text(protoLabel(n.Proto)).Style(badge)
	case "server":
		ui.Text(fmt.Sprintf("%s:%d", n.Server, n.Port)).Style(addrText).TooltipTruncated()
	case "proxy":
		// Bound to the mappings: the pill follows a port being added,
		// stopped or removed without making the row again.
		ui.DynamicOn(func() model.Mapping {
			m, _ := mappingOf(a.maps.Get(), n.ID)
			return m
		}, func(m model.Mapping) {
			if m.Port != 0 {
				a.portPill(m)
			} else {
				emptyPillButton(n.Name, func() { a.proxying.Set(n.ID) })
			}
		})
	case "latency":
		ui.Text(func() string { t, _ := a.latency(n.ID); return t }).
			Style(latencyText, s.Dynamic(func() s.Attr { _, c := a.latency(n.ID); return s.TextColor(c) }))
	case "udp":
		ui.Text(func() string { t, _, _ := a.udpNote(n.ID); return t }).
			Style(latencyText, s.Dynamic(func() s.Attr { _, c, _ := a.udpNote(n.ID); return s.TextColor(c) })).
			Tooltip(func() string { _, _, more := a.udpNote(n.ID); return more })
	case "actions":
		// The speed test shows under the pointer on the row (or with the
		// focus): hundreds of rows of it would be noise.
		ui.Row().Style(s.Gap(2)).Children(func() {
			ui.ButtonBase().Style(revealButton).Label("测速：" + n.Name).Tooltip("给这个节点测速").
				Disabled(func() bool { return a.testing.Has(n.ID) }).
				OnClick(func() { a.testNodes([]string{n.ID}) }).
				Children(func() { ui.Icon(icTimer).Style(iconSize) })
			ui.ButtonBase().Style(rowButton).Label("更多").Tooltip("更多").
				Children(func() { ui.Icon(icMore).Style(iconSize) }).
				PopoverMenuButton(func(m *ui.Menu) { a.nodeMenu(m, n) })
		})
	}
}

// nodeMenu is what a node's ⋯ offers: its port, and removing a node added
// on its own (a subscription's nodes come back with each refresh).
func (a *app) nodeMenu(menu *ui.Menu, n model.Node) {
	if m, ok := mappingOf(a.maps.Peek(), n.ID); ok {
		menu.Item("修改代理…").OnClick(func() { a.editing.Set(m.Port) })
		menu.Item("复制代理地址").OnClick(func() { copyURL(m) })
		menu.Item("删除代理").OnClick(func() { a.removeMappings(m.Port) })
	} else {
		menu.Item("转为代理…").OnClick(func() { a.proxying.Set(n.ID) })
	}
	if n.Source == model.SourceManual {
		menu.Separator()
		menu.Item("编辑节点…").OnClick(func() { a.editingNode.Set(n.ID) })
		menu.Item("删除节点").Danger().OnClick(func() { a.removeNode(n.ID) })
	}
}

// protoLabel is how a protocol is written: its usual name, not mihomo's
// key for it.
func protoLabel(proto string) string {
	switch proto {
	case "ss":
		return "SS"
	case "ssr":
		return "SSR"
	case "hysteria2":
		return "HY2"
	case "hysteria":
		return "HY"
	case "anytls":
		return "AnyTLS"
	case "wireguard":
		return "WireGuard"
	}
	return strings.ToUpper(proto)
}

// nameCell shows the flag the platform can draw: the emoji where the system
// font has flags, a two-letter code on Windows, which has none.
func (a *app) nameCell(n model.Node) {
	cc, rest := splitFlag(n.Name)
	ui.Row().Style(s.Align(s.Center), s.MinWidth(0)).Children(func() {
		// Made only while batch editing, so that outside it the row holds
		// nothing the keyboard or a screen reader could reach.
		ui.Show(a.batch.Get, func() { ui.Row().Style(checkSlot).Children(func() { a.rowCheck(n) }) })
		ui.Row().Style(s.Gap(7), s.Align(s.Center), s.MinWidth(0)).Children(func() {
			if cc != "" && a.flagCodes {
				ui.Text(cc).Style(flagCode)
				ui.Text(rest).Style(nameText).TooltipTruncated()
				return
			}
			ui.Text(n.Name).Style(nameText).TooltipTruncated()
		})
	})
}

// splitFlag takes a leading flag emoji (two regional-indicator letters, as
// airports put in node names) off name and returns its ISO country code.
func splitFlag(name string) (cc, rest string) {
	r1, n1 := utf8.DecodeRuneInString(name)
	r2, n2 := utf8.DecodeRuneInString(name[n1:])
	if !isRegional(r1) || !isRegional(r2) {
		return "", name
	}
	cc = string([]rune{'A' + (r1 - 0x1F1E6), 'A' + (r2 - 0x1F1E6)})
	return cc, strings.TrimSpace(name[n1+n2:])
}

func isRegional(r rune) bool { return r >= 0x1F1E6 && r <= 0x1F1FF }

// rowCheck is a row's check box, kept in step with the set of checked nodes
// both ways: a click checks the node, and clearing the set unchecks the box.
func (a *app) rowCheck(n model.Node) {
	on := ui.NewSignal(a.sel.PeekHas(n.ID))
	ui.Watch(on.Get, func(v, _ bool) { a.sel.Set(n.ID, v) })
	ui.Watch(func() bool { return a.sel.Has(n.ID) }, func(v, _ bool) { on.Set(v) })
	ui.Checkbox(on, "").Label("选择 " + n.Name)
}

// checkAll is the header's check box over the rows in view: checked when all
// are, mixed when some are; a click checks them all, or none when all were.
func (a *app) checkAll() {
	state := ui.NewSignal(ui.CheckOff)
	ui.Watch(func() ui.CheckState {
		rows, n := a.visible(), 0
		for _, r := range rows {
			if a.sel.Has(r.ID) {
				n++
			}
		}
		switch {
		case n == 0:
			return ui.CheckOff
		case n == len(rows):
			return ui.CheckOn
		}
		return ui.CheckMixed
	}, func(v, _ ui.CheckState) { state.Set(v) })
	ui.Watch(state.Get, func(v, _ ui.CheckState) {
		rows := ui.Untrack(a.visible)
		switch v {
		case ui.CheckOn:
			for _, r := range rows {
				a.sel.Add(r.ID)
			}
		case ui.CheckOff:
			for _, r := range rows {
				a.sel.Delete(r.ID)
			}
		}
	})
	ui.CheckboxState(state, "").Label("全选")
}

// batchBar floats over the foot of the table while batch editing: what is
// checked and what to do with it. It rises in and sinks away.
func (a *app) batchBar() {
	ui.Show(a.batch.Get, func() {
		ui.Row().Style(batchBarStyle).Label("批量操作栏").Children(func() {
			ui.Text(func() string {
				if n := a.sel.Len(); n > 0 {
					return fmt.Sprintf("已选 %d 个", n)
				}
				return "勾选要处理的节点"
			}).Style(s.FontSize(12.5), s.TextColor(s.RGBA(255, 255, 255, 0.78)), s.MinWidth(96))
			ui.PrimaryButton("批量转代理").Disabled(func() bool { return a.sel.Len() == 0 }).
				OnClick(func() { a.batchProxy.Set(true) })
			ui.Box().Style(s.Width(1), s.Height(18), s.Background(s.RGBA(255, 255, 255, 0.16)), s.Margin(0, 2))
			ui.Button("完成").Style(onInk).OnClick(a.endBatch)
		})
	})
}

// emptyView fills the table's body when it lists nothing, saying why and
// what to do next: a search that finds nothing, or a list with nothing in
// it yet.
func (a *app) emptyView() {
	ui.Column().Style(overBody, emptyStyle).Children(func() {
		ui.DynamicOn(func() [2]string { return [2]string{a.page.Get(), a.query.Get()} }, func(k [2]string) {
			page, q := k[0], k[1]
			switch {
			case q != "":
				emptyState(fmt.Sprintf("没有找到「%s」", q), "换个关键词，或者清除搜索。", func() {
					ui.Button("清除搜索").OnClick(func() { a.query.Set("") })
					if page != "all" {
						ui.Button("在全部节点中搜索").OnClick(func() { a.page.Set("all"); a.query.Set(q) })
					}
				})
			case page == "all":
				emptyState("还没有节点", "导入机场的订阅链接，粘贴单个节点的分享链接，或者手动填写。", func() {
					ui.PrimaryButton("导入订阅").OnClick(func() { a.openAdd(tabSubscription) })
					ui.Button("粘贴链接").OnClick(func() { a.openAdd(tabPaste) })
					ui.Button("手动填写").OnClick(func() { a.openAdd(tabManual) })
				})
			case page == model.SourceManual:
				emptyState("还没有单独添加的节点", "粘贴分享链接或手动填写的节点会放在这里，订阅更新不会影响它们。", func() {
					ui.Button("粘贴链接").OnClick(func() { a.openAdd(tabPaste) })
					ui.Button("手动填写").OnClick(func() { a.openAdd(tabManual) })
				})
			case page == "mapped":
				emptyState("还没有转为代理的节点", "在节点列表里点「＋ 转为代理」，就能得到一个填给 AdsPower 的本地端口。", func() {
					ui.Button("查看全部节点").OnClick(func() { a.page.Set("all") })
				})
			default:
				emptyState("这个订阅里没有节点", "订阅可能已经过期，或者暂时拉取失败。", func() {
					ui.Button("更新订阅").OnClick(func() { a.refresh(page) })
				})
			}
		})
	})
}

// latency is a node's last speed test as the list says it, and its color:
// fast in green, slow in amber, slower or failed in red.
func (a *app) latency(id string) (string, s.Color) {
	if a.testing.Has(id) {
		return "测速中…", pal.faint
	}
	d, ok := a.delays.Get()[id]
	switch {
	case !ok:
		return "—", pal.faint
	case d.failed:
		return "超时", pal.err
	case d.ms < 200:
		return fmt.Sprintf("%d ms", d.ms), pal.ok
	case d.ms < 500:
		return fmt.Sprintf("%d ms", d.ms), pal.warn
	}
	return fmt.Sprintf("%d ms", d.ms), pal.err
}
