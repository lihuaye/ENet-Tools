package app

import (
	"fmt"
	"math"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"enet-tools/internal/importer"
	"enet-tools/internal/model"
	"enet-tools/internal/protocol"
)

// The form that types a node in: any of the protocols package protocol
// describes, filled from a share link or by hand, with its config as YAML
// to read or edit, and the node it is reached through.

// manual is a form being filled.
type manual struct {
	proto *ui.Signal[string]
	// vals holds a signal for every key any protocol has, made up front:
	// fields come and go with the protocol, their values stay put.
	vals map[string]*ui.Signal[string]
	// extra is what a config read had that the form has no field for,
	// which the config made keeps.
	extra map[string]any
	// upstream is the ID of the node this one is reached through.
	upstream *ui.Signal[string]
	// yaml is the config as text; edited once the user changed it, after
	// which it is the config and the form no longer writes it.
	yaml, wrote *ui.Signal[string]
	edited      *ui.Signal[bool]
	tried       *ui.Signal[bool] // saving was tried: required fields say so
	failed      *ui.Signal[string]
	adv, raw    *ui.Signal[bool]
	// editing is the node being changed, "" for a new one.
	editing string
	// labelW is the width of the column of labels (labelColumn).
	labelW float32
}

// allKeys is every field key of every protocol, and the form's own.
var allKeys = func() []string {
	ks := []string{protocol.KeyName, protocol.KeyServer, protocol.KeyPort}
	for _, p := range protocol.All() {
		for _, f := range p.Fields {
			if !slices.Contains(ks, f.Key) {
				ks = append(ks, f.Key)
			}
		}
	}
	return ks
}()

// newManual is a form for a new node of the first protocol, or for the
// node n (its ID set) as it is.
func newManual(n model.Node) *manual {
	f := &manual{
		proto:    ui.NewSignal(protocol.All()[0].ID),
		vals:     map[string]*ui.Signal[string]{},
		extra:    map[string]any{},
		upstream: ui.NewSignal(n.Upstream),
		yaml:     ui.NewSignal(""),
		wrote:    ui.NewSignal(""),
		edited:   ui.NewSignal(false),
		tried:    ui.NewSignal(false),
		failed:   ui.NewSignal(""),
		adv:      ui.NewSignal(n.Upstream != ""),
		raw:      ui.NewSignal(false),
		editing:  n.ID,
	}
	start := protocol.All()[0].Defaults()
	if p, v, extra := protocol.FromConfig(n.Config); p != nil {
		f.proto, start, f.extra = ui.NewSignal(p.ID), v, extra
	}
	for _, k := range allKeys {
		f.vals[k] = ui.NewSignal(start[k])
	}
	return f
}

// fill puts a protocol and its values in the form (a share link's, or the
// defaults of one chosen); the name, server and port stay unless given.
func (f *manual) fill(p *protocol.Protocol, v protocol.Values, extra map[string]any) {
	keep := []string{protocol.KeyName, protocol.KeyServer, protocol.KeyPort}
	for _, k := range allKeys {
		if slices.Contains(keep, k) && v[k] == "" {
			continue
		}
		f.vals[k].Set(v[k])
	}
	f.extra = extra
	f.proto.Set(p.ID)
	f.tried.Set(false)
	f.failed.Set("")
}

func (f *manual) protocol() *protocol.Protocol { return protocol.Find(f.proto.Get()) }

// values reads the form, in a binding.
func (f *manual) values() protocol.Values {
	v := protocol.Values{}
	for k, sig := range f.vals {
		v[k] = sig.Get()
	}
	return v
}

func (f *manual) config() map[string]any { return f.protocol().Build(f.values(), f.extra) }

// manualTab types a new node in.
func (a *app) manualTab() {
	f := newManual(model.Node{})
	ui.Column().Style(s.Gap(10), s.PaddingTop(12)).Children(func() {
		a.linkFill(f)
		a.manualForm(f)
		a.manualFoot(f, func() { a.adding.Set(false) })
	})
}

// editNodeDialog changes a node added on its own (a.editingNode), keeping
// its ID, and so its port.
func (a *app) editNodeDialog() {
	ui.DialogFor(a.editingNode, func(id string, panel ui.Element) {
		panel.Style(s.Width(600), s.MaxWidth(640))
		n, _ := findNode(a.nodes.Peek(), id)
		f := newManual(n)
		ui.Text("编辑节点").Style(dialogTitle)
		a.manualForm(f)
		a.manualFoot(f, func() { a.editingNode.Set("") })
	})
}

