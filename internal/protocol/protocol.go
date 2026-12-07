// Package protocol describes the proxy protocols a node can be typed in
// with: for each, the fields of its form, which of them show for what has
// been chosen, and how the form's values make a mihomo proxy config and
// are read back from one.
//
// A field's key is mihomo's key for it, dotted for nesting
// (reality-opts.public-key), so the config the form makes goes to
// adapter.ParseProxy as it is. The few choices mihomo spells otherwise
// (the security of a connection, HTTPUpgrade) have keys starting with "_".
package protocol

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Kind is how a field is edited.
type Kind int

const (
	Text Kind = iota
	Secret
	Number // a whole number, written to the config as one
	Select
	Bool
	TextArea
	List // comma-separated, written to the config as a list
)

// Section is the part of the form a field sits in.
type Section int

const (
	Auth Section = iota
	Transport
	TLS
	Advanced
)

// Values are a form's values by field key, as typed: "" for a field left
// empty or a box not checked, "true" for one checked.
type Values map[string]string

// Option is a choice of a Select: what goes in the config, and what the
// form shows ("" shows as Label too).
type Option struct{ Value, Label string }

// Field is one field of a form.
type Field struct {
	Key         string
	Label       string
	Kind        Kind
	Section     Section
	Options     []Option
	Required    bool
	Placeholder string
	// Note says what the field is for, below it.
	Note string
	// Default is its value in a new form.
	Default string
	// Numeric writes a Select's value as a number.
	Numeric bool
	// Show reports whether the field applies to what else was chosen; nil
	// is always. A field that does not show writes nothing.
	Show func(Values) bool
}

// Shows reports whether f applies, given v.
func (f Field) Shows(v Values) bool { return f.Show == nil || f.Show(v) }

// Protocol is a protocol's form.
type Protocol struct {
	// ID is mihomo's type for it.
	ID    string
	Label string
	// Group is where the protocol list puts it: 常用, 其他 or 上游代理.
	Group string
	// Note is said above its fields.
	Note   string
	Fields []Field
}

// Keys of the fields every protocol has, at the top of its form.
const (
	KeyName   = "name"
	KeyServer = "server"
	KeyPort   = "port"
	// KeySecurity is none, tls or reality: mihomo's tls and reality-opts.
	KeySecurity = "_security"
	// KeyNetwork is the transport, httpupgrade among them: mihomo's ws
	// with ws-opts.v2ray-http-upgrade.
	KeyNetwork = "network"
)

// Groups are the protocol list's groups, in order.
var Groups = []string{"常用", "其他", "上游代理"}

// All is every protocol, in the order the list shows them.
func All() []*Protocol { return protocols }

