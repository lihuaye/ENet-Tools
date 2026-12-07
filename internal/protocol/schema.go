package protocol

import "slices"

// The protocols' forms. Keys are mihomo's (see the package doc); labels
// and notes are the form's words.

func opts(values ...string) []Option {
	out := make([]Option, len(values))
	for i, v := range values {
		out[i] = Option{Value: v, Label: v}
	}
	return out
}

// none is an empty choice, shown as label.
func none(label string, rest ...string) []Option {
	return append([]Option{{Value: "", Label: label}}, opts(rest...)...)
}

func is(key string, values ...string) func(Values) bool {
	return func(v Values) bool { return slices.Contains(values, v[key]) }
}

func set(key string) func(Values) bool {
	return func(v Values) bool { return v[key] != "" }
}

var (
	fingerprints = none("不伪装", "chrome", "firefox", "safari", "ios", "android", "edge", "360", "qq", "random")
	ssCiphers    = opts("2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm", "2022-blake3-chacha20-poly1305",
		"aes-128-gcm", "aes-256-gcm", "chacha20-ietf-poly1305", "xchacha20-ietf-poly1305", "none")
	networkLabels = map[string]string{"tcp": "TCP", "ws": "WebSocket", "grpc": "gRPC", "h2": "HTTP/2", "http": "HTTP 伪装", "httpupgrade": "HTTPUpgrade"}
)

// network is the transport choice of a protocol speaking those in nets,
// and the fields each of them takes.
func network(nets ...string) []Field {
	var o []Option
	for _, n := range nets {
		o = append(o, Option{Value: n, Label: networkLabels[n]})
	}
	ws := is(KeyNetwork, "ws", "httpupgrade")
	return []Field{
		{Key: KeyNetwork, Label: "传输方式", Kind: Select, Section: Transport, Options: o},
		{Key: "ws-opts.path", Label: "路径", Section: Transport, Placeholder: "/", Show: ws},
		{Key: "ws-opts.headers.Host", Label: "Host", Section: Transport, Show: ws},
		{Key: "ws-opts.max-early-data", Label: "Early Data 长度", Kind: Number, Section: Transport, Placeholder: "2048", Show: is(KeyNetwork, "ws")},
		{Key: "ws-opts.early-data-header-name", Label: "Early Data 头", Section: Transport, Placeholder: "Sec-WebSocket-Protocol", Show: is(KeyNetwork, "ws")},
		{Key: "grpc-opts.grpc-service-name", Label: "Service Name", Section: Transport, Show: is(KeyNetwork, "grpc")},
		{Key: "h2-opts.host", Label: "Host", Kind: List, Section: Transport, Note: "多个用逗号分隔。", Show: is(KeyNetwork, "h2")},
		{Key: "h2-opts.path", Label: "路径", Section: Transport, Placeholder: "/", Show: is(KeyNetwork, "h2")},
		{Key: "http-opts.path", Label: "路径", Kind: List, Section: Transport, Placeholder: "/", Note: "多个用逗号分隔。", Show: is(KeyNetwork, "http")},
		{Key: "http-opts.headers.Host", Label: "Host", Kind: List, Section: Transport, Note: "多个用逗号分隔。", Show: is(KeyNetwork, "http")},
	}
}

// tlsSpec is what a protocol's TLS section has.
type tlsSpec struct {
	security []string // none, tls, reality: a choice of them; nil for TLS always on
	toggle   bool     // TLS a box to check (an upstream SOCKS5 / HTTP proxy)
	sni      string   // the key of its server name: sni or servername
	uTLS     bool     // a client fingerprint
	alpn     string   // ALPN's placeholder; "" for none
	def      string   // the security a new form starts with; tls by default
}

