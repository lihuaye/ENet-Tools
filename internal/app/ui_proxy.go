package app

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"enet-tools/internal/engine"
	"enet-tools/internal/model"
)

// The dialogs that give a node a port, change a port, and give ports to
// the nodes checked. A port given is checked as it is typed: in range, not
// another mapping's, not held by another program.

var proxyTypes = []model.ProxyType{model.Mixed, model.SOCKS5, model.HTTP}

var (
	dialogWidth = s.Width(460)
	dialogTitle = s.Of(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(pal.text))
	dialogFoot  = s.Of(s.Gap(8), s.Justify(s.End), s.MarginTop(8), s.Width(s.Fill))
	urlPreview  = s.Of(s.FontSize(12.5), s.FontFeatures("tnum"), s.TextColor(pal.sub), s.Padding(8, 10), s.Radius(8),
		s.Background(pal.well), s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"))
)

// draft is a mapping being edited in a dialog.
type draft struct {
	typ  *ui.Signal[int] // index in proxyTypes
	port *ui.Signal[string]
	lan  *ui.Signal[int] // 0 this computer, 1 the local network
	user *ui.Signal[string]
	pass *ui.Signal[string]
	node *ui.Signal[string] // the node's ID
	udp  *ui.Signal[bool]   // 转发 UDP, which an HTTP port has none of
}

func newDraft(m model.Mapping) *draft {
	port, lan, user, pass := "", 0, "", ""
	if m.Port != 0 {
		port = strconv.Itoa(m.Port)
	}
	if m.Listen == anyAddress {
		lan = 1
	}
	if m.Auth != nil {
		user, pass = m.Auth.User, m.Auth.Pass
	}
	return &draft{
		typ:  ui.NewSignal(max(0, indexType(m.Type))),
		port: ui.NewSignal(port),
		lan:  ui.NewSignal(lan),
		user: ui.NewSignal(user),
		pass: ui.NewSignal(pass),
		node: ui.NewSignal(m.NodeID),
		udp:  ui.NewSignal(m.UDP),
	}
}

func indexType(t model.ProxyType) int {
	for i, x := range proxyTypes {
		if x == t {
			return i
		}
	}
	return -1
}

// mapping is the draft as a mapping, reading its signals; port is 0 while
// what was typed is no number.
func (d *draft) mapping() model.Mapping {
	port, _ := strconv.Atoi(strings.TrimSpace(d.port.Get()))
	m := model.Mapping{Port: port, Type: proxyTypes[d.typ.Get()], NodeID: d.node.Get(), Listen: loopback}
	if d.lan.Get() == 1 {
		m.Listen = anyAddress
	}
	if u, p := strings.TrimSpace(d.user.Get()), d.pass.Get(); u != "" || p != "" {
		m.Auth = &model.Auth{User: u, Pass: p}
	}
	// The switch keeps what it was set to under a type that hides it.
	m.UDP = d.udp.Get() && m.Type != model.HTTP
	return m
}

// portError is why the draft's port cannot be had, "" when it can; own is
// the port the mapping has now, 0 for a new one.
func (a *app) portError(d *draft, own int) string {
	if _, err := strconv.Atoi(strings.TrimSpace(d.port.Get())); err != nil {
		return "请输入端口号"
	}
	if err := a.checker().Check(d.mapping().Port, a.taken(own), own); err != nil {
		return err.Error()
	}
	return ""
}

// authError is why the draft's credentials won't do, "" when they will:
// a port on the local network needs both.
func authError(d *draft) string {
	m := d.mapping()
	if m.Listen != loopback && (m.Auth == nil || m.Auth.User == "" || m.Auth.Pass == "") {
		return engine.ErrAuthRequired.Error()
	}
	return ""
}

// randomPassword is a password for a port on the local network, which the
// user can keep or change.
func randomPassword() string {
	const letters = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = letters[int(b[i])%len(letters)]
	}
	return string(b)
}

// draftFields are the fields every port dialog has.
func (a *app) draftFields(d *draft, own int) {
	// The local network needs credentials: going to it fills in some.
	ui.Watch(d.lan.Get, func(v, _ int) {
		if v == 1 && d.user.Peek() == "" && d.pass.Peek() == "" {
			d.user.Set("enet")
			d.pass.Set(randomPassword())
		}
	})
	ui.Field("类型", func() {
		ui.Segmented(d.typ, "Mixed", "SOCKS5", "HTTP").Label("代理类型").Style(s.AlignSelf(s.Start))
	}).Description("Mixed 同时支持 SOCKS5 和 HTTP，一般选它。")
	a.udpField(d.typ, d.udp, d.node.Get)
	ui.Field("端口", func() {
		ui.TextInput(d.port).Style(s.Width(120)).Label("端口")
	}).Error(func() string { return a.portError(d, own) })
	ui.Field("监听", func() {
		ui.Segmented(d.lan, "仅本机", "局域网").Label("监听").Style(s.AlignSelf(s.Start))
	}).Description(func() string {
		if d.lan.Get() == 1 {
			return "局域网里的其他设备也能使用这个端口，必须设置账号密码。"
		}
		return "只有这台电脑上的程序能使用这个端口。"
	})
	ui.Show(func() bool { return d.lan.Get() == 1 }, func() {
		ui.Field("账号", func() { ui.TextInput(d.user).Style(s.Width(200)).Label("账号") })
		ui.Field("密码", func() { ui.TextInput(d.pass).Style(s.Width(200)).Label("密码") }).
			Error(func() string { return authError(d) })
	})
}

