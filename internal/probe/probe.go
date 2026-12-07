// Package probe asks, through a local port, where its traffic comes out:
// the exit IP and its country, as Cloudflare sees them. A fingerprint
// browser's time zone and language should match that country.
package probe

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// TraceURL is Cloudflare's trace, which answers with the IP a request came
// from and its country code, and nothing else of note.
const TraceURL = "https://www.cloudflare.com/cdn-cgi/trace"

// Exit is where a port's traffic comes out.
type Exit struct {
	IP string
	// Country is the IP's ISO country code, as JP or US; "" when unknown.
	Country string
}

// ExitVia asks traceURL through the proxy at proxyURL (socks5:// or
// http://, with credentials when the port has them): the host name goes
// to the proxy unresolved, as a browser's does.
func ExitVia(ctx context.Context, proxyURL, traceURL string) (Exit, error) {
	pu, err := url.Parse(proxyURL)
	if err != nil {
		return Exit{}, err
	}
	c := &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(pu), DisableKeepAlives: true}}
	return Ask(ctx, c, traceURL)
}

// Ask asks traceURL with c and reads its answer.
func Ask(ctx context.Context, c *http.Client, traceURL string) (Exit, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, traceURL, nil)
	if err != nil {
		return Exit{}, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return Exit{}, fmt.Errorf("查询出口 IP 失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Exit{}, fmt.Errorf("查询出口 IP 失败：%s", resp.Status)
	}
	return parse(io.LimitReader(resp.Body, 64<<10))
}

// parse reads a trace: key=value lines, of which ip and loc.
func parse(r io.Reader) (Exit, error) {
	var e Exit
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		switch {
		case !ok:
		case k == "ip":
			e.IP = v
		case k == "loc" && v != "XX":
			e.Country = v
		}
	}
	if e.IP == "" {
		return Exit{}, errors.New("查询出口 IP 失败：回答里没有 IP")
	}
	return e, nil
}