func tlsFields(t tlsSpec) []Field {
	var f []Field
	on := func(Values) bool { return true }
	switch {
	case t.security != nil:
		labels := map[string]string{"none": "无", "tls": "TLS", "reality": "Reality"}
		var o []Option
		for _, s := range t.security {
			o = append(o, Option{Value: s, Label: labels[s]})
		}
		def := t.def
		if def == "" {
			def = "tls"
		}
		f = append(f, Field{Key: KeySecurity, Label: "安全", Kind: Select, Section: TLS, Options: o, Default: def})
		on = func(v Values) bool { return v[KeySecurity] != "none" }
	case t.toggle:
		f = append(f, Field{Key: "tls", Label: "启用 TLS", Kind: Bool, Section: TLS})
		on = set("tls")
	}
	if t.sni != "" {
		f = append(f, Field{Key: t.sni, Label: "SNI", Section: TLS, Placeholder: "留空则使用服务器地址", Show: on})
	}
	if t.uTLS {
		f = append(f, Field{Key: "client-fingerprint", Label: "TLS 指纹", Kind: Select, Section: TLS, Options: fingerprints, Show: on})
	}
	if t.alpn != "" {
		f = append(f, Field{Key: "alpn", Label: "ALPN", Kind: List, Section: TLS, Placeholder: t.alpn, Note: "多个用逗号分隔。", Show: on})
	}
	if slices.Contains(t.security, "reality") {
		reality := is(KeySecurity, "reality")
		f = append(f,
			Field{Key: "reality-opts.public-key", Label: "Reality 公钥", Section: TLS, Required: true, Note: "分享链接里的 pbk。", Show: reality},
			Field{Key: "reality-opts.short-id", Label: "Short ID", Section: TLS, Note: "分享链接里的 sid。", Show: reality})
	}
	f = append(f, Field{Key: "skip-cert-verify", Label: "跳过证书验证（不安全）", Kind: Bool, Section: TLS,
		Show: func(v Values) bool { return on(v) && v[KeySecurity] != "reality" }})
	return f
}

// common is the advanced fields every protocol has; udp for those that
// carry it.
func common(udp bool) []Field {
	var f []Field
	if udp {
		f = append(f, Field{Key: "udp", Label: "允许 UDP", Kind: Bool, Section: Advanced, Default: "true"})
	}
	return append(f,
		Field{Key: "tfo", Label: "TCP Fast Open", Kind: Bool, Section: Advanced},
		Field{Key: "ip-version", Label: "IP 版本", Kind: Select, Section: Advanced, Options: none("默认", "dual", "ipv4", "ipv6", "ipv4-prefer", "ipv6-prefer")})
}

func proto(id, label, group, note string, parts ...[]Field) *Protocol {
	p := &Protocol{ID: id, Label: label, Group: group, Note: note}
	for _, fs := range parts {
		p.Fields = append(p.Fields, fs...)
	}
	return p
}

func auth(fs ...Field) []Field {
	for i := range fs {
		fs[i].Section = Auth
	}
	return fs
}

func advanced(fs ...Field) []Field {
	for i := range fs {
		fs[i].Section = Advanced
	}
	return fs
}

var uuidField = Field{Key: "uuid", Label: "UUID", Required: true, Placeholder: "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"}

