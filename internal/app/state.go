package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"enet-tools/internal/engine"
	"enet-tools/internal/importer"
	"enet-tools/internal/logs"
	"enet-tools/internal/model"
	"enet-tools/internal/ports"
)

// What the app does with its data, apart from how it shows it. Every
// handler runs on the main thread; fetching a subscription is the one
// thing done off it, and its result comes back through Context.Post.

// probePort reports whether another program holds a port; tests swap it.
var probePort = ports.Listening

// fetchSubscription downloads a subscription's text; tests swap it.
var fetchSubscription = func(ctx context.Context, url string) ([]byte, error) {
	return importer.Fetch(ctx, &http.Client{Timeout: 30 * time.Second}, url)
}

// background runs work off the main thread; tests swap it for one that
// runs it at once, so that its result is posted before the next frame.
var background = func(work func()) { go work() }

// errNoNode is a mapping whose node left its subscription: it keeps its
// port and waits for the user to give it another node.
var errNoNode = errors.New("节点已失效")

// findNode is the node with id, if there is one.
func findNode(nodes []model.Node, id string) (model.Node, bool) {
	for _, n := range nodes {
		if n.ID == id {
			return n, true
		}
	}
	return model.Node{}, false
}

// mappingOf is the mapping forwarding to the node with id, if any.
func mappingOf(maps []model.Mapping, id string) (model.Mapping, bool) {
	for _, m := range maps {
		if m.NodeID == id {
			return m, true
		}
	}
	return model.Mapping{}, false
}

// portState is what a mapping is doing.
type portState int

const (
	stateOff     portState = iota // stopped by the user
	stateOn                       // listening
	stateBusy                     // another program holds its port
	stateMissing                  // its node left its subscription
	stateFailed                   // the engine would not open it otherwise
)

// state is what m is doing, read in a binding (it reads the nodes and the
// ports open), with the error behind a state that needs fixing.
func (a *app) state(m model.Mapping) (portState, error) {
	if _, ok := findNode(a.nodes.Get(), m.NodeID); !ok {
		return stateMissing, errNoNode
	}
	if !m.Enabled {
		return stateOff, nil
	}
	err, ok := a.live.Get()[m.Port]
	switch {
	case !ok:
		return stateOff, nil
	case err == nil:
		return stateOn, nil
	case errors.Is(err, engine.ErrPortInUse):
		return stateBusy, err
	}
	return stateFailed, err
}

// runningPort is a port the engine has open, with what it was opened as:
// a mapping or node that changes from it opens it again.
type runningPort struct {
	r   engine.Running
	key string
}

func runKey(m model.Mapping, n model.Node, via []model.Node) string {
	cs := []map[string]any{n.Config}
	for _, v := range via {
		cs = append(cs, v.Config)
	}
	b, _ := json.Marshal(struct {
		M model.Mapping
		C []map[string]any
	}{m, cs})
	return string(b)
}

// errUpstream is a node whose upstream is gone, or leads back to itself.
var errUpstream = errors.New("前置节点已失效")

// upstreams are the nodes n is reached through, nearest first.
func upstreams(nodes []model.Node, n model.Node) ([]model.Node, error) {
	var via []model.Node
	seen := map[string]bool{n.ID: true}
	for id := n.Upstream; id != ""; {
		up, ok := findNode(nodes, id)
		if !ok || seen[id] {
			return nil, errUpstream
		}
		seen[id] = true
		via = append(via, up)
		id = up.Upstream
	}
	return via, nil
}

