package model

import "net/url"

// URL is what to give a fingerprint browser for m listening at addr
// (host:port): http:// for an HTTP port, socks5:// for the others, with
// the credentials when the port has them.
func (m Mapping) URL(addr string) string {
	u := url.URL{Scheme: "socks5", Host: addr}
	if m.Type == HTTP {
		u.Scheme = "http"
	}
	if m.Auth != nil && m.Auth.User != "" {
		u.User = url.UserPassword(m.Auth.User, m.Auth.Pass)
	}
	return u.String()
}
