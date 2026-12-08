package engine

import (
	"net/netip"
	"testing"
	"time"
)

// What the tests, which are outside the package, reach into it for.

// SetNameServers has host names in UDP resolved by servers for the test.
func SetNameServers(t testing.TB, servers ...netip.AddrPort) {
	old := nameServers
	nameServers = servers
	t.Cleanup(func() { nameServers = old })
}

// SetSTUNWait has a STUN request wait d for its answer for the test.
func SetSTUNWait(t testing.TB, d time.Duration) {
	old := stunWait
	stunWait = d
	t.Cleanup(func() { stunWait = old })
}

// STUNMapped is stunMapped.
var STUNMapped = stunMapped
