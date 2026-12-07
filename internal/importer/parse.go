// Package importer turns what users bring (share links, an airport's
// subscription, Clash YAML) into nodes, and keeps a subscription's nodes in
// step with what it serves.
package importer

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/common/convert"
	"go.yaml.in/yaml/v3"

	"enet-tools/internal/model"
)

// ErrNoNodes is returned when the text holds no node mihomo can use.
var ErrNoNodes = errors.New("没有识别到节点")

// Parse reads nodes from text in any of the forms users paste or airports
// serve: share links one per line (vless://, anytls:// …), the same encoded
// in base64, or Clash YAML with a proxies list. Each node is checked by
// mihomo; those it rejects come back as errors beside the nodes it takes.
// Nodes that are the same but for their name are kept once.
func Parse(text []byte, source string) ([]model.Node, []error) {
	maps, err := proxyMaps(text)
	if err != nil {
		return nil, []error{err}
	}
	var (
		nodes []model.Node
		errs  []error
		seen  = map[string]bool{}
	)
	for _, m := range maps {
		n, err := nodeOf(m, source)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if seen[n.Fingerprint] {
			continue
		}
		seen[n.Fingerprint] = true
		nodes = append(nodes, n)
	}
	if len(nodes) == 0 && len(errs) == 0 {
		errs = append(errs, ErrNoNodes)
	}
	return nodes, errs
}

// proxyMaps finds the proxy mappings in text: Clash YAML's proxies, or
// share links (plain or base64), which mihomo's converter reads.
func proxyMaps(text []byte) ([]map[string]any, error) {
	text = bytes.TrimSpace(text)
	if len(text) == 0 {
		return nil, ErrNoNodes
	}
	if isClashYAML(text) {
		var doc struct {
			Proxies []map[string]any `yaml:"proxies"`
		}
		if err := yaml.Unmarshal(text, &doc); err != nil {
			return nil, fmt.Errorf("Clash 配置格式不对：%w", err)
		}
		if len(doc.Proxies) == 0 {
			return nil, ErrNoNodes
		}
		return doc.Proxies, nil
	}
	maps, err := convert.ConvertsV2Ray(text)
	if err != nil || len(maps) == 0 {
		return nil, ErrNoNodes
	}
	return maps, nil
}

func isClashYAML(text []byte) bool {
	for _, line := range bytes.Split(text, []byte("\n")) {
		if bytes.HasPrefix(bytes.TrimSpace(line), []byte("proxies:")) {
			return true
		}
	}
	return false
}

// nodeOf checks a proxy mapping with mihomo and makes a node of it.
// FromConfig makes a node of a mihomo proxy config (one typed in, or
// edited as YAML), checked by mihomo as Parse checks each.
func FromConfig(m map[string]any, source string) (model.Node, error) {
	return nodeOf(m, source)
}

func nodeOf(m map[string]any, source string) (model.Node, error) {
	name, _ := m["name"].(string)
	p, err := adapter.ParseProxy(m)
	if err != nil {
		if name == "" {
			name = "未命名节点"
		}
		return model.Node{}, fmt.Errorf("%s：%w", name, err)
	}
	_ = p.Close()
	port, _ := toInt(m["port"])
	server, _ := m["server"].(string)
	proto, _ := m["type"].(string)
	if name == "" {
		name = fmt.Sprintf("%s:%d", server, port)
	}
	return model.Node{
		Source:      source,
		Name:        name,
		Proto:       proto,
		Server:      server,
		Port:        port,
		Config:      m,
		Fingerprint: Fingerprint(m),
	}, nil
}

// fingerprintKeys are what make a node the node it is, as dotted paths into
// its mapping: its protocol, address, credentials and transport. Not its
// name (airports rename nodes), nor what a converter fills in at random
// (the User-Agent of a WebSocket's headers).
var fingerprintKeys = []string{
	"type", "server", "port",
	"uuid", "password", "auth-str", "psk", "private-key", "username", "cipher",
	"network", "flow", "servername", "sni",
	"ws-opts.path", "ws-opts.headers.Host",
	"grpc-opts.grpc-service-name",
	"h2-opts.path", "http-opts.path",
	"reality-opts.public-key", "reality-opts.short-id",
	"obfs", "obfs-password", "plugin", "plugin-opts.host", "plugin-opts.password",
	"ports", "protocol", "obfs-param", "protocol-param",
}

// Fingerprint is a short digest of what a node is regardless of its name.
// A network of tcp is the default spelled out, and counts as none.
func Fingerprint(m map[string]any) string {
	var parts []string
	for _, k := range fingerprintKeys {
		if v, ok := lookup(m, k); ok {
			if k == "network" && v == "tcp" {
				continue
			}
			parts = append(parts, k+"="+canonical(v))
		}
	}
	sort.Strings(parts)
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:8])
}

func lookup(m map[string]any, path string) (any, bool) {
	var cur any = m
	for _, k := range strings.Split(path, ".") {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = mm[k]; !ok {
			return nil, false
		}
	}
	return cur, cur != nil && cur != ""
}

// canonical writes a value so that the same value always reads the same,
// whichever type the YAML or the converter gave it (443, "443", 443.0).
func canonical(v any) string {
	if n, ok := toInt(v); ok {
		return strconv.Itoa(n)
	}
	switch x := v.(type) {
	case []any:
		s := make([]string, len(x))
		for i, e := range x {
			s[i] = canonical(e)
		}
		return "[" + strings.Join(s, ",") + "]"
	}
	return fmt.Sprint(v)
}

func toInt(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case uint16:
		return int(x), true
	case float64:
		if x == float64(int(x)) {
			return int(x), true
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(x)); err == nil {
			return n, true
		}
	}
	return 0, false
}

// NewID makes a node's ID: random, as an ID must outlive any field of the
// node, its fingerprint included.
func NewID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
