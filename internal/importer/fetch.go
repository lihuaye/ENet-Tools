package importer

import (
	"context"
	"fmt"
	"io"
	"net/http"
)

// maxSubscription bounds what a subscription may send: a few thousand nodes
// fit in well under a megabyte.
const maxSubscription = 16 << 20

// userAgent asks for Clash YAML, which airports serve with more of their
// protocols than share links; Parse reads either.
const userAgent = "clash.meta"

// Fetch downloads a subscription's text.
func Fetch(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("订阅地址无效：%w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("拉取订阅失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("拉取订阅失败：服务器返回 %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSubscription+1))
	if err != nil {
		return nil, fmt.Errorf("拉取订阅失败：%w", err)
	}
	if len(body) > maxSubscription {
		return nil, fmt.Errorf("订阅内容超过 %d MB", maxSubscription>>20)
	}
	return body, nil
}