// udpField is the switch for 转发 UDP, for the types that have UDP. It
// says what the switch does and, for a port of one node, what is known of
// that node's UDP; turned on for a node not tried yet, it has it tried.
// Nothing is refused for a node whose UDP does not work: the port then
// tells its clients so, and the user may know the node better.
func (a *app) udpField(typ *ui.Signal[int], on *ui.Signal[bool], node func() string) {
	if node != nil {
		ui.Watch(func() string {
			if !on.Get() || proxyTypes[typ.Get()] == model.HTTP {
				return ""
			}
			return node()
		}, func(id, _ string) {
			if _, tried := a.udps.Peek()[id]; id != "" && !tried {
				a.checkUDP(id)
			}
		})
	}
	ui.Show(func() bool { return proxyTypes[typ.Get()] != model.HTTP }, func() {
		ui.Field("UDP", func() { ui.Switch(on, "").Label("转发 UDP") }).Description(func() string {
			note := "关闭时端口会拒绝 UDP 请求，浏览器的 WebRTC 等 UDP 流量不经过这个端口。"
			if on.Get() {
				note = "浏览器的 UDP（如 WebRTC）也经节点转发。"
			}
			if node == nil {
				return note
			}
			return note + a.udpAdvice(node())
		})
	})
}

// udpAdvice is what the last check of a node's UDP says to one deciding
// whether its port should relay UDP, "" when nothing is known.
func (a *app) udpAdvice(id string) string {
	if a.udpChecking.Has(id) {
		return "正在检测这个节点的 UDP…"
	}
	u, ok := a.udps.Get()[id]
	switch {
	case !ok:
		return ""
	case errors.Is(u.err, engine.ErrNoUDP):
		return "这个节点不支持 UDP：即使开启，端口也会拒绝 UDP 请求。"
	case u.err != nil:
		return "刚才检测这个节点的 UDP 不通，开启后 UDP 可能用不了。"
	}
	return "这个节点的 UDP 可用，出口 " + u.ip + "。"
}

// preview is the address the port will have, as it is copied.
func preview(d *draft) {
	ui.Text(func() string {
		m := d.mapping()
		if m.Port == 0 {
			return "—"
		}
		return proxyURL(m)
	}).Style(urlPreview).Label("代理地址")
}

// proxyDialog gives the node being proxied (a.proxying) a port: the next
// free one by default, of the default type. Creating it copies its address.
func (a *app) proxyDialog() {
	ui.DialogFor(a.proxying, func(id string, panel ui.Element) {
		panel.Style(dialogWidth)
		n, _ := findNode(a.nodes.Peek(), id)
		st := a.settings.Peek()
		port, _ := a.checker().Next(st.PortFrom, a.taken(0))
		d := newDraft(model.Mapping{Port: port, Type: st.DefaultType, NodeID: id, Listen: st.DefaultListen, UDP: st.DefaultUDP})
		ui.Text("转为代理").Style(dialogTitle)
		ui.Text(n.Name).Style(noteText, s.SingleLine(true), s.Ellipsis("…")).TooltipTruncated()
		ui.Form(func() { a.draftFields(d, 0) })
		preview(d)
		bad := func() bool { return a.portError(d, 0) != "" || authError(d) != "" }
		create := func() {
			if bad() {
				return
			}
			m := ui.Untrack(d.mapping)
			if err := a.addMapping(m); err != nil {
				ui.Current().Toast(err.Error())
				return
			}
			a.proxying.Set("")
			copyURL(m)
		}
		ui.Row().Style(dialogFoot).Children(func() {
			ui.Button("取消").OnClick(func() { a.proxying.Set("") })
			ui.PrimaryButton("创建并复制地址").Disabled(bad).OnClick(create)
		})
	})
}

