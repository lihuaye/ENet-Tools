package app

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"enet-tools/internal/model"
)

var portColumns = []ui.TableColumn{
	{Title: "", ID: "on", Width: 56},
	{Title: "端口", ID: "port", Width: 196},
	{Title: "节点", ID: "node", MinWidth: 180},
	{Title: "状态", ID: "state", Width: 168},
	{Title: "监听", ID: "listen", Width: 120},
	{Title: "", ID: "actions", Width: 48, Align: s.End},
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
	tbl := ui.Table(a.portRows, func(m model.Mapping) int { return m.Port }, portColumns, func(m model.Mapping, col int) {
		switch portColumns[col].ID {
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
		case "listen":
			where := "仅本机"
			if m.Listen != loopback {
				where = "局域网"
			}
			if m.Auth != nil && m.Auth.User != "" {
				where += " · 认证"
			}
			ui.Text(where).Style(noteText, s.NoWrap(true))
		case "actions":
			ui.ButtonBase().Style(rowButton).Label("更多").Tooltip("更多").
				Children(func() { ui.Icon(icMore).Style(iconSize) }).
				PopoverMenuButton(func(menu *ui.Menu) {
					menu.Item("修改…").OnClick(func() { a.editing.Set(m.Port) })
					menu.Item("复制代理地址").OnClick(func() { copyURL(m) })
					menu.Separator()
					menu.Item("删除").Danger().OnClick(func() { a.removeMappings(m.Port) })
				})
		}
	}).RowHeight(52).Label("端口").Style(s.Grow(1))
	tbl.Rows.RowStyle(s.Of(s.Hover(s.Background(pal.rowHover)), fadeColors))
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
