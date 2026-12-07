package protocol_test

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/metacubex/mihomo/adapter"

	"enet-tools/internal/importer"
	"enet-tools/internal/protocol"
)

const uuid = "b831381d-6324-4d53-ad4f-8cda48b30811"

// key is an X25519 key, as a Reality link spells one (raw URL base64), or
// a WireGuard config (std is set).
func key(t *testing.T, std ...bool) string {
	t.Helper()
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if len(std) > 0 {
		return base64.StdEncoding.EncodeToString(k.PublicKey().Bytes())
	}
	return base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes())
}

// filled is p's form as a user fills it in: its defaults, an address, and
// a plausible value in each field it requires.
func filled(t *testing.T, p *protocol.Protocol) protocol.Values {
	v := p.Defaults()
	v[protocol.KeyName], v[protocol.KeyServer] = "测试", "node.example.com"
	sample := map[string]string{
		"uuid": uuid, "reality-opts.public-key": key(t), "private-key": key(t, true), "public-key": key(t, true),
		"ip": "172.16.0.2", "username": "u", "up": "30", "down": "200",
	}
	for _, k := range p.Missing(v) {
		if s, ok := sample[k]; ok {
			v[k] = s
		} else {
			v[k] = "secret"
		}
	}
	if p.ID == "ssh" {
		v["password"] = "secret" // a password or a key, neither required alone
	}
	return v
}

// Every protocol's form, filled in, makes a config mihomo takes, whatever
// security and transport are chosen in it.
func TestFormsMakeConfigsMihomoTakes(t *testing.T) {
	for _, p := range protocol.All() {
		v := filled(t, p)
		cases := []protocol.Values{v}
		for _, f := range p.Fields {
			if f.Key != protocol.KeySecurity && f.Key != protocol.KeyNetwork {
				continue
			}
			for _, o := range f.Options {
				c := protocol.Values{}
				for k, x := range v {
					c[k] = x
				}
				c[f.Key] = o.Value
				for _, k := range p.Missing(c) {
					c[k] = filled(t, p)[k]
					if c[k] == "" {
						c[k] = key(t)
					}
				}
				cases = append(cases, c)
			}
		}
		for _, c := range cases {
			cfg := p.Build(c, nil)
			if _, err := adapter.ParseProxy(cfg); err != nil {
				t.Errorf("%s %v: %v\n%v", p.ID, c, err, cfg)
			}
		}
	}
}

// A share link read into its form and made back into a config is the same
// node: filling the form from a link loses nothing that makes it the node.
func TestLinkRoundTrip(t *testing.T) {
	pbk := base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	ssUser := base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:ss-pass"))
	vmess := base64.StdEncoding.EncodeToString([]byte(`{"v":"2","ps":"vmess-ws","add":"vm.example.com","port":"443","id":"` + uuid + `","aid":"0","net":"ws","type":"none","host":"vm.example.com","path":"/ws","tls":"tls"}`))
	for _, link := range []string{
		"vless://" + uuid + "@reality.example.com:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=www.microsoft.com&fp=chrome&pbk=" + pbk + "&sid=6ba85179e30d4fc2&type=tcp#东京 Reality",
		"vless://" + uuid + "@ws.example.com:443?encryption=none&security=tls&sni=ws.example.com&type=ws&host=ws.example.com&path=%2Fray#vless-ws",
		"vless://" + uuid + "@grpc.example.com:443?encryption=none&security=tls&type=grpc&serviceName=svc#vless-grpc",
		"anytls://any-pass@any.example.com:8443?sni=any.example.com&insecure=1#美国 AnyTLS",
		"trojan://trojan-pass@trojan.example.com:443?security=tls&sni=trojan.example.com#trojan",
		"ss://" + ssUser + "@ss.example.com:8388#ss",
		"hy2://hy2-pass@hy2.example.com:20443/?sni=hy2.example.com&obfs=salamander&obfs-password=op#香港 Hy2",
		"vmess://" + vmess,
		"tuic://" + uuid + ":tuic-pass@tuic.example.com:443?sni=tuic.example.com&congestion_control=bbr&alpn=h3#tuic",
		"socks5://user:pass@203.0.113.9:1080#住宅",
	} {
		nodes, errs := importer.Parse([]byte(link), "manual")
		if len(errs) > 0 || len(nodes) != 1 {
			t.Fatalf("%s: %v", link, errs)
		}
		n := nodes[0]
		p, v, extra := protocol.FromConfig(n.Config)
		if p == nil {
			t.Errorf("%s: no form for %q", n.Name, n.Proto)
			continue
		}
		cfg := p.Build(v, extra)
		if got := importer.Fingerprint(cfg); got != n.Fingerprint {
			t.Errorf("%s: another node after the form:\n%v\nwas\n%v", n.Name, cfg, n.Config)
		}
		if _, err := adapter.ParseProxy(cfg); err != nil {
			t.Errorf("%s: %v", n.Name, err)
		}
	}
}

