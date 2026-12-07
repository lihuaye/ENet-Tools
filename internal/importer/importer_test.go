package importer

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"

	"enet-tools/internal/model"
)

const uuid = "b831381d-6324-4d53-ad4f-8cda48b30811"

// links are share links of the protocols airports serve, with made-up values.
func links(t *testing.T) map[string]string {
	t.Helper()
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pbk := base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes())
	ssUser := base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:ss-pass"))
	vmess := base64.StdEncoding.EncodeToString([]byte(`{"v":"2","ps":"vmess-ws","add":"vm.example.com","port":"443","id":"` + uuid + `","aid":"0","net":"ws","type":"none","host":"vm.example.com","path":"/ws","tls":"tls"}`))
	return map[string]string{
		"vless-reality": "vless://" + uuid + "@reality.example.com:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=www.microsoft.com&fp=chrome&pbk=" + pbk + "&sid=6ba85179e30d4fc2&type=tcp#东京 Reality",
		"vless-ws":      "vless://" + uuid + "@ws.example.com:443?encryption=none&security=tls&sni=ws.example.com&type=ws&host=ws.example.com&path=%2Fray#vless-ws",
		"anytls":        "anytls://any-pass@any.example.com:8443?sni=any.example.com&insecure=1#美国 AnyTLS",
		"trojan":        "trojan://trojan-pass@trojan.example.com:443?security=tls&sni=trojan.example.com#trojan",
		"ss":            "ss://" + ssUser + "@ss.example.com:8388#ss",
		"hysteria2":     "hy2://hy2-pass@hy2.example.com:20443/?sni=hy2.example.com&obfs=salamander&obfs-password=op#香港 Hy2",
		"vmess":         "vmess://" + vmess,
	}
}

// Every protocol's share link reads as a node of that protocol, address and
// port; the same links in base64, as subscriptions serve them, read the same.
func TestParseShareLinks(t *testing.T) {
	ls := links(t)
	want := map[string][3]any{
		"vless-reality": {"vless", "reality.example.com", 443},
		"vless-ws":      {"vless", "ws.example.com", 443},
		"anytls":        {"anytls", "any.example.com", 8443},
		"trojan":        {"trojan", "trojan.example.com", 443},
		"ss":            {"ss", "ss.example.com", 8388},
		"hysteria2":     {"hysteria2", "hy2.example.com", 20443},
		"vmess":         {"vmess", "vm.example.com", 443},
	}
	var all []string
	for _, l := range ls {
		all = append(all, l)
	}
	text := strings.Join(all, "\n")
	plain, errs := Parse([]byte(text), "s1")
	if len(errs) > 0 {
		t.Fatalf("errors: %v", errs)
	}
	if len(plain) != len(want) {
		t.Fatalf("got %d nodes, want %d", len(plain), len(want))
	}
	got := map[string][3]any{}
	for _, n := range plain {
		got[n.Server] = [3]any{n.Proto, n.Server, n.Port}
		if n.Source != "s1" || n.Fingerprint == "" || n.Config == nil {
			t.Errorf("%s: source %q, fingerprint %q", n.Name, n.Source, n.Fingerprint)
		}
	}
	for k, w := range want {
		if got[w[1].(string)] != w {
			t.Errorf("%s: got %v, want %v", k, got[w[1].(string)], w)
		}
	}

	b64, errs := Parse([]byte(base64.StdEncoding.EncodeToString([]byte(text))), "s1")
	if len(errs) > 0 || len(b64) != len(plain) {
		t.Fatalf("base64: %d nodes, errors %v", len(b64), errs)
	}
	prints := map[string]bool{}
	for _, n := range plain {
		prints[n.Fingerprint] = true
	}
	for _, n := range b64 {
		if !prints[n.Fingerprint] {
			t.Errorf("base64 %s reads as another node", n.Name)
		}
	}
}

