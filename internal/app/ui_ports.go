package app

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"enet-tools/internal/model"
)

var portColumns = []ui.TableColumn{
	{Title: "", ID: "on", Width: 56},
	{Title: "端口", ID: "port", Width: 180},
	{Title: "节点", ID: "node", MinWidth: 150},
	{Title: "出口", ID: "exit", Width: 150},
	{Title: "活动", ID: "activity", Width: 156},
	{Title: "状态", ID: "state", Width: 150},
	{Title: "监听", ID: "listen", Width: 150},
	{Title: "", ID: "actions", Width: 48, Align: s.End},
}

// portColumnsFor is the columns that fit beside the sidebar, dropped in an
// order of our choosing: where a port listens first, then its state, which
// its dot says too (the ⋯ menu retries it), then what it carries, which
// the tray's menu says too. The port, its node and its exit always stay,
// and the node keeps room for its name.
func portColumnsFor(room float32) (set string, cols []ui.TableColumn) {
	drop := map[string]bool{}
	switch {
	case room < 760:
		set, drop["listen"], drop["state"], drop["activity"] = "compact", true, true, true
	case room < 910:
		set, drop["listen"], drop["state"] = "no-state", true, true
	case room < 1060:
		set, drop["listen"] = "no-listen", true
	default:
		set = "full"
	}
	for _, c := range portColumns {
		if !drop[c.ID] {
			cols = append(cols, c)
		}
	}
	return set, cols
}

// sortedMappings is the mappings by port, as the ports page lists them.
func (a *app) sortedMappings() []model.Mapping {
	ms := slices.Clone(a.maps.Get())
	slices.SortFunc(ms, func(x, y model.Mapping) int { return x.Port - y.Port })
	return ms
}

// portRows is the mappings the search lets through: by port, node name or
// server.
func (a *app) portRows() []model.Mapping {
	q, nodes := strings.ToLower(strings.TrimSpace(a.query.Get())), a.nodes.Get()
	var out []model.Mapping
	for _, m := range a.sortedMappings() {
		text := fmt.Sprint(m.Port)
		if n, ok := findNode(nodes, m.NodeID); ok {
			text += " " + n.Name + " " + n.Server
		}
		if q == "" || strings.Contains(strings.ToLower(text), q) {
			out = append(out, m)
		}
	}
	return out
}

// portsPage lists every port: whether it runs, its node, what it is
// doing, and where it listens. A port that needs fixing says how, beside
// its state.
func (a *app) portsPage() {
	size := ui.Current().Size()
	// The table is made again only when the window crosses a width that
	// drops or brings back a column.
	ui.DynamicOn(func() string {
		set, _ := portColumnsFor(size.Get().Width - sidebarWidth)
		return set
	}, func(string) {
		_, cols := portColumnsFor(ui.Untrack(size.Get).Width - sidebarWidth)
		a.portsTable(cols)
	})
	a.portsEmpty()
}

func (a *app) portsTable(cols []ui.TableColumn) {
	tbl := ui.Table(a.portRows, func(m model.Mapping) int { return m.Port }, cols, func(m model.Mapping, col int) {
		switch cols[col].ID {
		case "on":
			on := ui.NewSignal(m.Enabled)
			ui.Watch(on.Get, func(v, _ bool) {
				if v != m.Enabled {
					a.setEnabled(v, m.Port)
				}
			})
			ui.Switch(on, "").Label(fmt.Sprintf("端口 %d 开关", m.Port))
		case "port":
			a.portPill(m)
		case "node":
			ui.Dynamic(func() {
				n, ok := findNode(a.nodes.Get(), m.NodeID)
				if !ok {
					ui.Text("（节点已不在订阅里）").Style(nameText, s.TextColor(pal.faint))
					return
				}
				ui.Column().Style(s.MinWidth(0), s.Gap(1)).Children(func() {
					ui.Text(n.Name).Style(nameText).TooltipTruncated()
					ui.Text(protoLabel(n.Proto)+" · "+n.Server).Style(addrText, s.FontSize(11.5))
				})
			})
		case "state":
			ui.Dynamic(func() {
				st, _ := a.state(m)
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(stateText(st)).Style(s.FontSize(12.5), s.TextColor(stateInk(st)), s.NoWrap(true))
					switch st {
					case stateBusy, stateFailed:
						ui.Button("重试").Style(smallButton).OnClick(a.retry)
					case stateMissing:
						ui.Button("更换节点").Style(smallButton).OnClick(func() { a.editing.Set(m.Port) })
					}
				})
			})
		case "exit":
			a.exitCell(m)
		case "activity":
			a.activityCell(m)
		case "listen":
			where := "仅本机"
			if m.Listen != loopback {
				where = "局域网"
			}
			if m.Auth != nil && m.Auth.User != "" {
				where += " · 认证"
			}
			if m.UDP {
				where += " · UDP"
			}
			ui.Text(where).Style(noteText, s.NoWrap(true))
		case "actions":
			ui.ButtonBase().Style(rowButton).Label("更多").Tooltip("更多").
				Children(func() { ui.Icon(icMore).Style(iconSize) }).
				PopoverMenuButton(func(menu *ui.Menu) {
					menu.Item("修改…").OnClick(func() { a.editing.Set(m.Port) })
					menu.Item("复制代理地址").OnClick(func() { copyURL(m) })
					// The menu is made as it opens, from the state then.
					switch st, _ := a.state(m); st {
					case stateOn:
						menu.Item("查询出口 IP").Disabled(a.exitChecking.PeekHas(m.Port)).OnClick(func() { a.checkExits(m.Port) })
					case stateBusy, stateFailed:
						menu.Item("重试").OnClick(a.retry)
					}
					menu.Separator()
					menu.Item("删除").Danger().OnClick(func() { a.removeMappings(m.Port) })
				})
		}
	}).RowHeight(52).Label("端口").Style(s.Grow(1))
	tbl.Rows.RowStyle(s.Of(s.Hover(s.Background(pal.rowHover)), fadeColors))
}