// linkFill fills the form from a share link, to change from there.
func (a *app) linkFill(f *manual) {
	link := ui.NewSignal("")
	fill := func() {
		nodes, errs := importer.Parse([]byte(strings.TrimSpace(link.Peek())), model.SourceManual)
		if len(nodes) == 0 {
			msg := "没有识别到节点"
			if len(errs) > 0 {
				msg = errs[0].Error()
			}
			f.failed.Set(msg)
			return
		}
		p, v, extra := protocol.FromConfig(nodes[0].Config)
		if p == nil {
			f.failed.Set(fmt.Sprintf("还不能手动编辑 %s 节点，请用「粘贴链接」添加", protoLabel(nodes[0].Proto)))
			return
		}
		f.fill(p, v, extra)
		link.Set("")
		ui.Current().Toast("已从链接填好，可以继续修改")
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.TextInput(link).Placeholder("从分享链接填充（可选）：粘贴 vless:// anytls:// hy2:// …").
			OnSubmit(fill).Style(s.Grow(1)).Label("分享链接")
		ui.Button("填充").Disabled(func() bool { return strings.TrimSpace(link.Get()) == "" }).OnClick(fill)
	})
}

var (
	sectionNames = map[protocol.Section]string{protocol.Auth: "认证", protocol.Transport: "传输", protocol.TLS: "TLS"}
	formScroll   = s.Width(s.Fill)
	protoNote    = s.Of(s.FontSize(12.5), s.TextColor(pal.sub), s.Padding(8, 10), s.Radius(8), s.Background(pal.well))
	sectionHead  = s.Of(s.FontWeight(s.Semibold), s.TextColor(pal.text), s.MarginTop(4))
)

// The form's labels sit in a column of one width, so that controls line
// up whatever labels show: MyGo's Form sizes its column to the longest
// label showing, which moved every control as the protocol or a choice
// brought a longer label in or took it away. The width is measured, not
// written down: a label 82 DIPs wide on macOS is 84 on Windows and 102
// on Linux, whose fonts are wider.

// foldIndent is how far MyGo's Collapsible (v1.0.0-beta.5) indents what
// it holds: the rows folded under 高级选项 take that off their labels, so
// that their controls line up with the others.
const foldIndent = 22

var (
	rowLabel = s.Of(s.NoShrink(true), s.TextAlign(s.End), s.SingleLine(true), s.Ellipsis("…"),
		s.TextColor(pal.text), s.PaddingTop(6))
	rowNote  = s.Of(s.FontSize(12), s.TextColor(pal.sub), s.MaxWidth(400))
	rowError = s.Of(s.FontSize(12), s.TextColor(pal.err), s.MaxWidth(400))
)

// formRow is one field of the form: its label, in a column w wide (none for a check box,
// which says its own words) in the column of labels, its control beside
// it, with its note and its error below. The label names the control and
// a click on it focuses it, as a Field's does.
func formRow(w float32, label string, control func() ui.Element, note string, problem func() string) {
	ui.Row().Style(s.Gap(12), s.Align(s.Start), s.Width(s.Fill)).Children(func() {
		var lbl ui.Element
		named := label != ""
		if named {
			lbl = ui.Text(label).Style(rowLabel, s.Width(w)).TooltipTruncated()
		} else {
			ui.Box().Style(s.Width(w), s.NoShrink(true))
		}
		ui.Column().Style(s.Gap(4), s.MinWidth(0), s.Grow(1), s.Align(s.Start)).Children(func() {
			ctl := control()
			if named {
				ctl.LabelledBy(lbl)
			}
			if problem != nil {
				ctl.Invalid(func() bool { return problem() != "" })
				ui.Show(func() bool { return problem() != "" }, func() {
					ctl.ErrorMessage(ui.Text(problem).Style(rowError))
				})
			}
			if note != "" {
				ctl.DescribedBy(ui.Text(note).Style(rowNote))
			}
		})
	})
}

// section is a group of the form's rows under its name.
func section(name string, rows func()) {
	ui.Column().Role(ui.RoleGroup).Label(name).Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Text(name).Style(sectionHead)
		rows()
	})
}

