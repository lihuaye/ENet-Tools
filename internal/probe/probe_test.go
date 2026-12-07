package probe_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"enet-tools/internal/probe"
)

// A trace's ip and loc are the exit; an unknown country (XX) is none, and
// an answer without an IP is an error.
func TestAsk(t *testing.T) {
	for body, want := range map[string]probe.Exit{
		"fl=12f\nh=www.cloudflare.com\nip=203.0.113.7\nts=1.2\nloc=JP\ntls=TLSv1.3\n": {IP: "203.0.113.7", Country: "JP"},
		"ip=2001:db8::1\nloc=XX\n": {IP: "2001:db8::1"},
		"fl=12f\nloc=US\n":         {},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
		got, err := probe.Ask(context.Background(), srv.Client(), srv.URL)
		srv.Close()
		if want.IP == "" {
			if err == nil {
				t.Errorf("%q: %+v, want an error", body, got)
			}
			continue
		}
		if err != nil || got != want {
			t.Errorf("%q: %+v, %v; want %+v", body, got, err, want)
		}
	}
}
