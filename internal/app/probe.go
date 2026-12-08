package app

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"enet-tools/internal/logs"
	"enet-tools/internal/model"
	"enet-tools/internal/probe"
)

// Speed tests and exit IPs: measured off the main thread, kept in memory
// only (they change by the minute), shown as they come back.

// delay is a node's last speed test: its time, or that it failed.
type delay struct {
	ms     int
	failed bool
}

// measureDelay tests a node through itself; tests swap it.
var measureDelay = func(ctx context.Context, n model.Node, via []model.Node, url string) (time.Duration, error) {
	return mihomo().Delay(ctx, n, via, url)
}

// lookupExit asks where a port's traffic comes out; tests swap it.
var lookupExit = func(ctx context.Context, proxyURL string) (probe.Exit, error) {
	return probe.ExitVia(ctx, proxyURL, probe.TraceURL)
}

const (
	delayTimeout = 5 * time.Second
	exitTimeout  = 15 * time.Second
	// testsAtOnce bounds the tests running together: hundreds of nodes
	// tested at once would measure the computer's own congestion.
	testsAtOnce = 16
)

// testNodes tests the nodes with ids, the ones being tested already
// skipped; each result shows as it comes back.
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
				})
			}()
		}
		wg.Wait()
	})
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