// labelColumn is the width of the form's column of labels in c's fonts:
// that of its longest label, of any protocol, those folded under 高级选项
// with the fold's indent. Check boxes say their words beside the box, out
// of the column.
func labelColumn(c *ui.Context) float32 {
	var w float32
	measure := func(label string, indent float32) {
		w = max(w, float32(math.Ceil(float64(c.ShapeText(label, rowLabel, 0).Width)))+indent)
	}
	for _, l := range []string{"协议", "名称", "服务器", "端口"} {
		measure(l, 0)
	}
	measure("前置节点", foldIndent)
	for _, p := range protocol.All() {
		for _, fd := range p.Fields {
			switch {
			case fd.Kind == protocol.Bool:
			case fd.Section == protocol.Advanced:
				measure(fd.Label, foldIndent)
			default:
				measure(fd.Label, 0)
			}
		}
	}
	return w
}

// manualForm is the form's fields: the protocol and address, then its
// sections, its advanced options and its YAML, folded.
func (a *app) manualForm(f *manual) {
	f.labelW = labelColumn(ui.Current())
	// The YAML follows the form until the user edits it.
	ui.Watch(func() string { return protocol.YAML(f.config()) }, func(text, _ string) {
		if !f.edited.Peek() {
			f.wrote.Set(text)
			f.yaml.Set(text)
		}
	})
	ui.Watch(f.yaml.Get, func(text, _ string) {
		if text != f.wrote.Peek() {
			f.edited.Set(true)
		}
	})
	size := ui.Current().Size()
	ui.ScrollView().Style(formScroll, s.Dynamic(func() s.Attr {
		// As tall as the window leaves room for, past the dialog's head and foot.
		return s.MaxHeight(max(240, size.Get().Height-300))
	})).Children(func() {
		ui.Column().Style(s.Gap(12), s.PaddingEnd(12)).Children(func() {
			formRow(f.labelW, "协议", func() ui.Element { return a.protoSelect(f) }, "", nil)
			formRow(f.labelW, "名称", func() ui.Element {
				return ui.TextInput(f.vals[protocol.KeyName]).Placeholder("例如：美国自建").Style(s.Width(280)).Label("名称")
			}, "", nil)
			formRow(f.labelW, "服务器", func() ui.Element {
				return ui.TextInput(f.vals[protocol.KeyServer]).Placeholder("域名或 IP").Style(s.Width(280)).Label("服务器")
			}, "", func() string { return f.required(protocol.KeyServer) })
			formRow(f.labelW, "端口", func() ui.Element {
				return ui.TextInput(f.vals[protocol.KeyPort]).Style(s.Width(100)).Label("端口")
			}, "", func() string { return f.required(protocol.KeyPort) })
			ui.DynamicOn(f.proto.Get, func(id string) {
				p := protocol.Find(id)
				if p.Note != "" {
					ui.Text(p.Note).Style(protoNote)
				}
				for _, sec := range []protocol.Section{protocol.Auth, protocol.Transport, protocol.TLS} {
					if fields := inSection(p, sec); len(fields) > 0 {
						section(sectionNames[sec], func() {
							for _, fd := range fields {
								a.manualField(f, fd)
							}
						})
					}
				}
			})
			ui.Collapsible("高级选项", f.adv, func() {
				ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
					formRow(f.labelW-foldIndent, "前置节点", func() ui.Element { return a.upstreamSelect(f) },
						"先连接前置节点，再经它连接这个节点。常见用法：经机场节点连接住宅 IP 的 SOCKS5。", nil)
					ui.DynamicOn(f.proto.Get, func(id string) {
						for _, fd := range inSection(protocol.Find(id), protocol.Advanced) {
							a.manualFieldAt(f.labelW-foldIndent, f, fd)
						}
					})
				})
			})
			ui.Collapsible("配置（mihomo YAML，可直接编辑）", f.raw, func() {
				ui.TextArea(f.yaml).Lines(6, 16).Style(s.Width(s.Fill), s.Font("monospace"), s.FontSize(12)).Label("配置")
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MarginTop(6)).Children(func() {
					ui.Text(func() string {
						if f.edited.Get() {
							return "已手动编辑：保存时以这里为准，表单的修改不再同步过来。"
						}
						return "表单没有的参数可以直接加在这里，保存时由内核检查。"
					}).Style(noteText, s.Grow(1))
					ui.Show(f.edited.Get, func() {
						ui.Button("按表单重新生成").Style(smallButton).OnClick(func() {
							f.edited.Set(false)
							text := protocol.YAML(ui.Untrack(f.config))
							f.wrote.Set(text)
							f.yaml.Set(text)
						})
					})
				})
			})
		})
	})
}

