package model

import "testing"

// The address is what the user pastes into a fingerprint browser: HTTP ports
// read http://, the others socks5://, with the credentials when the port has
// them, escaped so that a password with @ or : still parses.
func TestMappingURL(t *testing.T) {
	for _, c := range []struct {
		m    Mapping
		want string
	}{
		{Mapping{Type: Mixed}, "socks5://127.0.0.1:20001"},
		{Mapping{Type: SOCKS5}, "socks5://127.0.0.1:20001"},
		{Mapping{Type: HTTP}, "http://127.0.0.1:20001"},
		{Mapping{Type: Mixed, Auth: &Auth{User: "ads", Pass: "k3"}}, "socks5://ads:k3@127.0.0.1:20001"},
		{Mapping{Type: HTTP, Auth: &Auth{User: "ads", Pass: "a@b:c"}}, "http://ads:a%40b%3Ac@127.0.0.1:20001"},
	} {
		if got := c.m.URL("127.0.0.1:20001"); got != c.want {
			t.Errorf("%s: %q, want %q", c.m.Type, got, c.want)
		}
	}
}
