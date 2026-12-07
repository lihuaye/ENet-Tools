// Package logs is the app's log, kept as Mihomo keeps its own: five levels
// (debug, info, warning, error, silent), one of them the least that is
// recorded, and each entry a line in the form Mihomo prints.
//
// An entry goes to every output given (the log file, standard error) and
// stays, among the last few thousand, for the window to show. The engine
// records each connection as Mihomo's tunnel does and passes on what
// Mihomo itself says; the app records what happens to ports and
// subscriptions.
//
// What is recorded never holds a node's credentials, a port's password or
// a subscription's address: callers name the node, the port or the
// subscription, and pass an error that may quote an address through
// WithoutURL.
package logs

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Level is how much an entry matters, in Mihomo's order and under its
// names.
type Level int

const (
	Debug Level = iota
	Info
	Warning
	Error
	// Silent is above every entry: a log at it records nothing.
	Silent
)

// Levels are the levels a log can be set to, the most talkative first.
var Levels = []Level{Debug, Info, Warning, Error, Silent}

// String is the level's name, as Mihomo's log-level spells it.
func (l Level) String() string {
	switch l {
	case Debug:
		return "debug"
	case Info:
		return "info"
	case Warning:
		return "warning"
	case Error:
		return "error"
	case Silent:
		return "silent"
	}
	return "unknown"
}

// ParseLevel is the level named s, and Info, Mihomo's own default, for a
// name that is none: settings saved before there was a log have no level.
func ParseLevel(s string) Level {
	for _, l := range Levels {
		if strings.EqualFold(s, l.String()) {
			return l
		}
	}
	return Info
}

// Entry is one thing recorded.
type Entry struct {
	// Seq numbers the entries of a log from 1, in the order recorded.
	Seq   uint64
	Time  time.Time
	Level Level
	Text  string
}

// timeLayout is the time as Mihomo prints it.
const timeLayout = "2006-01-02T15:04:05.000000000Z07:00"

// Line is the entry as one line of text, as Mihomo prints its own:
//
//	time="2026-12-08T10:00:00.000000000+08:00" level=info msg="…"
//
// Whatever the text holds (quotes, line breaks) stays on the line, escaped.
func (e Entry) Line() string {
	msg := e.Text
	if needsQuoting(msg) {
		msg = fmt.Sprintf("%q", msg)
	}
	return fmt.Sprintf("time=%q level=%s msg=%s", e.Time.Format(timeLayout), e.Level, msg)
}

// needsQuoting reports whether a value is more than a bare word.
func needsQuoting(text string) bool {
	if text == "" {
		return true
	}
	for _, ch := range text {
		switch {
		case ch >= 'a' && ch <= 'z', ch >= 'A' && ch <= 'Z', ch >= '0' && ch <= '9':
		case strings.ContainsRune("-._/@^+", ch):
		default:
			return true
		}
	}
	return false
}

// Logger is a log. Its methods may be called from any goroutine.
type Logger struct {
	level atomic.Int32
	// now is the clock, which tests set.
	now func() time.Time

	mu sync.Mutex
	// ring holds the last len(ring) entries: n of them, the oldest at
	// first.
	ring     []Entry
	first, n int
	seq      uint64
	outs     []*io.Writer
	// watchers is replaced, never changed, so that it is called unlocked.
	watchers []*func()
}

// New returns a log at Info that keeps its last keep entries.
func New(keep int) *Logger {
	l := &Logger{now: time.Now, ring: make([]Entry, max(keep, 1))}
	l.level.Store(int32(Info))
	return l
}

// SetLevel sets the least level recorded from now on; what was recorded
// stays.
func (l *Logger) SetLevel(level Level) { l.level.Store(int32(level)) }

// Level is the least level recorded.
func (l *Logger) Level() Level { return Level(l.level.Load()) }

// AddOutput has every entry from now on written to w too, as a line,
// until the function it returns is called. A write that fails is dropped:
// the log has nowhere to say so.
func (l *Logger) AddOutput(w io.Writer) (remove func()) {
	p := &w
	l.mu.Lock()
	l.outs = append(l.outs, p)
	l.mu.Unlock()
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.outs = slices.DeleteFunc(l.outs, func(o *io.Writer) bool { return o == p })
	}
}

// Logf records an entry, unless the log's level is above level.
func (l *Logger) Logf(level Level, format string, args ...any) {
	if level < l.Level() || level >= Silent {
		return
	}
	text := strings.TrimSuffix(fmt.Sprintf(format, args...), "\n")
	l.mu.Lock()
	l.seq++
	e := Entry{Seq: l.seq, Time: l.now(), Level: level, Text: text}
	l.ring[(l.first+l.n)%len(l.ring)] = e
	if l.n < len(l.ring) {
		l.n++
	} else {
		l.first = (l.first + 1) % len(l.ring)
	}
	if len(l.outs) > 0 {
		line := e.Line() + "\n"
		for _, w := range l.outs {
			_, _ = io.WriteString(*w, line)
		}
	}
	watchers := l.watchers
	l.mu.Unlock()
	for _, fn := range watchers {
		(*fn)()
	}
}

func (l *Logger) Debugf(format string, args ...any) { l.Logf(Debug, format, args...) }
func (l *Logger) Infof(format string, args ...any)  { l.Logf(Info, format, args...) }
func (l *Logger) Warnf(format string, args ...any)  { l.Logf(Warning, format, args...) }
func (l *Logger) Errorf(format string, args ...any) { l.Logf(Error, format, args...) }

// Entries are the entries kept, the oldest first.
func (l *Logger) Entries() []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]Entry, l.n)
	for i := range out {
		out[i] = l.ring[(l.first+i)%len(l.ring)]
	}
	return out
}

// Clear forgets the entries kept. What was written to the outputs stays
// there.
func (l *Logger) Clear() {
	l.mu.Lock()
	l.first, l.n = 0, 0
	clear(l.ring)
	watchers := l.watchers
	l.mu.Unlock()
	for _, fn := range watchers {
		(*fn)()
	}
}

// OnChange calls fn after each entry recorded and each Clear, on the
// goroutine that did it, until the function it returns is called. fn
// should return at once: whoever records waits for it.
func (l *Logger) OnChange(fn func()) (off func()) {
	p := &fn
	l.mu.Lock()
	l.watchers = append(append([]*func(){}, l.watchers...), p)
	l.mu.Unlock()
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		var rest []*func()
		for _, w := range l.watchers {
			if w != p {
				rest = append(rest, w)
			}
		}
		l.watchers = rest
	}
}

// std is the app's log: the engine and the app record into it, and the
// window shows it.
var std = New(2000)

// Default is the app's log.
func Default() *Logger { return std }

// Logf records an entry in the app's log.
func Logf(level Level, format string, args ...any) { std.Logf(level, format, args...) }

func Debugf(format string, args ...any) { std.Logf(Debug, format, args...) }
func Infof(format string, args ...any)  { std.Logf(Info, format, args...) }
func Warnf(format string, args ...any)  { std.Logf(Warning, format, args...) }
func Errorf(format string, args ...any) { std.Logf(Error, format, args...) }