func inSection(p *protocol.Protocol, sec protocol.Section) []protocol.Field {
	var out []protocol.Field
	for _, fd := range p.Fields {
		if fd.Section == sec {
			out = append(out, fd)
		}
	}
	return out
}

// required says a required field left empty is, once saving was tried.
func (f *manual) required(key string) string {
	if f.tried.Get() && !f.edited.Get() && slices.Contains(f.protocol().Missing(f.values()), key) {
		return "必填"
	}
	return ""
}

// protoSelect chooses the protocol, grouped as the list is: choosing one
// starts its fields from their defaults.
func (a *app) protoSelect(f *manual) ui.Element {
	var labels []string
	for _, g := range protocol.Groups {
		for _, p := range protocol.All() {
			if p.Group == g {
				labels = append(labels, p.Label)
			}
		}
	}
	byLabel := func(l string) *protocol.Protocol {
		for _, p := range protocol.All() {
			if p.Label == l {
				return p
			}
		}
		return nil
	}
	chosen := ui.NewSignal(protocol.Find(f.proto.Peek()).Label)
	ui.Watch(func() string { return protocol.Find(f.proto.Get()).Label }, func(l, _ string) { chosen.Set(l) })
	ui.Watch(chosen.Get, func(l, _ string) {
		if p := byLabel(l); p != nil && p.ID != f.proto.Peek() {
			f.fill(p, p.Defaults(), map[string]any{})
		}
	})
	return ui.Select(chosen, labels).Style(s.Width(200)).Label("协议")
}

// manualField is one field, showing while it applies. A check box says
// its own words beside it, out of the column of labels.
func (a *app) manualField(f *manual, fd protocol.Field) { a.manualFieldAt(f.labelW, f, fd) }

func (a *app) manualFieldAt(w float32, f *manual, fd protocol.Field) {
	label := fd.Label
	if fd.Kind == protocol.Bool {
		label = ""
	}
	ui.Show(func() bool { return fd.Shows(f.values()) }, func() {
		formRow(w, label, func() ui.Element { return a.manualControl(f, fd) }, fd.Note,
			func() string { return f.required(fd.Key) })
	})
}

func (a *app) manualControl(f *manual, fd protocol.Field) ui.Element {
	sig := f.vals[fd.Key]
	switch fd.Kind {
	case protocol.Bool:
		on := ui.NewSignal(sig.Peek() == "true")
		ui.Watch(on.Get, func(v, _ bool) {
			if v {
				sig.Set("true")
			} else {
				sig.Set("")
			}
		})
		ui.Watch(func() bool { return sig.Get() == "true" }, func(v, _ bool) { on.Set(v) })
		return ui.Checkbox(on, fd.Label)
	case protocol.Select:
		labels := make([]string, len(fd.Options))
		for i, o := range fd.Options {
			labels[i] = o.Label
		}
		labelOf := func(v string) string {
			for _, o := range fd.Options {
				if o.Value == v {
					return o.Label
				}
			}
			return v
		}
		shown := ui.NewSignal(labelOf(sig.Peek()))
		ui.Watch(func() string { return labelOf(sig.Get()) }, func(l, _ string) { shown.Set(l) })
		ui.Watch(shown.Get, func(l, _ string) {
			for _, o := range fd.Options {
				if o.Label == l && o.Value != sig.Peek() {
					sig.Set(o.Value)
				}
			}
		})
		return ui.Select(shown, labels).Style(s.Width(240)).Label(fd.Label)
	case protocol.TextArea:
		return ui.TextArea(sig).Lines(3, 8).Placeholder(fd.Placeholder).Style(s.Width(360), s.FontSize(12)).Label(fd.Label)
	}
	return ui.TextInput(sig).Placeholder(fd.Placeholder).Password(fd.Kind == protocol.Secret).
		Label(fd.Label).Style(s.Width(fieldWidth(fd)))
}

