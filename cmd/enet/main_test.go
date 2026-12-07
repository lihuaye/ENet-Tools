package main

import (
	"testing"

	"enet-tools/internal/model"
)

// The address printed is what the user pastes into a fingerprint browser:
// HTTP ports read http://, the others socks5://, with the credentials when
// the port has them.
func TestProxyURL(t *testing.T) {
	for _, c := range []struct {
		m    model.Mapping
		want string
	}{
		{model.Mapping{Type: model.Mixed}, "socks5://127.0.0.1:20001"},
		{model.Mapping{Type: model.SOCKS5}, "socks5://127.0.0.1:20001"},
		{model.Mapping{Type: model.HTTP}, "http://127.0.0.1:20001"},
		{model.Mapping{Type: model.Mixed, Auth: &model.Auth{User: "ads", Pass: "k3"}}, "socks5://ads:k3@127.0.0.1:20001"},
	} {
		if got := proxyURL(c.m, "127.0.0.1:20001"); got != c.want {
			t.Errorf("%s: %q, want %q", c.m.Type, got, c.want)
		}
	}
}