// A field that no longer applies writes nothing: Reality's key goes when
// TLS is chosen instead, and Flow when the transport is not TCP.
func TestHiddenFieldsWriteNothing(t *testing.T) {
	p := protocol.Find("vless")
	v := filled(t, p)
	v[protocol.KeySecurity], v["flow"] = "reality", "xtls-rprx-vision"
	if cfg := p.Build(v, nil); cfg["reality-opts"] == nil || cfg["flow"] == nil {
		t.Fatalf("reality: %v", cfg)
	}
	v[protocol.KeySecurity] = "tls"
	v[protocol.KeyNetwork] = "ws"
	cfg := p.Build(v, nil)
	if _, ok := cfg["reality-opts"]; ok {
		t.Errorf("reality-opts with TLS: %v", cfg)
	}
	if _, ok := cfg["flow"]; ok {
		t.Errorf("flow over WebSocket: %v", cfg)
	}
}

// What a config has that the form has no field for (a header, multiplexing)
// stays through the form, unless the form says otherwise; a dialer-proxy,
// which names a proxy of mihomo's own, does not.
func TestFormKeepsWhatItHasNoFieldFor(t *testing.T) {
	cfg := map[string]any{
		"name": "ws", "type": "vless", "server": "ws.example.com", "port": 443, "uuid": uuid,
		"tls": true, "network": "ws", "dialer-proxy": "机场",
		"ws-opts": map[string]any{"path": "/ray", "headers": map[string]any{"Host": "a.example.com", "User-Agent": "Mozilla"}},
		"smux":    map[string]any{"enabled": true, "protocol": "h2mux"},
	}
	p, v, extra := protocol.FromConfig(cfg)
	v["ws-opts.headers.Host"] = "b.example.com"
	out := p.Build(v, extra)
	ws := out["ws-opts"].(map[string]any)
	headers := ws["headers"].(map[string]any)
	if headers["Host"] != "b.example.com" || headers["User-Agent"] != "Mozilla" || ws["path"] != "/ray" {
		t.Errorf("ws-opts %v", ws)
	}
	if smux, _ := out["smux"].(map[string]any); smux["protocol"] != "h2mux" {
		t.Errorf("smux %v", out["smux"])
	}
	if _, ok := out["dialer-proxy"]; ok {
		t.Errorf("dialer-proxy kept: %v", out)
	}
}

// A config written as YAML reads back as the same config, as one entry of
// a proxies list does too.
func TestYAMLRoundTrip(t *testing.T) {
	p := protocol.Find("vless")
	cfg := p.Build(filled(t, p), map[string]any{"smux": map[string]any{"enabled": true}})
	text := protocol.YAML(cfg)
	if !strings.HasPrefix(text, "name: 测试\ntype: vless\nserver: node.example.com\nport: 443\n") {
		t.Errorf("head:\n%s", text)
	}
	for _, in := range []string{text, "- " + strings.ReplaceAll(strings.TrimSpace(text), "\n", "\n  ")} {
		back, err := protocol.ParseYAML(in)
		if err != nil {
			t.Fatalf("%v\n%s", err, in)
		}
		if importer.Fingerprint(back) != importer.Fingerprint(cfg) || fmt.Sprint(back["smux"]) != fmt.Sprint(cfg["smux"]) {
			t.Errorf("%v\nwas %v", back, cfg)
		}
	}
}
