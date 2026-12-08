package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"enet-tools/internal/engine"
	"enet-tools/internal/logs"
	"enet-tools/internal/model"
	"enet-tools/internal/probe"
)

// Speed tests, UDP checks and exit IPs: measured off the main thread, kept
// in memory only (they change by the minute), shown as they come back.

// delay is a node's last speed test: its time, or that it failed.
type delay struct {
	ms     int
	failed bool
}

// measureDelay tests a node through itself; tests swap it.
var measureDelay = func(ctx context.Context, n model.Node, via []model.Node, url string) (time.Duration, error) {
	return mihomo().Delay(ctx, n, via, url)
}

// udpCheck is a node's last UDP check: the address its UDP came out of, or
// why it carried none.
type udpCheck struct {
	ip  string
	err error
}

// stunServer is the STUN server a node's UDP is tried on: Cloudflare's, as
// the exits are asked of Cloudflare's trace.
const stunServer = "stun.cloudflare.com:3478"

// measureUDP tries a node's UDP through itself, as a browser's WebRTC
// would use it; tests swap it.
var measureUDP = func(ctx context.Context, n model.Node, via []model.Node) (netip.Addr, error) {
	return mihomo().UDPExit(ctx, n, via, stunServer)
}

// lookupExit asks where a port's traffic comes out; tests swap it.
var lookupExit = func(ctx context.Context, proxyURL string) (probe.Exit, error) {
	return probe.ExitVia(ctx, proxyURL, probe.TraceURL)
}

const (
	delayTimeout = 5 * time.Second
	// udpTimeout bounds a UDP check: the STUN server's name resolved
	// through the node, then two requests of a second and a half each.
	udpTimeout  = 6 * time.Second
	exitTimeout = 15 * time.Second
	// testsAtOnce bounds the tests running together: hundreds of nodes
	// tested at once would measure the computer's own congestion.
	testsAtOnce = 16
)

// testNodes tests the nodes with ids, the ones being tested already
// skipped; each result shows as it comes back. A node that answers has its
// UDP tried next: what a port with 转发 UDP on it would carry.
func (a *app) testNodes(ids []string) {
	nodes := a.nodes.Peek()
	url := a.settings.Peek().TestURL
	c := ui.Current()
	type job struct {
		n   model.Node
		via []model.Node
		err error
	}
	var jobs []job
	for _, id := range ids {
		n, ok := findNode(nodes, id)
		if !ok || a.testing.PeekHas(id) {
			continue
		}
		via, err := upstreams(nodes, n)
		a.testing.Add(id)
		a.udpChecking.Add(id)
		jobs = append(jobs, job{n, via, err})
	}
	if len(jobs) == 0 {
		return
	}
	background(func() {
		sem := make(chan struct{}, testsAtOnce)
		var wg sync.WaitGroup
		for _, j := range jobs {
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer func() { <-sem; wg.Done() }()
				d, err := delay{failed: true}, j.err
				if err == nil {
					ctx, cancel := context.WithTimeout(context.Background(), delayTimeout)
					var took time.Duration
					took, err = measureDelay(ctx, j.n, j.via, url)
					cancel()
					if err == nil {
						d = delay{ms: max(1, int(took/time.Millisecond))}
					}
				}
				// At debug, as Mihomo records its own health checks: a list
				// of hundreds tested at once would bury the rest.
				if err != nil {
					logs.Debugf("测速「%s」失败：%v", j.n.Name, err)
				} else {
					logs.Debugf("测速「%s」：%d ms", j.n.Name, d.ms)
				}
				c.Post(func() {
					a.testing.Delete(j.n.ID)
					a.delays.Update(func(m map[string]delay) map[string]delay {
						m = maps.Clone(m)
						m[j.n.ID] = d
						return m
					})
					// A node that does not answer says nothing of its UDP,
					// and what was known of it is as old as its last answer.
					if d.failed {
						a.udpChecking.Delete(j.n.ID)
						a.udps.Update(func(m map[string]udpCheck) map[string]udpCheck {
							m = maps.Clone(m)
							delete(m, j.n.ID)
							return m
						})
					}
				})
				if !d.failed {
					a.tryUDP(c, j.n, j.via)
				}
			}()
		}
		wg.Wait()
	})
}

