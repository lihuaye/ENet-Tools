// Package model holds the types the other packages share: nodes, the
// subscriptions they come from, the local ports mapped to them, and the
// user's settings.
package model

import "time"

// SourceManual is the Source of a node added on its own (a pasted link, a
// QR code, a form) rather than from a subscription: refreshing a
// subscription never touches it.
const SourceManual = "manual"

// Node is a proxy node.
type Node struct {
	// ID identifies the node for as long as it lives. It is given once, when
	// the node first appears, and kept through refreshes that match it.
	ID string `json:"id"`
	// Source is the ID of the subscription it came from, or SourceManual.
	Source string `json:"source"`
	Name   string `json:"name"`
	// Proto is the node's mihomo proxy type: vless, anytls, trojan, ss,
	// hysteria2, vmess, tuic …
	Proto  string `json:"proto"`
	Server string `json:"server"`
	Port   int    `json:"port"`
	// Config is the node as a mihomo proxy mapping (Clash's proxies: entry),
	// which the engine hands to mihomo as is.
	Config map[string]any `json:"config"`
	// Fingerprint is what the node is regardless of its name: protocol,
	// address, credentials and transport. A refresh matches nodes by it.
	Fingerprint string `json:"fingerprint"`
	// Upstream is the ID of the node this one is reached through (a chain:
	// an airport's node, then a residential SOCKS5 behind it), "" to reach
	// its server directly.
	Upstream string `json:"upstream,omitempty"`
}

// Subscription is an airport's subscription link.
type Subscription struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	UpdatedAt time.Time `json:"updatedAt,omitzero"`
}

// ProxyType is what a local port speaks.
type ProxyType string

const (
	// Mixed takes both SOCKS5 and HTTP on one port.
	Mixed  ProxyType = "mixed"
	SOCKS5 ProxyType = "socks5"
	HTTP   ProxyType = "http"
)

// Valid reports whether t is one of the three types.
func (t ProxyType) Valid() bool { return t == Mixed || t == SOCKS5 || t == HTTP }

// Auth is a local port's user name and password.
type Auth struct {
	User string `json:"user"`
	Pass string `json:"pass"`
}

// Mapping binds one local port to one node. The port is the mapping's
// identity: it stays as long as the mapping does, whatever happens to the
// node, since a fingerprint browser's profile holds it.
type Mapping struct {
	Port int       `json:"port"`
	Type ProxyType `json:"type"`
	// NodeID is the node it forwards to. It may name a node that is gone
	// from its subscription: the mapping then waits for another node.
	NodeID string `json:"nodeId"`
	// Listen is the address to listen on: 127.0.0.1, or 0.0.0.0 for the
	// local network, which needs Auth.
	Listen string `json:"listen"`
	Auth   *Auth  `json:"auth,omitempty"`
	// UDP says that the port relays UDP too, through the node: what a
	// SOCKS5 client asks for with UDP ASSOCIATE (a browser's WebRTC). Off,
	// as it is for a port made before there was the choice, the port
	// refuses the request; HTTP has no UDP.
	UDP bool `json:"udp,omitempty"`
	// Enabled says whether it should run; a stopped mapping keeps its port.
	Enabled bool `json:"enabled"`
}

// Settings are the user's choices.
type Settings struct {
	// PortFrom and PortTo bound the ports given out automatically.
	PortFrom      int       `json:"portFrom"`
	PortTo        int       `json:"portTo"`
	DefaultType   ProxyType `json:"defaultType"`
	DefaultListen string    `json:"defaultListen"`
	// DefaultUDP is whether a new port relays UDP.
	DefaultUDP bool `json:"defaultUDP,omitempty"`
	// Autostart starts the enabled mappings when the app starts.
	Autostart bool   `json:"autostart"`
	TestURL   string `json:"testURL"`
	// Appearance is "system", "light" or "dark".
	Appearance string `json:"appearance"`
	// TrayDown and TrayUp show what the ports download and what they
	// upload, all together, beside the tray's icon, where the system shows
	// words there (macOS). Each is on its own: either, both or neither.
	TrayDown bool `json:"trayDown,omitempty"`
	TrayUp   bool `json:"trayUp,omitempty"`
	// LogLevel is the least that is recorded in the log, under Mihomo's
	// names for its own log-level: "debug", "info", "warning", "error" or
	// "silent". Settings saved before there was a log have none, which
	// reads as "info".
	LogLevel string `json:"logLevel,omitempty"`
}

// DefaultSettings are the settings before the user changes any.
func DefaultSettings() Settings {
	return Settings{
		PortFrom:      20000,
		PortTo:        29999,
		DefaultType:   Mixed,
		DefaultListen: "127.0.0.1",
		Autostart:     true,
		TestURL:       "https://www.gstatic.com/generate_204",
		Appearance:    "system",
		LogLevel:      "info",
	}
}