// editDialog changes the mapping at a.editing: its type, port, listening,
// credentials, or its node, as a port whose node is gone needs.
func (a *app) editDialog() {
	ui.DialogFor(a.editing, func(port int, panel ui.Element) {
		panel.Style(dialogWidth)
		var cur model.Mapping
		for _, m := range a.maps.Peek() {
			if m.Port == port {
				cur = m
			}
		}
		d := newDraft(cur)
		labels, ids := nodeChoices(a.nodes.Peek())
		first := ""
		for i, id := range ids {
			if id == cur.NodeID {
				first = labels[i]
			}
		}
		choice := ui.NewSignal(first)
		ui.Watch(choice.Get, func(v, _ string) {
			for i, l := range labels {
				if l == v {
					d.node.Set(ids[i])
				}
			}
		})
		nodeGone := func() bool { _, ok := findNode(a.nodes.Peek(), d.node.Get()); return !ok }
		ui.Text(fmt.Sprintf("修改端口 %d", port)).Style(dialogTitle)
		ui.Form(func() {
			ui.Field("节点", func() {
				ui.Select(choice, labels).Style(s.Width(280)).Label("节点")
			}).Error(func() string {
				if nodeGone() {
					return "原来的节点已不在订阅里，请换一个节点。端口号不变，浏览器环境不用改。"
				}
				return ""
			})
			a.draftFields(d, port)
		})
		preview(d)
		bad := func() bool { return nodeGone() || a.portError(d, port) != "" || authError(d) != "" }
		save := func() {
			if bad() {
				return
			}
			m := ui.Untrack(d.mapping)
			if err := a.updateMapping(port, m); err != nil {
				ui.Current().Toast(err.Error())
				return
			}
			a.editing.Set(0)
			ui.Current().Toast("已保存")
		}
		ui.Row().Style(dialogFoot).Children(func() {
			ui.Button("取消").OnClick(func() { a.editing.Set(0) })
			ui.PrimaryButton("保存").Disabled(bad).OnClick(save)
		})
	})
}

// nodeChoices are the nodes as a select lists them, each label naming one
// node alone, with their IDs.
func nodeChoices(nodes []model.Node) (labels, ids []string) {
	seen := map[string]int{}
	for _, n := range nodes {
		l := fmt.Sprintf("%s（%s:%d）", n.Name, n.Server, n.Port)
		if seen[l]++; seen[l] > 1 {
			l += fmt.Sprintf(" #%d", seen[l])
		}
		labels, ids = append(labels, l), append(ids, n.ID)
	}
	return labels, ids
}

// batchDialog gives the nodes checked a port each, from a first port up,
// skipping ports taken and nodes that have one. Creating them copies
// their addresses, one a line, for importing them all at once.
func (a *app) batchDialog() {
	ui.Dialog(a.batchProxy, func(panel ui.Element) {
		panel.Style(dialogWidth)
		st := a.settings.Peek()
		first, _ := a.checker().Next(st.PortFrom, a.taken(0))
		typ := ui.NewSignal(max(0, indexType(st.DefaultType)))
		udp := ui.NewSignal(st.DefaultUDP)
		from := ui.NewSignal(strconv.Itoa(first))
		var ids []string
		for _, n := range a.nodes.Peek() {
			if a.sel.PeekHas(n.ID) {
				ids = append(ids, n.ID)
			}
		}
		planned := ui.NewMemoFunc(func() plan {
			f, err := strconv.Atoi(strings.TrimSpace(from.Get()))
			if err != nil {
				return plan{err: fmt.Errorf("请输入端口号")}
			}
			return a.planBatch(ids, proxyTypes[typ.Get()], udp.Get(), f)
		}, nil)
		ui.Text(fmt.Sprintf("为 %d 个节点转为代理", len(ids))).Style(dialogTitle)
		ui.Form(func() {
			ui.Field("类型", func() { ui.Segmented(typ, "Mixed", "SOCKS5", "HTTP").Label("代理类型").Style(s.AlignSelf(s.Start)) })
			a.udpField(typ, udp, nil)
			ui.Field("起始端口", func() { ui.TextInput(from).Style(s.Width(120)).Label("起始端口") }).
				Error(func() string {
					if err := planned.Get().err; err != nil {
						return err.Error()
					}
					return ""
				})
		})
		ui.Text(func() string {
			p := planned.Get()
			if len(p.maps) == 0 {
				if p.skipped > 0 {
					return "勾选的节点都已经有代理了。"
				}
				return ""
			}
			out := fmt.Sprintf("将分配端口 %d–%d，只监听本机，已被占用的端口会跳过。", p.maps[0].Port, p.maps[len(p.maps)-1].Port)
			if p.skipped > 0 {
				out += fmt.Sprintf("另有 %d 个节点已经有代理，不重复创建。", p.skipped)
			}
			return out
		}).Style(noteText, s.MaxWidth(420))
		bad := func() bool { p := planned.Get(); return p.err != nil || len(p.maps) == 0 }
		create := func() {
			p := planned.Peek()
			if p.err != nil || len(p.maps) == 0 {
				return
			}
			a.addMappings(p.maps)
			a.batchProxy.Set(false)
			a.endBatch()
			var lines []string
			for _, m := range p.maps {
				lines = append(lines, proxyURL(m))
			}
			c := ui.Current()
			c.WriteClipboard(strings.Join(lines, "\n") + "\n")
			c.Toast(fmt.Sprintf("已创建 %d 个端口，代理地址已复制", len(p.maps)))
		}
		ui.Row().Style(dialogFoot).Children(func() {
			ui.Button("取消").OnClick(func() { a.batchProxy.Set(false) })
			ui.PrimaryButton(func() string {
				if n := len(planned.Get().maps); n > 0 {
					return fmt.Sprintf("创建 %d 个端口", n)
				}
				return "创建端口"
			}).Disabled(bad).OnClick(create)
		})
	})
}