// Clash YAML's proxies read as nodes, a port written as a string included,
// and a node mihomo rejects comes back as an error beside the others.
func TestParseClashYAML(t *testing.T) {
	doc := `
mixed-port: 7890
proxies:
  - {name: 东京, type: vless, server: jp.example.com, port: "443", uuid: ` + uuid + `, network: tcp, tls: true}
  - {name: 新加坡, type: trojan, server: sg.example.com, port: 443, password: p, sni: sg.example.com}
  - {name: 坏的, type: vless, server: bad.example.com, port: 443}
proxy-groups: []
`
	nodes, errs := Parse([]byte(doc), "s1")
	if len(nodes) != 2 {
		t.Fatalf("got %d nodes, want 2", len(nodes))
	}
	if nodes[0].Port != 443 || nodes[0].Name != "东京" {
		t.Errorf("first node: %+v", nodes[0])
	}
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "坏的") {
		t.Errorf("errors %v, want one naming 坏的", errs)
	}
}

// Text with no node in it says so.
func TestParseNothing(t *testing.T) {
	for _, text := range []string{"", "hello", "https://example.com/not-a-node"} {
		if _, errs := Parse([]byte(text), "s1"); len(errs) != 1 || !errors.Is(errs[0], ErrNoNodes) {
			t.Errorf("Parse(%q) errors %v, want ErrNoNodes", text, errs)
		}
	}
}

// Airports list a node twice under two names: it is kept once.
func TestParseKeepsOneOfDuplicates(t *testing.T) {
	a := "trojan://p@t.example.com:443?sni=t.example.com#东京 01"
	b := "trojan://p@t.example.com:443?sni=t.example.com#Tokyo 01"
	nodes, _ := Parse([]byte(a+"\n"+b), "s1")
	if len(nodes) != 1 || nodes[0].Name != "东京 01" {
		t.Errorf("got %v, want the first of the two", nodes)
	}
}

// A node's fingerprint follows what it is, not its name nor the random
// User-Agent a converter gives a WebSocket.
func TestFingerprint(t *testing.T) {
	base := func() map[string]any {
		return map[string]any{
			"name": "东京", "type": "vless", "server": "jp.example.com", "port": 443, "uuid": uuid,
			"network": "ws", "ws-opts": map[string]any{"path": "/ray", "headers": map[string]any{"Host": "jp.example.com", "User-Agent": "a"}},
		}
	}
	a := Fingerprint(base())
	renamed := base()
	renamed["name"], renamed["port"] = "Tokyo", "443"
	renamed["ws-opts"].(map[string]any)["headers"].(map[string]any)["User-Agent"] = "b"
	if Fingerprint(renamed) != a {
		t.Errorf("a new name, a string port or another User-Agent changed the fingerprint")
	}
	moved := base()
	moved["uuid"] = "00000000-0000-0000-0000-000000000000"
	if Fingerprint(moved) == a {
		t.Errorf("new credentials kept the fingerprint")
	}
}

func node(id, name, print string) model.Node {
	return model.Node{ID: id, Name: name, Fingerprint: print, Source: "s1"}
}

// A refresh keeps a node's ID by its fingerprint whatever its name, else by
// its name when one old node alone has it; the rest come and go.
func TestRefresh(t *testing.T) {
	old := []model.Node{
		node("a", "东京 01", "fa"),
		node("b", "香港 01", "fb"),
		node("c", "伦敦", "fc"),
		node("d", "美国", "fd1"),
		node("e", "美国", "fd2"),
	}
	fresh := []model.Node{
		node("", "东京 01 IPLC", "fa"), // renamed: same node
		node("", "香港 01", "fb-new"),  // new address: matched by its one name
		node("", "美国", "fd3"),        // two old nodes share the name: no match
		node("", "新加坡", "fs"),        // new
	}
	r := Refresh(old, fresh)
	if r.Nodes[0].ID != "a" || r.Nodes[0].Name != "东京 01 IPLC" {
		t.Errorf("renamed node: %+v", r.Nodes[0])
	}
	if r.Nodes[1].ID != "b" || len(r.Changed) != 1 || r.Changed[0] != "b" {
		t.Errorf("changed node: %+v, changed %v", r.Nodes[1], r.Changed)
	}
	for _, i := range []int{2, 3} {
		if id := r.Nodes[i].ID; id == "" || id == "d" || id == "e" {
			t.Errorf("node %d got ID %q, want a new one", i, id)
		}
	}
	removed := map[string]bool{}
	for _, id := range r.Removed {
		removed[id] = true
	}
	if len(r.Removed) != 3 || !removed["c"] || !removed["d"] || !removed["e"] {
		t.Errorf("removed %v, want c, d and e", r.Removed)
	}
}