// Find is the protocol of mihomo type id, nil for one with no form.
func Find(id string) *Protocol {
	for _, p := range protocols {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// Defaults are a new form's values.
func (p *Protocol) Defaults() Values {
	v := Values{KeyPort: "443"}
	for _, f := range p.Fields {
		switch {
		case f.Default != "":
			v[f.Key] = f.Default
		case f.Kind == Select && len(f.Options) > 0 && !hasValue(f.Options, ""):
			v[f.Key] = f.Options[0].Value
		}
	}
	return v
}

func hasValue(opts []Option, value string) bool {
	return slices.ContainsFunc(opts, func(o Option) bool { return o.Value == value })
}

// In is the fields of section s that show, given v.
func (p *Protocol) In(s Section, v Values) []Field {
	var out []Field
	for _, f := range p.Fields {
		if f.Section == s && f.Shows(v) {
			out = append(out, f)
		}
	}
	return out
}

// Missing is the keys of the required fields left empty, of those that show.
func (p *Protocol) Missing(v Values) []string {
	var out []string
	for _, k := range []string{KeyServer, KeyPort} {
		if strings.TrimSpace(v[k]) == "" {
			out = append(out, k)
		}
	}
	for _, f := range p.Fields {
		if f.Required && f.Shows(v) && strings.TrimSpace(v[f.Key]) == "" {
			out = append(out, f.Key)
		}
	}
	return out
}

// Build makes the mihomo config of the form's values, keeping from extra
// (what a config read had that no field of the form holds) all the form
// doesn't set.
func (p *Protocol) Build(v Values, extra map[string]any) map[string]any {
	cfg := map[string]any{}
	for _, k := range sortedKeys(extra) {
		setPath(cfg, k, extra[k])
	}
	name := strings.TrimSpace(v[KeyName])
	if name == "" {
		name = strings.TrimSpace(v[KeyServer])
	}
	cfg["name"] = name
	cfg["type"] = p.ID
	cfg["server"] = strings.TrimSpace(v[KeyServer])
	cfg["port"] = number(v[KeyPort])
	if p.has(KeyNetwork) {
		switch n := v[KeyNetwork]; n {
		case "", "tcp":
			delete(cfg, "network")
		case "httpupgrade":
			cfg["network"] = "ws"
			setPath(cfg, "ws-opts.v2ray-http-upgrade", true)
		default:
			cfg["network"] = n
		}
	}
	if p.has(KeySecurity) {
		sec := v[KeySecurity]
		if p.securityFlag() {
			if sec == "tls" || sec == "reality" {
				cfg["tls"] = true
			} else {
				delete(cfg, "tls")
			}
		}
		if sec != "reality" {
			delete(cfg, "reality-opts")
		}
	}
	for _, f := range p.Fields {
		if strings.HasPrefix(f.Key, "_") || f.Key == KeyNetwork {
			continue
		}
		raw := strings.TrimSpace(v[f.Key])
		if !f.Shows(v) || raw == "" {
			deletePath(cfg, f.Key)
			continue
		}
		switch {
		case f.Kind == Bool:
			setPath(cfg, f.Key, raw == "true")
		case f.Kind == Number, f.Numeric:
			setPath(cfg, f.Key, number(raw))
		case f.Kind == List:
			var items []string
			for _, s := range strings.Split(raw, ",") {
				if s = strings.TrimSpace(s); s != "" {
					items = append(items, s)
				}
			}
			setPath(cfg, f.Key, items)
		case f.Kind == TextArea:
			setPath(cfg, f.Key, v[f.Key]) // its lines, as typed
		default:
			setPath(cfg, f.Key, raw)
		}
	}
	return cfg
}

// number is s as a number when it is one, else s, for mihomo to refuse.
func number(s string) any {
	s = strings.TrimSpace(s)
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return s
}

func (p *Protocol) has(key string) bool {
	return slices.ContainsFunc(p.Fields, func(f Field) bool { return f.Key == key })
}

// securityFlag reports whether the protocol says TLS with tls: true (vless,
// vmess); trojan and others always speak it.
func (p *Protocol) securityFlag() bool { return p.ID == "vless" || p.ID == "vmess" }

// FromConfig reads a mihomo config (a share link's, a node's) into the form
// of its protocol: the values of its fields, and what else it holds, which
// Build keeps. p is nil for a protocol with no form.
func FromConfig(cfg map[string]any) (p *Protocol, v Values, extra map[string]any) {
	typ, _ := cfg["type"].(string)
	if p = Find(typ); p == nil {
		return nil, nil, nil
	}
	v = Values{}
	v[KeyName] = str(cfg["name"])
	v[KeyServer] = str(cfg["server"])
	v[KeyPort] = str(cfg["port"])
	used := map[string]bool{"name": true, "type": true, "server": true, "port": true}
	if p.has(KeyNetwork) {
		used["network"] = true
		n := str(cfg["network"])
		if up, _ := lookup(cfg, "ws-opts.v2ray-http-upgrade"); n == "ws" && truth(up) {
			n = "httpupgrade"
			used["ws-opts.v2ray-http-upgrade"] = true
		}
		if n == "" {
			n = "tcp"
		}
		v[KeyNetwork] = n
	}
	if p.has(KeySecurity) {
		_, reality := cfg["reality-opts"]
		switch {
		case reality:
			v[KeySecurity] = "reality"
		case !p.securityFlag() || truth(cfg["tls"]):
			v[KeySecurity] = "tls"
		default:
			v[KeySecurity] = "none"
		}
		if p.securityFlag() {
			used["tls"] = true
		}
	}
	for _, f := range p.Fields {
		if strings.HasPrefix(f.Key, "_") || f.Key == KeyNetwork {
			continue
		}
		used[f.Key] = true
		val, ok := lookup(cfg, f.Key)
		if !ok {
			continue
		}
		switch x := val.(type) {
		case bool:
			if x {
				v[f.Key] = "true"
			}
		case []any:
			var items []string
			for _, i := range x {
				items = append(items, str(i))
			}
			v[f.Key] = strings.Join(items, ", ")
		case []string:
			v[f.Key] = strings.Join(x, ", ")
		default:
			v[f.Key] = str(x)
		}
	}
	extra = map[string]any{}
	for k, val := range leaves(cfg, "") {
		// The upstream is the app's to keep, by node, not mihomo's by name.
		if !used[k] && k != "dialer-proxy" {
			extra[k] = val
		}
	}
	return p, v, extra
}

func str(x any) string {
	if x == nil {
		return ""
	}
	return fmt.Sprint(x)
}

func truth(x any) bool {
	b, _ := x.(bool)
	return b
}

// lookup finds the value at a dotted path.
func lookup(m map[string]any, path string) (any, bool) {
	var cur any = m
	for _, k := range strings.Split(path, ".") {
		mm, ok := asMap(cur)
		if !ok {
			return nil, false
		}
		if cur, ok = mm[k]; !ok {
			return nil, false
		}
	}
	return cur, true
}

func asMap(x any) (map[string]any, bool) {
	switch m := x.(type) {
	case map[string]any:
		return m, true
	case map[any]any:
		out := map[string]any{}
		for k, v := range m {
			out[fmt.Sprint(k)] = v
		}
		return out, true
	}
	return nil, false
}

// leaves flattens m's maps into dotted paths; lists and other values are
// leaves.
func leaves(m map[string]any, prefix string) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		path := prefix + k
		if sub, ok := asMap(v); ok && len(sub) > 0 {
			maps.Copy(out, leaves(sub, path+"."))
			continue
		}
		out[path] = v
	}
	return out
}

func setPath(m map[string]any, path string, v any) {
	ks := strings.Split(path, ".")
	cur := m
	for _, k := range ks[:len(ks)-1] {
		next, ok := cur[k].(map[string]any)
		if !ok {
			next = map[string]any{}
			cur[k] = next
		}
		cur = next
	}
	cur[ks[len(ks)-1]] = v
}

// deletePath removes the value at path, and the maps it leaves empty.
func deletePath(m map[string]any, path string) {
	ks := strings.Split(path, ".")
	if len(ks) == 1 {
		delete(m, path)
		return
	}
	sub, ok := m[ks[0]].(map[string]any)
	if !ok {
		return
	}
	deletePath(sub, strings.Join(ks[1:], "."))
	if len(sub) == 0 {
		delete(m, ks[0])
	}
}

func sortedKeys(m map[string]any) []string {
	ks := slices.Collect(maps.Keys(m))
	sort.Strings(ks)
	return ks
}
