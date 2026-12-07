package ports

import (
	"errors"
	"net"
	"testing"
)

// listenOn holds a port on host, as another program would, until the test ends.
func listenOn(t *testing.T, host string) int {
	t.Helper()
	ln, err := net.Listen("tcp", host+":0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln.Addr().(*net.TCPAddr).Port
}

// A port another program holds on the loopback alone is busy: binding all
// addresses would succeed on macOS, and so miss it.
func TestBusyOnLoopbackAlone(t *testing.T) {
	port := listenOn(t, "127.0.0.1")
	if err := New(Min, Max).Check(port, nil, 0); !errors.Is(err, ErrBusy) {
		t.Errorf("Check(%d) = %v, want ErrBusy", port, err)
	}
}

// A port is refused out of range or when another mapping has it, naming
// that mapping; a mapping keeping its own port passes.
func TestCheck(t *testing.T) {
	c := &Checker{From: 20000, To: 20010, Probe: func(int) error { return nil }}
	taken := Taken{20001: "东京 01"}
	if err := c.Check(80, taken, 0); !errors.Is(err, ErrOutOfRange) {
		t.Errorf("port 80: %v", err)
	}
	var te *TakenError
	if err := c.Check(20001, taken, 0); !errors.As(err, &te) || te.By != "东京 01" {
		t.Errorf("port 20001: %v, want taken by 东京 01", err)
	}
	if err := c.Check(20001, taken, 20001); err != nil {
		t.Errorf("a mapping keeping its port: %v", err)
	}
}

// Next skips ports mappings have and ports other programs hold, and says so
// when the range has none left.
func TestNext(t *testing.T) {
	busy := map[int]bool{20002: true}
	c := &Checker{From: 20000, To: 20004, Probe: func(p int) error {
		if busy[p] {
			return ErrBusy
		}
		return nil
	}}
	taken := Taken{20000: "a", 20001: "b"}
	if p, err := c.Next(20000, taken); p != 20003 || err != nil {
		t.Errorf("Next = %d, %v; want 20003", p, err)
	}
	taken[20003], taken[20004] = "c", "d"
	if _, err := c.Next(20000, taken); !errors.Is(err, ErrNoFree) {
		t.Errorf("a full range: %v, want ErrNoFree", err)
	}
}