// tryUDP tries n's UDP and shows the result; it runs off the main thread,
// for a node marked as being checked.
func (a *app) tryUDP(c *ui.Context, n model.Node, via []model.Node) {
	ctx, cancel := context.WithTimeout(context.Background(), udpTimeout)
	ip, err := measureUDP(ctx, n, via)
	cancel()
	// At debug, with the speed tests they come with.
	if err != nil {
		logs.Debugf("检测「%s」的 UDP：%s", n.Name, logs.WithoutURL(err))
	} else {
		logs.Debugf("检测「%s」的 UDP：可用，出口 %s", n.Name, ip)
	}
	check := udpCheck{err: err}
	if err == nil {
		check.ip = ip.String()
	}
	c.Post(func() {
		a.udpChecking.Delete(n.ID)
		a.udps.Update(func(m map[string]udpCheck) map[string]udpCheck {
			m = maps.Clone(m)
			m[n.ID] = check
			return m
		})
	})
}

// checkUDP tries the UDP of the node with id alone, unless it is being
// tried: what the port dialog asks as 转发 UDP is turned on for a node not
// tried yet.
func (a *app) checkUDP(id string) {
	nodes := a.nodes.Peek()
	n, ok := findNode(nodes, id)
	if !ok || a.udpChecking.PeekHas(id) {
		return
	}
	via, err := upstreams(nodes, n)
	if err != nil {
		return
	}
	a.udpChecking.Add(id)
	c := ui.Current()
	background(func() { a.tryUDP(c, n, via) })
}

// udpNote is a node's last UDP check as the list says it, its color, and
// what there is to add: where its UDP comes out, or why it carries none.
func (a *app) udpNote(id string) (text string, ink s.Color, more string) {
	if a.udpChecking.Has(id) {
		return "检测中…", pal.faint, ""
	}
	u, ok := a.udps.Get()[id]
	switch {
	case !ok:
		return "—", pal.faint, "测速时会一并检测节点的 UDP"
	case errors.Is(u.err, engine.ErrNoUDP):
		return "不支持", pal.faint, "节点的协议不带 UDP，或它的「允许 UDP」已关闭"
	case u.err != nil:
		return "不通", pal.err, "经节点发出的 UDP 没有回应：" + u.err.Error()
	}
	return "可用", pal.ok, "UDP 出口 " + u.ip
}

// exit is a port's exit, or why it could not be found.
type exit struct {
	probe.Exit
	err error
}

// where says an exit that was found: its country, when known, and its IP.
func (e exit) where() string {
	if e.Country != "" {
		return e.Country + " " + e.IP
	}
	return e.IP
}

// checkExits asks where the traffic of the ports at ps comes out, those
// open and not asked already; each answer shows as it comes back.
func (a *app) checkExits(ps ...int) {
	c := ui.Current()
	live := a.live.Peek()
	var urls []struct {
		port int
		url  string
	}
	for _, m := range a.maps.Peek() {
		if err, ok := live[m.Port]; len(ps) > 0 && !slices.Contains(ps, m.Port) || !ok || err != nil || a.exitChecking.PeekHas(m.Port) {
			continue
		}
		a.exitChecking.Add(m.Port)
		// Asked on this computer, whatever the port listens on.
		u := m.URL(fmt.Sprintf("%s:%d", loopback, m.Port))
		urls = append(urls, struct {
			port int
			url  string
		}{m.Port, u})
	}
	for _, u := range urls {
		background(func() {
			ctx, cancel := context.WithTimeout(context.Background(), exitTimeout)
			e, err := lookupExit(ctx, u.url)
			cancel()
			if err != nil {
				logs.Warnf("端口 %d 查询出口 IP 失败：%s", u.port, logs.WithoutURL(err))
			} else {
				logs.Infof("端口 %d 的出口：%s", u.port, strings.TrimSpace(e.Country+" "+e.IP))
			}
			c.Post(func() {
				a.exitChecking.Delete(u.port)
				a.exits.Update(func(m map[int]exit) map[int]exit {
					m = maps.Clone(m)
					m[u.port] = exit{e, err}
					return m
				})
			})
		})
	}
}
