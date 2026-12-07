package app

import (
	"errors"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"enet-tools/internal/importer"
	"enet-tools/internal/model"
)

// The tabs of the dialog that adds nodes.
const (
	tabSubscription = iota
	tabPaste
	tabQR
	tabManual
)

func (a *app) openAdd(tab int) {
	a.qrLinks.Set("")
	a.qrFailed.Set("")
	a.addTab.Set(tab)
	a.adding.Set(true)
}

var errorText = s.Of(s.FontSize(12.5), s.TextColor(pal.err), s.MaxWidth(460))

// addDialog adds nodes: a subscription's, or links pasted.
func (a *app) addDialog() {
	ui.Dialog(a.adding, func(panel ui.Element) {
		// The form for typing a node in needs the room.
		panel.Style(s.Dynamic(func() s.Attr {
			if a.addTab.Get() == tabManual {
				return s.Of(s.Width(600), s.MaxWidth(640))
			}
			return s.Width(520)
		}))
		// ⌘V on the QR tab pastes a screenshot. Made here: a shortcut made
		// in a tab's panel never ran. On the other tabs a focused text
		// field takes ⌘V first, as it should.
		ui.Shortcut(ui.Cmd, ui.KeyV, func() {
			if a.addTab.Peek() == tabQR {
				a.qrPaste()
			}
		})
		ui.Text("添加节点").Style(dialogTitle)
		ui.Tabs(a.addTab, "订阅链接", "粘贴链接", "二维码图片", "手动填写").Label("添加方式")
		ui.TabPanels(a.addTab, a.subscriptionTab, a.pasteTab, a.qrTab, a.manualTab).Style(s.Width(s.Fill))
	})
}

// subscriptionTab fetches a subscription; it adds it only once it serves
// nodes, and says what went wrong otherwise.
func (a *app) subscriptionTab() {
	link, name := ui.NewSignal(""), ui.NewSignal("")
	busy, failed := ui.NewSignal(false), ui.NewSignal("")
	ui.Column().Style(s.Gap(12), s.PaddingTop(12)).Children(func() {
		ui.Form(func() {
			ui.Field("订阅地址", func() {
				ui.TextInput(link).Placeholder("https://…").Style(s.Width(360)).Label("订阅地址")
			}).Description("机场提供的订阅链接，Clash 订阅和通用订阅都可以。")
			ui.Field("名称", func() {
				ui.TextInput(name).Placeholder(func() string { return subscriptionName(strings.TrimSpace(link.Get())) }).
					Style(s.Width(240)).Label("名称")
			})
		})
		ui.Show(func() bool { return failed.Get() != "" }, func() { ui.Text(failed.Get).Style(errorText) })
		ui.Row().Style(dialogFoot).Children(func() {
			ui.Show(busy.Get, func() { ui.Spinner() })
			ui.Button("取消").OnClick(func() { a.adding.Set(false) })
			ui.PrimaryButton(func() string {
				if busy.Get() {
					return "正在导入…"
				}
				return "导入"
			}).Disabled(func() bool { return busy.Get() || !isURL(link.Get()) }).OnClick(func() {
				l := strings.TrimSpace(link.Peek())
				n := strings.TrimSpace(name.Peek())
				if n == "" {
					n = subscriptionName(l)
				}
				busy.Set(true)
				failed.Set("")
				a.subscribe(n, l, func(err error) {
					busy.Set(false)
					if err != nil {
						failed.Set(err.Error())
						return
					}
					a.adding.Set(false)
				})
			})
		})
	})
}

func isURL(s string) bool {
	s = strings.TrimSpace(s)
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")
}

// pasted is what a paste reads: the nodes new here, how many were here
// already, and the lines that are no node.
type pasted struct {
	fresh []model.Node
	known int
	errs  []error
}

// pasteTab reads share links as they are pasted (or a subscription's
// text, or Clash YAML) and adds the nodes not here yet.
func (a *app) pasteTab() {
	text := ui.NewSignal("")
	read := a.readLinks(text.Get)
	ui.Column().Style(s.Gap(10), s.PaddingTop(12)).Children(func() {
		ui.TextArea(text).Lines(6, 12).Placeholder("vless://…  anytls://…  hysteria2://…\n每行一条，也可以粘贴 base64 订阅内容或 Clash 配置").
			Style(s.Width(s.Fill)).Label("分享链接")
		ui.Text(func() string { return pasteSummary(read.Get()) }).Style(noteText)
		a.linksFoot(read)
	})
}

// readLinks reads the nodes in text as it changes, telling those new here
// from those here already, under any name.
func (a *app) readLinks(text func() string) *ui.Memo[pasted] {
	return ui.NewMemoFunc(func() pasted {
		t := strings.TrimSpace(text())
		if t == "" {
			return pasted{}
		}
		nodes, errs := importer.Parse([]byte(t), model.SourceManual)
		have := map[string]bool{}
		for _, n := range a.nodes.Get() {
			have[n.Fingerprint] = true
		}
		p := pasted{errs: errs}
		for _, n := range nodes {
			if have[n.Fingerprint] {
				p.known++
				continue
			}
			p.fresh = append(p.fresh, n)
		}
		return p
	}, nil)
}

// linksFoot is what of read could not be read, and adds the new nodes.
func (a *app) linksFoot(read *ui.Memo[pasted]) {
	ui.Show(func() bool { return len(read.Get().errs) > 0 && len(read.Get().fresh)+read.Get().known > 0 }, func() {
		ui.Text(func() string { return errors.Join(read.Get().errs...).Error() }).Style(errorText, s.MaxLines(4))
	})
	ui.Row().Style(dialogFoot).Children(func() {
		ui.Button("取消").OnClick(func() { a.adding.Set(false) })
		ui.PrimaryButton(func() string {
			if n := len(read.Get().fresh); n > 0 {
				return fmt.Sprintf("添加 %d 个节点", n)
			}
			return "添加"
		}).Disabled(func() bool { return len(read.Get().fresh) == 0 }).OnClick(func() {
			n := a.addNodes(read.Peek().fresh)
			a.adding.Set(false)
			a.page.Set(model.SourceManual)
			ui.Current().Toast(fmt.Sprintf("已添加 %d 个节点", n))
		})
	})
}

// pasteSummary says what a paste holds.
func pasteSummary(p pasted) string {
	switch {
	case len(p.fresh) == 0 && p.known == 0 && len(p.errs) == 0:
		return "粘贴后会自动识别。"
	case len(p.fresh) == 0 && p.known == 0:
		return "没有识别到节点：" + errors.Join(p.errs...).Error()
	}
	out := fmt.Sprintf("识别到 %d 个新节点", len(p.fresh))
	if p.known > 0 {
		out += fmt.Sprintf("，%d 个已经添加过", p.known)
	}
	if len(p.errs) > 0 {
		out += fmt.Sprintf("，%d 条无法识别", len(p.errs))
	}
	return out + "。"
}