func fieldWidth(fd protocol.Field) float32 {
	switch {
	case fd.Kind == protocol.Number:
		return 120
	case fd.Key == "uuid", fd.Kind == protocol.List, strings.Contains(fd.Key, "key"):
		return 360
	}
	return 280
}

// upstreamSelect chooses the node this one is reached through: any other,
// but one reached through this one, which would go round in a circle.
func (a *app) upstreamSelect(f *manual) ui.Element {
	const direct = "无（直连节点服务器）"
	nodes := a.nodes.Peek()
	var choices []model.Node
	for _, n := range nodes {
		if n.ID == f.editing || (f.editing != "" && reachedThrough(nodes, n, f.editing)) {
			continue
		}
		choices = append(choices, n)
	}
	labels, ids := nodeChoices(choices)
	labels = append([]string{direct}, labels...)
	ids = append([]string{""}, ids...)
	first := direct
	if i := slices.Index(ids, f.upstream.Peek()); i >= 0 {
		first = labels[i]
	}
	shown := ui.NewSignal(first)
	ui.Watch(shown.Get, func(l, _ string) {
		if i := slices.Index(labels, l); i >= 0 {
			f.upstream.Set(ids[i])
		}
	})
	return ui.Select(shown, labels).Style(s.Width(360)).Label("前置节点")
}

// reachedThrough reports whether n is reached through the node with id.
func reachedThrough(nodes []model.Node, n model.Node, id string) bool {
	seen := map[string]bool{}
	for up := n.Upstream; up != "" && !seen[up]; {
		if up == id {
			return true
		}
		seen[up] = true
		next, ok := findNode(nodes, up)
		if !ok {
			break
		}
		up = next.Upstream
	}
	return false
}

// manualFoot saves the node: checked by mihomo, refused when it is one
// already here; close closes the dialog.
func (a *app) manualFoot(f *manual, close func()) {
	// What kept the node from being saved; "missing" goes once filled.
	problem := func() string {
		if msg := f.failed.Get(); msg != "" {
			return msg
		}
		if f.tried.Get() && !f.edited.Get() && len(f.protocol().Missing(f.values())) > 0 {
			return "还有必填项没有填。"
		}
		return ""
	}
	ui.Show(func() bool { return problem() != "" }, func() { ui.Text(problem).Style(errorText) })
	save := func() {
		f.tried.Set(true)
		f.failed.Set("")
		if !f.edited.Peek() && len(ui.Untrack(func() []string { return f.protocol().Missing(f.values()) })) > 0 {
			return // problem says so
		}
		var (
			cfg map[string]any
			err error
		)
		if f.edited.Peek() {
			cfg, err = protocol.ParseYAML(f.yaml.Peek())
		} else {
			cfg = ui.Untrack(f.config)
		}
		if err != nil {
			f.failed.Set(err.Error())
			return
		}
		n, err := importer.FromConfig(cfg, model.SourceManual)
		if err != nil {
			f.failed.Set(err.Error())
			return
		}
		n.Upstream = f.upstream.Peek()
		for _, x := range a.nodes.Peek() {
			if x.Fingerprint == n.Fingerprint && x.ID != f.editing {
				f.failed.Set(fmt.Sprintf("这个节点已经添加过了：「%s」。", x.Name))
				return
			}
		}
		if f.editing != "" {
			a.replaceNode(f.editing, n)
			close()
			ui.Current().Toast("已保存节点")
			return
		}
		n.ID = importer.NewID()
		a.nodes.Update(func(ns []model.Node) []model.Node { return append(slices.Clone(ns), n) })
		a.saveNodes()
		close()
		a.page.Set(model.SourceManual)
		ui.Current().Toast("已添加节点")
	}
	ui.Row().Style(dialogFoot).Children(func() {
		ui.Button("取消").OnClick(close)
		label := "添加节点"
		if f.editing != "" {
			label = "保存"
		}
		ui.PrimaryButton(label).OnClick(save)
	})
}

// replaceNode puts n in place of the node with id, keeping its ID, so its
// port forwards to it, opened again on what changed.
func (a *app) replaceNode(id string, n model.Node) {
	a.nodes.Update(func(ns []model.Node) []model.Node {
		out := slices.Clone(ns)
		for i := range out {
			if out[i].ID == id {
				n.ID, n.Source = id, out[i].Source
				out[i] = n
			}
		}
		return out
	})
	a.saveNodes()
	a.reconcile()
}