// reconcile brings the ports open in step with the mappings: it opens each
// one enabled whose node is there, opens again one whose mapping or node
// changed, and closes the rest. A port that would not open is tried again
// on the next call.
//
// What changes is recorded: a port opened, with its node; one closed; one
// that will not open, with why, once, and not again on each call that
// finds it the same.
func (a *app) reconcile() {
	var forget []int
	defer func() {
		if len(forget) > 0 {
			a.exits.Update(func(e map[int]exit) map[int]exit {
				e = maps.Clone(e)
				for _, p := range forget {
					delete(e, p)
				}
				return e
			})
		}
	}()
	nodes := a.nodes.Peek()
	before := a.live.Peek()
	live := map[int]error{}
	want := map[int]bool{}
	// lost are the ports whose node left: closed for that, not by the user.
	lost := map[int]bool{}
	failed := func(port int, err error) {
		live[port] = err
		if was, ok := before[port]; !ok || was == nil || was.Error() != err.Error() {
			logs.Errorf("端口 %d 无法开启：%v", port, err)
		}
	}
	for _, m := range a.maps.Peek() {
		n, ok := findNode(nodes, m.NodeID)
		if !m.Enabled || !ok {
			lost[m.Port] = m.Enabled
			continue
		}
		want[m.Port] = true
		via, err := upstreams(nodes, n)
		if err != nil {
			if cur, ok := a.running[m.Port]; ok {
				_ = cur.r.Stop()
				delete(a.running, m.Port)
			}
			failed(m.Port, err)
			continue
		}
		key := runKey(m, n, via)
		if cur, ok := a.running[m.Port]; ok {
			if cur.key == key {
				live[m.Port] = nil
				continue
			}
			_ = cur.r.Stop()
			delete(a.running, m.Port)
		}
		r, err := startPort(m, n, via...)
		if err != nil {
			failed(m.Port, err)
			continue
		}
		a.running[m.Port] = runningPort{r, key}
		live[m.Port] = nil
		logs.Infof("端口 %d 已开启：%s，%s", m.Port, typeLabel(m.Type), routeNote(m, n, via))
		// Opened anew, on another node or as another mapping: where it
		// came out before says nothing now.
		forget = append(forget, m.Port)
	}
	for p, cur := range a.running {
		if !want[p] {
			_ = cur.r.Stop()
			delete(a.running, p)
			if lost[p] {
				logs.Warnf("端口 %d 已关闭：节点已失效，换一个节点后会重新开启", p)
			} else {
				logs.Infof("端口 %d 已关闭", p)
			}
		}
	}
	a.live.Set(live)
}

// routeNote says, for the log, which node a port opened on, through which
// nodes, and that it listens beyond this computer or relays UDP when it
// does.
func routeNote(m model.Mapping, n model.Node, via []model.Node) string {
	note := "节点 "
	for _, v := range slices.Backward(via) {
		note += v.Name + " → "
	}
	note += n.Name
	if m.Listen != loopback {
		note += "，监听局域网"
	}
	if m.UDP {
		note += "，转发 UDP"
	}
	return note
}

// taken is the ports mappings hold, but the one at except (0 for none),
// each with the node it forwards to, for the message a clash shows.
func (a *app) taken(except int) ports.Taken {
	nodes := a.nodes.Peek()
	t := ports.Taken{}
	for _, m := range a.maps.Peek() {
		if m.Port == except {
			continue
		}
		name := "节点已失效"
		if n, ok := findNode(nodes, m.NodeID); ok {
			name = n.Name
		}
		t[m.Port] = name
	}
	return t
}

func (a *app) checker() *ports.Checker {
	st := a.settings.Peek()
	c := ports.New(st.PortFrom, st.PortTo)
	c.Probe = probePort
	return c
}

// checkMapping says why m cannot be saved in place of the mapping at own
// (0 for a new one), or nil when it can.
func (a *app) checkMapping(m model.Mapping, own int) error {
	if !m.Type.Valid() {
		return fmt.Errorf("未知的代理类型 %q", m.Type)
	}
	if m.Listen != loopback && (m.Auth == nil || m.Auth.User == "" || m.Auth.Pass == "") {
		return engine.ErrAuthRequired
	}
	return a.checker().Check(m.Port, a.taken(own), own)
}

// loopback is the address a port listens on for this computer alone;
// anyAddress is every address, for the local network.
const (
	loopback   = "127.0.0.1"
	anyAddress = "0.0.0.0"
)

