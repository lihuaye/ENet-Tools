package engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"enet-tools/internal/model"
)

// ErrTimeout is a node that did not answer in time.
var ErrTimeout = errors.New("超时")

// Delay is how long a request to url takes through n (reached through
// via), from the connection to the response's headers: what a browser
// behind it waits for each new connection. The request goes from n's far
// end; nothing goes direct.
func (*Mihomo) Delay(ctx context.Context, n model.Node, via []model.Node, url string) (time.Duration, error) {
	proxy, chain, err := chainOf(n, via)
	if err != nil {
		return 0, err
	}
	defer func() {
		for _, p := range chain {
			_ = p.Close()
		}
	}()
	ms, err := proxy.URLTest(ctx, url, nil)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ErrTimeout
		}
		return 0, fmt.Errorf("测速失败：%w", err)
	}
	return time.Duration(ms) * time.Millisecond, nil
}