var protocols = []*Protocol{
	proto("vless", "VLESS", "常用", "",
		auth(uuidField,
			Field{Key: "flow", Label: "Flow", Kind: Select, Options: none("（空）", "xtls-rprx-vision"),
				Show: func(v Values) bool { return v[KeyNetwork] == "tcp" && v[KeySecurity] != "none" }}),
		network("tcp", "ws", "grpc", "h2", "httpupgrade"),
		tlsFields(tlsSpec{security: []string{"none", "tls", "reality"}, sni: "servername", uTLS: true, alpn: "h2,http/1.1", def: "reality"}),
		advanced(Field{Key: "packet-encoding", Label: "UDP 包编码", Kind: Select, Options: none("默认", "xudp", "packetaddr")}),
		common(true)),
	proto("anytls", "AnyTLS", "常用", "",
		auth(Field{Key: "password", Label: "密码", Kind: Secret, Required: true}),
		tlsFields(tlsSpec{sni: "sni", uTLS: true, alpn: "h2,http/1.1"}),
		advanced(
			Field{Key: "idle-session-check-interval", Label: "空闲检查间隔", Kind: Number, Placeholder: "30", Note: "单位：秒。"},
			Field{Key: "idle-session-timeout", Label: "空闲超时", Kind: Number, Placeholder: "30", Note: "单位：秒。"},
			Field{Key: "min-idle-session", Label: "最少空闲会话", Kind: Number, Placeholder: "0"}),
		common(true)),
	proto("trojan", "Trojan", "常用", "",
		auth(Field{Key: "password", Label: "密码", Kind: Secret, Required: true}),
		network("tcp", "ws", "grpc"),
		tlsFields(tlsSpec{security: []string{"tls", "reality"}, sni: "sni", uTLS: true, alpn: "h2,http/1.1"}),
		common(true)),
	proto("ss", "Shadowsocks", "常用", "",
		auth(
			Field{Key: "cipher", Label: "加密方式", Kind: Select, Options: ssCiphers, Required: true, Default: "aes-256-gcm"},
			Field{Key: "password", Label: "密码", Kind: Secret, Required: true},
			Field{Key: "plugin", Label: "插件", Kind: Select, Options: none("无", "obfs", "v2ray-plugin", "shadow-tls", "restls")},
			Field{Key: "plugin-opts.mode", Label: "混淆模式", Kind: Select, Options: opts("http", "tls", "websocket"), Show: is("plugin", "obfs", "v2ray-plugin")},
			Field{Key: "plugin-opts.host", Label: "伪装 Host", Placeholder: "bing.com", Show: set("plugin")},
			Field{Key: "plugin-opts.path", Label: "路径", Placeholder: "/", Show: is("plugin", "v2ray-plugin")},
			Field{Key: "plugin-opts.tls", Label: "插件启用 TLS", Kind: Bool, Show: is("plugin", "v2ray-plugin")},
			Field{Key: "plugin-opts.password", Label: "插件密码", Kind: Secret, Required: true, Show: is("plugin", "shadow-tls", "restls")},
			Field{Key: "plugin-opts.version", Label: "ShadowTLS 版本", Kind: Select, Options: opts("3", "2", "1"), Numeric: true, Show: is("plugin", "shadow-tls")},
			Field{Key: "plugin-opts.version-hint", Label: "Restls 版本", Kind: Select, Options: opts("tls13", "tls12"), Show: is("plugin", "restls")}),
		advanced(Field{Key: "udp-over-tcp", Label: "UDP over TCP", Kind: Bool}),
		common(true)),
	proto("hysteria2", "Hysteria2", "常用", "",
		auth(
			Field{Key: "password", Label: "密码", Kind: Secret, Required: true},
			Field{Key: "ports", Label: "端口跳跃", Placeholder: "20000-30000,443", Note: "可选。填写后在这些端口之间跳跃，上面的端口仍需填写。"},
			Field{Key: "obfs", Label: "混淆", Kind: Select, Options: none("无", "salamander")},
			Field{Key: "obfs-password", Label: "混淆密码", Kind: Secret, Required: true, Show: is("obfs", "salamander")},
			Field{Key: "up", Label: "上行带宽", Placeholder: "留空则用 BBR", Note: "单位 Mbps。"},
			Field{Key: "down", Label: "下行带宽", Placeholder: "留空则用 BBR", Note: "单位 Mbps。"}),
		tlsFields(tlsSpec{sni: "sni", alpn: "h3"}),
		common(true)),
	proto("vmess", "VMess", "常用", "",
		auth(uuidField,
			Field{Key: "alterId", Label: "AlterID", Kind: Number, Default: "0"},
			Field{Key: "cipher", Label: "加密", Kind: Select, Options: opts("auto", "aes-128-gcm", "chacha20-poly1305", "none")}),
		network("tcp", "ws", "grpc", "h2", "http"),
		tlsFields(tlsSpec{security: []string{"none", "tls"}, sni: "servername", uTLS: true, alpn: "h2,http/1.1"}),
		common(true)),
	proto("tuic", "TUIC v5", "常用", "",
		auth(
			Field{Key: "uuid", Label: "UUID", Required: true},
			Field{Key: "password", Label: "密码", Kind: Secret, Required: true},
			Field{Key: "congestion-controller", Label: "拥塞控制", Kind: Select, Options: opts("bbr", "cubic", "new_reno")},
			Field{Key: "udp-relay-mode", Label: "UDP 转发模式", Kind: Select, Options: opts("native", "quic")}),
		tlsFields(tlsSpec{sni: "sni", alpn: "h3"}),
		advanced(Field{Key: "reduce-rtt", Label: "0-RTT 握手", Kind: Bool}),
		common(true)),
	proto("hysteria", "Hysteria (v1)", "其他", "",
		auth(
			Field{Key: "auth-str", Label: "认证字符串", Kind: Secret, Required: true},
			Field{Key: "up", Label: "上行带宽", Required: true, Placeholder: "30", Note: "单位 Mbps。"},
			Field{Key: "down", Label: "下行带宽", Required: true, Placeholder: "200", Note: "单位 Mbps。"},
			Field{Key: "protocol", Label: "传输协议", Kind: Select, Options: opts("udp", "wechat-video", "faketcp")},
			Field{Key: "obfs", Label: "混淆密码", Kind: Secret}),
		tlsFields(tlsSpec{sni: "sni", alpn: "h3"}),
		common(true)),
	proto("ssr", "ShadowsocksR", "其他", "SSR 已多年无人维护、安全性较弱，仅为兼容旧节点保留。",
		auth(
			Field{Key: "cipher", Label: "加密方式", Kind: Select, Required: true, Options: opts("aes-256-cfb", "aes-128-cfb", "chacha20-ietf", "rc4-md5", "aes-256-ctr", "none")},
			Field{Key: "password", Label: "密码", Kind: Secret, Required: true},
			Field{Key: "obfs", Label: "混淆", Kind: Select, Options: opts("plain", "http_simple", "http_post", "random_head", "tls1.2_ticket_auth", "tls1.2_ticket_fastauth")},
			Field{Key: "obfs-param", Label: "混淆参数"},
			Field{Key: "protocol", Label: "协议", Kind: Select, Options: opts("origin", "auth_sha1_v4", "auth_aes128_md5", "auth_aes128_sha1", "auth_chain_a", "auth_chain_b")},
			Field{Key: "protocol-param", Label: "协议参数"}),
		common(true)),
	proto("wireguard", "WireGuard", "其他", "以用户态方式作为出站使用，不会在本机创建虚拟网卡。",
		auth(
			Field{Key: "private-key", Label: "本机私钥", Kind: Secret, Required: true},
			Field{Key: "public-key", Label: "对端公钥", Required: true},
			Field{Key: "pre-shared-key", Label: "预共享密钥", Kind: Secret, Note: "可选。"},
			Field{Key: "ip", Label: "本机 IPv4", Required: true, Placeholder: "172.16.0.2"},
			Field{Key: "ipv6", Label: "本机 IPv6", Note: "可选。"},
			Field{Key: "allowed-ips", Label: "Allowed IPs", Kind: List, Default: "0.0.0.0/0, ::/0", Note: "多个用逗号分隔。"},
			Field{Key: "mtu", Label: "MTU", Kind: Number, Placeholder: "1408"},
			Field{Key: "reserved", Label: "Reserved", Kind: List, Placeholder: "0, 0, 0", Note: "可选，WARP 节点填写。"}),
		common(true)),
	proto("snell", "Snell", "其他", "",
		auth(
			Field{Key: "psk", Label: "PSK", Kind: Secret, Required: true},
			Field{Key: "version", Label: "版本", Kind: Select, Options: opts("3", "2", "1"), Numeric: true},
			Field{Key: "obfs-opts.mode", Label: "混淆", Kind: Select, Options: none("无", "http", "tls")},
			Field{Key: "obfs-opts.host", Label: "混淆 Host", Show: set("obfs-opts.mode")}),
		common(true)),
	proto("mieru", "Mieru", "其他", "",
		auth(
			Field{Key: "username", Label: "用户名", Required: true},
			Field{Key: "password", Label: "密码", Kind: Secret, Required: true},
			Field{Key: "transport", Label: "传输", Kind: Select, Options: opts("TCP")},
			Field{Key: "port-range", Label: "端口范围", Placeholder: "2090-2099", Note: "可选。"},
			Field{Key: "multiplexing", Label: "多路复用", Kind: Select, Options: none("默认", "MULTIPLEXING_LOW", "MULTIPLEXING_MIDDLE", "MULTIPLEXING_HIGH", "MULTIPLEXING_OFF")}),
		common(true)),
	proto("ssh", "SSH", "其他", "",
		auth(
			Field{Key: "username", Label: "用户名", Required: true},
			Field{Key: "password", Label: "密码", Kind: Secret, Note: "和私钥二选一。"},
			Field{Key: "private-key", Label: "私钥", Kind: TextArea, Placeholder: "-----BEGIN OPENSSH PRIVATE KEY-----"},
			Field{Key: "private-key-passphrase", Label: "私钥口令", Kind: Secret},
			Field{Key: "host-key", Label: "服务器公钥", Kind: List, Note: "可选，用来校验服务器。"}),
		common(false)),
	proto("socks5", "SOCKS5", "上游代理", "接入已有的 SOCKS5 代理（例如住宅 IP）。在高级选项里设置前置节点，就能组成链式代理。",
		auth(
			Field{Key: "username", Label: "用户名", Note: "可选。"},
			Field{Key: "password", Label: "密码", Kind: Secret, Note: "可选。"}),
		tlsFields(tlsSpec{toggle: true}),
		common(true)),
	proto("http", "HTTP(S)", "上游代理", "接入已有的 HTTP 代理。在高级选项里设置前置节点，就能组成链式代理。",
		auth(
			Field{Key: "username", Label: "用户名", Note: "可选。"},
			Field{Key: "password", Label: "密码", Kind: Secret, Note: "可选。"}),
		tlsFields(tlsSpec{toggle: true, sni: "sni"}),
		common(false)),
}