// addMapping saves a new mapping and opens its port.
func (a *app) addMapping(m model.Mapping) error {
	if err := a.checkMapping(m, 0); err != nil {
		return err
	}
	m.Enabled = true
	a.maps.Update(func(ms []model.Mapping) []model.Mapping { return append(slices.Clone(ms), m) })
	a.saveMappings()
	a.reconcile()
	// Where a new port comes out is what its browser profile is set to.
	a.checkExits(m.Port)
	return nil
}

// updateMapping saves m in place of the mapping at port. Only the user
// changes a mapping's port, here.
func (a *app) updateMapping(port int, m model.Mapping) error {
	if err := a.checkMapping(m, port); err != nil {
		return err
	}
	a.maps.Update(func(ms []model.Mapping) []model.Mapping {
		out := slices.Clone(ms)
		for i := range out {
			if out[i].Port == port {
				m.Enabled = out[i].Enabled
				out[i] = m
			}
		}
		return out
	})
	a.saveMappings()
	a.reconcile()
	return nil
}

// removeMappings deletes the mappings at ports, which frees them, and
// offers to bring them back.
func (a *app) removeMappings(ps ...int) {
	before := a.maps.Peek()
	a.maps.Set(slices.DeleteFunc(slices.Clone(before), func(m model.Mapping) bool { return slices.Contains(ps, m.Port) }))
	a.saveMappings()
	a.reconcile()
	msg := fmt.Sprintf("已删除端口 %d", ps[0])
	if len(ps) > 1 {
		msg = fmt.Sprintf("已删除 %d 个端口", len(ps))
	}
	ui.Current().ToastAction(msg, "撤销", func() { a.restoreMappings(before) })
}

// restoreMappings puts back mappings deleted, unless the user mapped one
// of their ports again meanwhile.
func (a *app) restoreMappings(before []model.Mapping) {
	now := a.maps.Peek()
	out := slices.Clone(now)
	for _, m := range before {
		if !slices.ContainsFunc(now, func(n model.Mapping) bool { return n.Port == m.Port }) {
			out = append(out, m)
		}
	}
	a.maps.Set(out)
	a.saveMappings()
	a.reconcile()
}

// setEnabled starts or stops the mappings at ps, or all when ps is empty.
func (a *app) setEnabled(on bool, ps ...int) {
	a.maps.Update(func(ms []model.Mapping) []model.Mapping {
		out := slices.Clone(ms)
		for i := range out {
			if len(ps) == 0 || slices.Contains(ps, out[i].Port) {
				out[i].Enabled = on
			}
		}
		return out
	})
	a.saveMappings()
	a.reconcile()
}

// plan is the ports a batch of nodes would get: from the first free one
// at or after from, skipping the nodes that have one already.
type plan struct {
	maps    []model.Mapping
	skipped int // nodes mapped already
	err     error
}

func (a *app) planBatch(ids []string, typ model.ProxyType, udp bool, from int) plan {
	var p plan
	taken := a.taken(0)
	c := a.checker()
	maps := a.maps.Peek()
	next := from
	for _, id := range ids {
		if _, ok := mappingOf(maps, id); ok {
			p.skipped++
			continue
		}
		port, err := c.Next(next, taken)
		if err != nil {
			p.err = err
			return p
		}
		taken[port] = id
		next = port + 1
		p.maps = append(p.maps, model.Mapping{Port: port, Type: typ, NodeID: id, Listen: loopback, UDP: udp && typ != model.HTTP, Enabled: true})
	}
	return p
}

// addMappings saves the mappings of a batch and opens their ports.
func (a *app) addMappings(ms []model.Mapping) {
	a.maps.Update(func(cur []model.Mapping) []model.Mapping { return append(slices.Clone(cur), ms...) })
	a.saveMappings()
	a.reconcile()
	var ps []int
	for _, m := range ms {
		ps = append(ps, m.Port)
	}
	a.checkExits(ps...)
}

