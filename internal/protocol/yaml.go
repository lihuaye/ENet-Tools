package protocol

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// head is the keys a config's YAML starts with, in this order; the rest
// follow by name.
var head = []string{"name", "type", "server", "port"}

// YAML is cfg as mihomo's proxies entry, its head first.
func YAML(cfg map[string]any) string {
	n := mapping(cfg, true)
	out, err := yaml.Marshal(n)
	if err != nil {
		return fmt.Sprintf("# %v", err)
	}
	return string(out)
}

func mapping(m map[string]any, top bool) *yaml.Node {
	n := &yaml.Node{Kind: yaml.MappingNode}
	keys := sortedKeys(m)
	if top {
		slices.SortStableFunc(keys, func(a, b string) int { return rank(a) - rank(b) })
	}
	for _, k := range keys {
		var v yaml.Node
		if sub, ok := asMap(m[k]); ok {
			v = *mapping(sub, false)
		} else if err := v.Encode(m[k]); err != nil {
			continue
		}
		n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: k}, &v)
	}
	return n
}

func rank(k string) int {
	if i := slices.Index(head, k); i >= 0 {
		return i
	}
	return len(head)
}

// ParseYAML reads one proxy config: a mapping, or a list of one (as copied
// from a proxies list).
func ParseYAML(text string) (map[string]any, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("配置是空的")
	}
	var doc any
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return nil, fmt.Errorf("配置不是有效的 YAML：%w", err)
	}
	if list, ok := doc.([]any); ok {
		if len(list) != 1 {
			return nil, errors.New("配置里只能有一个节点")
		}
		doc = list[0]
	}
	m, ok := doc.(map[string]any)
	if !ok {
		return nil, errors.New("配置应该是 name: …、type: … 这样的键值")
	}
	return m, nil
}