// A subscription is asked for Clash YAML, and a failing one says how.
func TestFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gone" {
			http.Error(w, "gone", http.StatusGone)
			return
		}
		fmt.Fprint(w, r.Header.Get("User-Agent"))
	}))
	defer srv.Close()
	body, err := Fetch(context.Background(), srv.Client(), srv.URL+"/sub")
	if err != nil || string(body) != userAgent {
		t.Errorf("Fetch = %q, %v; want the server to see %q", body, err, userAgent)
	}
	if _, err := Fetch(context.Background(), srv.Client(), srv.URL+"/gone"); err == nil || !strings.Contains(err.Error(), "410") {
		t.Errorf("a 410 gave %v", err)
	}
}

// A network of tcp spelled out is the default left out: a node typed in a
// form and the same node from a link are one node.
func TestFingerprintTCPIsDefault(t *testing.T) {
	a := map[string]any{"type": "vless", "server": "a.example.com", "port": 443, "uuid": "u"}
	b := map[string]any{"type": "vless", "server": "a.example.com", "port": 443, "uuid": "u", "network": "tcp"}
	if Fingerprint(a) != Fingerprint(b) {
		t.Error("network: tcp makes another node")
	}
	b["network"] = "ws"
	if Fingerprint(a) == Fingerprint(b) {
		t.Error("network: ws is the same node")
	}
}

// qrPicture is a PNG of a QR code for each of texts, side by side.
func qrPicture(t *testing.T, texts ...string) []byte {
	t.Helper()
	const side = 300
	pic := image.NewGray(image.Rect(0, 0, side*len(texts)+40, side+40))
	draw.Draw(pic, pic.Bounds(), image.White, image.Point{}, draw.Src)
	for i, text := range texts {
		m, err := qrcode.NewQRCodeWriter().Encode(text, gozxing.BarcodeFormat_QR_CODE, side, side, nil)
		if err != nil {
			t.Fatal(err)
		}
		for y := 0; y < side; y++ {
			for x := 0; x < side; x++ {
				if m.Get(x, y) {
					pic.SetGray(20+i*side+x, 20+y, color.Gray{})
				}
			}
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, pic); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A picture's QR codes read as the links they hold, several in one
// picture too; a picture without one says so.
func TestDecodeQR(t *testing.T) {
	a := "trojan://p@t.example.com:443?sni=t.example.com#东京 01"
	b := "anytls://any-pass@any.example.com:8443?sni=any.example.com#美国"
	for _, texts := range [][]string{{a}, {a, b}} {
		got, err := DecodeQR(qrPicture(t, texts...))
		slices.Sort(got)
		want := slices.Sorted(slices.Values(texts))
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%d codes: %q, %v", len(texts), got, err)
		}
	}
	var blank bytes.Buffer
	_ = png.Encode(&blank, image.NewGray(image.Rect(0, 0, 200, 200)))
	if _, err := DecodeQR(blank.Bytes()); !errors.Is(err, ErrNoQR) {
		t.Errorf("a blank picture: %v", err)
	}
	if _, err := DecodeQR([]byte("not a picture")); err == nil {
		t.Error("text read as a picture")
	}
}