// addNodes adds nodes on their own (pasted, scanned, typed), skipping
// those already here under any name; it returns how many it added.
func (a *app) addNodes(nodes []model.Node) (added int) {
	have := map[string]bool{}
	for _, n := range a.nodes.Peek() {
		have[n.Fingerprint] = true
	}
	var fresh []model.Node
	for _, n := range nodes {
		if have[n.Fingerprint] {
			continue
		}
		have[n.Fingerprint] = true
		n.ID, n.Source = importer.NewID(), model.SourceManual
		fresh = append(fresh, n)
	}
	if len(fresh) > 0 {
		a.nodes.Update(func(ns []model.Node) []model.Node { return append(slices.Clone(ns), fresh...) })
		a.saveNodes()
	}
	return len(fresh)
}

// removeNode deletes a node added on its own; a port forwarding to it
// keeps its number and waits for another node.
func (a *app) removeNode(id string) {
	before := a.nodes.Peek()
	a.nodes.Set(slices.DeleteFunc(slices.Clone(before), func(n model.Node) bool { return n.ID == id }))
	a.sel.Delete(id)
	a.saveNodes()
	a.reconcile()
	ui.Current().ToastAction("已删除节点", "撤销", func() {
		a.nodes.Set(before)
		a.saveNodes()
		a.reconcile()
	})
}

// subscriptionName is what to call a subscription the user did not name:
// its host.
func subscriptionName(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return "订阅"
}

// subscribe fetches a subscription and, when it serves nodes, adds it with
// them; done gets what went wrong, or nil, on the main thread.
func (a *app) subscribe(name, link string, done func(error)) {
	c := ui.Current()
	background(func() {
		body, err := fetchSubscription(context.Background(), link)
		c.Post(func() {
			if err != nil {
				logs.Warnf("订阅「%s」导入失败：%s", name, logs.WithoutURL(err))
				done(err)
				return
			}
			sub := model.Subscription{ID: importer.NewID(), Name: name, URL: link, UpdatedAt: time.Now()}
			nodes, errs := importer.Parse(body, sub.ID)
			if len(nodes) == 0 {
				logs.Warnf("订阅「%s」导入失败：%v", name, errors.Join(errs...))
				done(errors.Join(errs...))
				return
			}
			fresh := importer.Refresh(nil, nodes).Nodes
			logParsed(name, "已导入", len(fresh), errs)
			a.subs.Update(func(ss []model.Subscription) []model.Subscription { return append(slices.Clone(ss), sub) })
			a.nodes.Update(func(ns []model.Node) []model.Node { return append(slices.Clone(ns), fresh...) })
			a.saveNodes()
			// Folded, the section would hide the subscription just added.
			a.open[1].Set(true)
			a.page.Set(sub.ID)
			c.Toast(fmt.Sprintf("已导入 %d 个节点", len(fresh)))
			done(nil)
		})
	})
}

// refresh fetches a subscription again and matches what it serves to its
// nodes, so that each keeps its ID and its port. Ports whose node is gone
// keep their number and wait; those whose node changed open again on it.
func (a *app) refresh(id string) {
	sub, ok := a.subscription(id)
	if !ok || a.refreshing.PeekHas(id) {
		return
	}
	a.refreshing.Add(id)
	c := ui.Current()
	background(func() {
		body, err := fetchSubscription(context.Background(), sub.URL)
		c.Post(func() {
			a.refreshing.Delete(id)
			if err != nil {
				logs.Warnf("订阅「%s」更新失败：%s", sub.Name, logs.WithoutURL(err))
				c.Toast(fmt.Sprintf("「%s」更新失败：%v", sub.Name, err))
				return
			}
			fresh, errs := importer.Parse(body, id)
			if len(fresh) == 0 {
				logs.Warnf("订阅「%s」更新失败：%v", sub.Name, errors.Join(errs...))
				c.Toast(fmt.Sprintf("「%s」更新失败：%v", sub.Name, errors.Join(errs...)))
				return
			}
			logParsed(sub.Name, "已更新", len(fresh), errs)
			var old []model.Node
			for _, n := range a.nodes.Peek() {
				if n.Source == id {
					old = append(old, n)
				}
			}
			r := importer.Refresh(old, fresh)
			a.nodes.Set(replaceSource(a.nodes.Peek(), id, r.Nodes))
			a.subs.Update(func(ss []model.Subscription) []model.Subscription {
				out := slices.Clone(ss)
				for i := range out {
					if out[i].ID == id {
						out[i].UpdatedAt = time.Now()
					}
				}
				return out
			})
			a.saveNodes()
			a.reconcile()
			c.Toast(refreshNote(sub.Name, r, a.maps.Peek()))
		})
	})
}

