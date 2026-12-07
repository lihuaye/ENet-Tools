package logs

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func texts(es []Entry) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.Text)
	}
	return out
}

// A log records what is at its level or above and drops the rest, from
// the moment the level is set; at silent it records nothing.
func TestLevel(t *testing.T) {
	l := New(10)
	say := func() {
		l.Debugf("d")
		l.Infof("i")
		l.Warnf("w")
		l.Errorf("e")
	}
	say() // at info, a new log's level
	l.SetLevel(Warning)
	say()
	l.SetLevel(Silent)
	say()
	l.SetLevel(Debug)
	say()
	if got, want := strings.Join(texts(l.Entries()), ""), "iwe"+"we"+""+"diwe"; got != want {
		t.Errorf("recorded %q, want %q", got, want)
	}
}

// A log keeps its last entries only, the oldest first, numbered in the
// order recorded; cleared, it keeps none and numbers on.
func TestKeepsTheLast(t *testing.T) {
	l := New(3)
	for i := 1; i <= 8; i++ {
		l.Infof("%d", i)
	}
	es := l.Entries()
	if got := strings.Join(texts(es), ""); got != "678" {
		t.Fatalf("kept %q, want 678", got)
	}
	if es[0].Seq != 6 || es[2].Seq != 8 {
		t.Errorf("numbered %d to %d, want 6 to 8", es[0].Seq, es[2].Seq)
	}
	l.Clear()
	l.Infof("9")
	if es := l.Entries(); len(es) != 1 || es[0].Seq != 9 {
		t.Errorf("after a clear: %+v", es)
	}
}

// Entries recorded from many goroutines at once are each kept once.
func TestConcurrent(t *testing.T) {
	l := New(1000)
	var wg sync.WaitGroup
	for g := range 10 {
		wg.Go(func() {
			for i := range 50 {
				l.Infof("%d-%d", g, i)
			}
		})
	}
	wg.Wait()
	seen := map[string]bool{}
	for _, e := range l.Entries() {
		seen[e.Text] = true
	}
	if len(seen) != 500 {
		t.Errorf("kept %d different entries of 500", len(seen))
	}
}

// An entry is one line in an output whatever it says: a line break or a
// quote in an error's text would otherwise split it, or end it early.
func TestOneLineEach(t *testing.T) {
	l := New(10)
	l.now = func() time.Time { return time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC) }
	var out strings.Builder
	l.AddOutput(&out)
	l.Warnf("dial \"东京 01\" error:\nreset")
	want := `time="2026-12-08T10:00:00.000000000Z" level=warning msg="dial \"东京 01\" error:\nreset"` + "\n"
	if out.String() != want {
		t.Errorf("wrote %q\n want %q", out.String(), want)
	}
}

// A log file starts over rather than pass its size: the lines before go to
// .1, those before them to .2, older ones are dropped, and no line is cut
// in two.
func TestFileStartsOver(t *testing.T) {
	path := filepath.Join(t.TempDir(), "enet.log")
	f, err := OpenFile(path, 40, 2)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		// Ten bytes a line: four to a file.
		if _, err := fmt.Fprintf(f, "line %03d\n", i); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := read(path); got != "line 008\nline 009\n" {
		t.Errorf("the file holds %q", got)
	}
	if got := read(path + ".1"); got != "line 004\nline 005\nline 006\nline 007\n" {
		t.Errorf(".1 holds %q", got)
	}
	if got := read(path + ".2"); got != "line 000\nline 001\nline 002\nline 003\n" {
		t.Errorf(".2 holds %q", got)
	}

	// Opened again, it goes on where it was, and the oldest file goes as
	// the next one starts.
	f, err = OpenFile(path, 40, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for i := 10; i < 13; i++ {
		fmt.Fprintf(f, "line %03d\n", i)
	}
	if got := read(path); got != "line 012\n" {
		t.Errorf("opened again, the file holds %q", got)
	}
	if got := read(path + ".2"); !strings.HasPrefix(got, "line 004\n") {
		t.Errorf("opened again, .2 holds %q", got)
	}
	if _, err := os.Stat(path + ".3"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a third old file was kept: %v", err)
	}
}

// An error that quotes a subscription's address is recorded without its
// path and token, and keeps its host and what went wrong.
func TestWithoutURL(t *testing.T) {
	const secret = "0123456789abcdef"
	err := fmt.Errorf("拉取订阅失败：%w", &url.Error{
		Op:  "Get",
		URL: "https://user:" + secret + "@sub.example.com/api/v1/" + secret + "?token=" + secret,
		Err: errors.New("dial tcp: i/o timeout"),
	})
	got := WithoutURL(err)
	if strings.Contains(got, secret) {
		t.Fatalf("the token is still there: %s", got)
	}
	if want := `拉取订阅失败：Get "https://sub.example.com/…": dial tcp: i/o timeout`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := WithoutURL(errors.New("服务器返回 404")); got != "服务器返回 404" {
		t.Errorf("an error with no address changed: %s", got)
	}
}