// portsEmpty fills the table's body when it lists no port.
func (a *app) portsEmpty() {
	ui.Show(func() bool { return len(a.portRows()) == 0 }, func() {
		ui.Column().Style(overBody, emptyStyle).Children(func() {
			ui.DynamicOn(a.query.Get, func(q string) {
				if q != "" {
					emptyState(fmt.Sprintf("没有找到「%s」", q), "换个关键词，或者清除搜索。", func() {
						ui.Button("清除搜索").OnClick(func() { a.query.Set("") })
					})
					return
				}
				emptyState("还没有端口", "在节点列表里点「＋ 转为代理」，节点就有了一个本地端口，填进 AdsPower 的代理设置即可。", func() {
					ui.Button("查看全部节点").OnClick(func() { a.page.Set("all") })
				})
			})
		})
	})
}

var smallButton = s.Of(s.Height(24), s.PaddingX(8), s.FontSize(12))

// retry tries again the ports that would not open; it tells how it went.
func (a *app) retry() {
	a.reconcile()
	failed := 0
	for _, err := range a.live.Peek() {
		if err != nil {
			failed++
		}
	}
	if failed > 0 {
		ui.Current().Toast(fmt.Sprintf("还有 %d 个端口没能启动", failed))
		return
	}
	ui.Current().Toast("端口已启动")
}

// activityCell says what a port carries now: its connections over its
// rates, 空闲 for one open with nothing through it, a dash for one that is
// not open.
func (a *app) activityCell(m model.Mapping) {
	ui.Dynamic(func() {
		v := a.activity.Get()[m.Port]
		st, _ := a.state(m)
		switch {
		case st != stateOn:
			ui.Text("—").Style(addrText)
		case v.idle():
			ui.Text("空闲").Style(addrText)
		default:
			ui.Column().Style(s.MinWidth(0), s.Gap(1)).Label(fmt.Sprintf("端口 %d 的活动", m.Port)).Children(func() {
				ui.Text(fmt.Sprintf("%d 个连接", v.conns)).Style(s.FontSize(12.5), s.TextColor(pal.text), s.FontFeatures("tnum"), s.NoWrap(true))
				ui.Text(v.rates()).Style(addrText, s.FontSize(11.5))
			})
		}
	})
}

// exitCell says where a port's traffic comes out: the exit's country and
// IP, as Cloudflare sees them, asked as the port is made or from its menu.
// On a port that relays UDP it warns of a node whose UDP comes out of
// another address: a page would see one address, and WebRTC another.
func (a *app) exitCell(m model.Mapping) {
	text := func() (string, s.Color, string) {
		if a.exitChecking.Has(m.Port) {
			return "查询中…", pal.faint, ""
		}
		e, ok := a.exits.Get()[m.Port]
		switch {
		case !ok:
			return "—", pal.faint, "在 ⋯ 菜单里查询出口 IP"
		case e.err != nil:
			return "查询失败", pal.err, e.err.Error()
		}
		if u, ok := a.udps.Get()[m.NodeID]; ok && m.UDP && u.err == nil && otherAddress(e.IP, u.ip) {
			return e.where(), pal.warn, fmt.Sprintf("%s；这个节点的 UDP 从另一个地址 %s 出去，WebRTC 会显示它", e.where(), u.ip)
		}
		return e.where(), pal.text, ""
	}
	ui.Text(func() string { t, _, _ := text(); return t }).
		Style(addrText, s.Dynamic(func() s.Attr { _, c, _ := text(); return s.TextColor(c) })).
		Tooltip(func() string {
			t, _, tip := text()
			if tip == "" {
				return t
			}
			return tip
		})
}

// otherAddress reports whether x and y are two addresses of one family:
// an exit over IPv6 beside a UDP exit over IPv4 says nothing, as a node
// with both has one of each.
func otherAddress(x, y string) bool {
	a, err1 := netip.ParseAddr(x)
	b, err2 := netip.ParseAddr(y)
	return err1 == nil && err2 == nil && a.Unmap().Is4() == b.Unmap().Is4() && a.Unmap() != b.Unmap()
}