// logParsed records a subscription read: how many nodes it gave, and how
// many of its entries Mihomo would not take. Those are counted, not
// quoted: what an entry says of itself may be its password.
func logParsed(name, did string, nodes int, errs []error) {
	logs.Infof("订阅「%s」%s：%d 个节点", name, did, nodes)
	if len(errs) > 0 {
		logs.Warnf("订阅「%s」有 %d 个节点无法识别，已跳过", name, len(errs))
	}
}

// replaceSource is nodes with those of source replaced by fresh, where
// the first of them was: the lists keep their order across refreshes.
func replaceSource(nodes []model.Node, source string, fresh []model.Node) []model.Node {
	out := make([]model.Node, 0, len(nodes)+len(fresh))
	placed := false
	for _, n := range nodes {
		if n.Source != source {
			out = append(out, n)
			continue
		}
		if !placed {
			out, placed = append(out, fresh...), true
		}
	}
	if !placed {
		out = append(out, fresh...)
	}
	return out
}

// refreshNote says what a refresh did, and what it did to ports above all.
func refreshNote(name string, r importer.Refreshed, maps []model.Mapping) string {
	msg := fmt.Sprintf("「%s」已更新：%d 个节点", name, len(r.Nodes))
	lost := 0
	for _, id := range r.Removed {
		if _, ok := mappingOf(maps, id); ok {
			lost++
		}
	}
	if lost > 0 {
		msg += fmt.Sprintf("，%d 个端口的节点已失效", lost)
	}
	if len(r.Changed) > 0 {
		msg += fmt.Sprintf("，%d 个节点参数有变化", len(r.Changed))
	}
	return msg
}

func (a *app) subscription(id string) (model.Subscription, bool) {
	for _, s := range a.subs.Peek() {
		if s.ID == id {
			return s, true
		}
	}
	return model.Subscription{}, false
}

// removeSubscription deletes a subscription and its nodes; their ports
// keep their numbers and wait for other nodes.
func (a *app) removeSubscription(id string) {
	sub, ok := a.subscription(id)
	if !ok {
		return
	}
	subs, nodes := a.subs.Peek(), a.nodes.Peek()
	a.subs.Set(slices.DeleteFunc(slices.Clone(subs), func(s model.Subscription) bool { return s.ID == id }))
	a.nodes.Set(slices.DeleteFunc(slices.Clone(nodes), func(n model.Node) bool { return n.Source == id }))
	if a.page.Peek() == id {
		a.page.Set("all")
	}
	a.saveNodes()
	a.reconcile()
	ui.Current().ToastAction(fmt.Sprintf("已删除订阅「%s」", sub.Name), "撤销", func() {
		a.subs.Set(subs)
		a.nodes.Set(nodes)
		a.saveNodes()
		a.reconcile()
	})
}

// hostFor is the host a port is reached at: this computer for a port on
// the loopback, its address on the local network for one on every
// address. A variable, which tests swap.
var hostFor = func(listen string) string {
	if listen != anyAddress {
		return loopback
	}
	if ip := lanIP(); ip != "" {
		return ip
	}
	return loopback
}

// lanIP is this computer's first private IPv4 address.
func lanIP() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, addr := range addrs {
		if n, ok := addr.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			return n.IP.String()
		}
	}
	return ""
}

// proxyURL is the address to give a fingerprint browser for m.
func proxyURL(m model.Mapping) string {
	return m.URL(net.JoinHostPort(hostFor(m.Listen), fmt.Sprint(m.Port)))
}

// copyURL puts m's address on the clipboard, and says so.
func copyURL(m model.Mapping) {
	c := ui.Current()
	u := proxyURL(m)
	c.WriteClipboard(u)
	c.Toast("已复制 " + u)
}
