package app

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"enet-tools/internal/engine"
)

// What the ports carry: read from the engine every second, kept in memory
// only, shown in the tray's menu and on the ports page. It is the traffic
// of the app's own ports, which is all the app ever sees.

// activity is what a port carries now: the connections open through it,
// and the bytes a second each way since the reading before.
type activity struct {
	conns    int
	up, down float64
}

// idle reports a port with nothing open and nothing passing.
func (v activity) idle() bool { return v == activity{} }

// sampleEvery is the time between two readings, which a rate is over.
const sampleEvery = time.Second

// followTraffic reads the ports' traffic every second for as long as the
// window's view lasts, which is as long as the app runs: the window hides,
// it does not close.
func (a *app) followTraffic() {
	c := ui.Current()
	var stop func()
	var read func()
	read = func() {
		a.sample(c.Now())
		stop = c.After(sampleEvery, read)
	}
	stop = c.After(sampleEvery, read)
	ui.OnCleanup(func() { stop() })
}

// sample reads what each open port has carried and works out its rates
// since the reading before, at now. A port read for the first time has no
// rate yet, only its connections.
func (a *app) sample(now time.Time) {
	took := now.Sub(a.sampled).Seconds()
	counted := make(map[int]engine.Stats, len(a.running))
	act := map[int]activity{}
	for port, cur := range a.running {
		st := cur.r.Stats()
		counted[port] = st
		v := activity{conns: st.Conns}
		if was, ok := a.counted[port]; ok && took > 0 {
			v.up, v.down = rate(st.Up, was.Up, took), rate(st.Down, was.Down, took)
		}
		if !v.idle() {
			act[port] = v
		}
	}
	a.counted, a.sampled = counted, now
	a.activity.Set(act)
}

// rate is the bytes a second from was to now over took seconds. A port
// opened again counts from nothing: less than before is all new.
func rate(now, was int64, took float64) float64 {
	if now < was {
		was = 0
	}
	return float64(now-was) / took
}

// total adds up the ports' activity.
func total(act map[int]activity) (sum activity) {
	for _, v := range act {
		sum.conns += v.conns
		sum.up += v.up
		sum.down += v.down
	}
	return sum
}

// speed writes bytes a second as a download's is read: "512 B/s",
// "60 KB/s", "1.3 MB/s". Under ten of a unit it keeps a decimal.
func speed(bps float64) string {
	units := []string{"KB/s", "MB/s", "GB/s"}
	if bps < 1024 {
		return fmt.Sprintf("%.0f B/s", bps)
	}
	v, unit := bps/1024, units[0]
	for _, u := range units[1:] {
		if v < 1024 {
			break
		}
		v, unit = v/1024, u
	}
	if v < 9.95 {
		return fmt.Sprintf("%.1f %s", v, unit)
	}
	return fmt.Sprintf("%.0f %s", v, unit)
}

// brief writes bytes a second in four characters, for the menu bar, where
// room is short: "  0K", " 60K", "999K", "1.4M", " 12M". The second goes
// unsaid, and what is under a kilobyte is none. Always four, so that what
// follows it stays where it is as the speed changes.
func brief(bps float64) string {
	v := bps / 1024
	for _, unit := range "KMG" {
		switch {
		case unit != 'K' && v < 9.95:
			return fmt.Sprintf("%.1f%c", v, unit)
		case v < 999.5 || unit == 'G':
			return fmt.Sprintf("%3.0f%c", min(v, 999), unit)
		}
		v /= 1024
	}
	panic("unreachable")
}

// rates writes both ways of v: "↓ 1.3 MB/s · ↑ 60 KB/s".
func (v activity) rates() string {
	return "↓ " + speed(v.down) + " · ↑ " + speed(v.up)
}

// note says what v carries in a line: its connections, then its rates
// while anything passes. It is empty for an idle port.
func (v activity) note() string {
	switch {
	case v.idle():
		return ""
	case v.up == 0 && v.down == 0:
		return fmt.Sprintf("%d 个连接", v.conns)
	}
	return fmt.Sprintf("%d 个连接 · %s", v.conns, v.rates())
}
