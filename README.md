# ENet Tools

## 为什么做这个工具

AdsPower 等指纹浏览器的代理设置只支持 SOCKS5、HTTP 这类常见协议，没法直接用 anytls、vless、hysteria2 这些节点。每次都要另外找工具转一遍，很不方便。

为了自己用着方便，我用 [Claude Code](https://claude.com/claude-code) 开发了这个小工具：把这些节点转成本地的 SOCKS5 / HTTP 端口，再填进浏览器环境里。这是一个个人项目。

它做的事情很少：

- **只开本地端口**：只有填写了端口的程序会走节点。不创建虚拟网卡（TUN），不修改系统代理，不需要管理员权限。
- **一个端口固定对应一个节点**：端口填进浏览器环境后不会变；订阅更新时按节点指纹匹配，节点改名了端口也跟着它走。
- **域名由节点远端解析**：本地不做 DNS 查询。

## 使用了 Mihomo

各种代理协议（vless、anytls、trojan、ss、hysteria2、vmess、tuic 等）的连接、加密和传输，以及分享链接的解析，都由 [Mihomo](https://github.com/MetaCubeX/mihomo)（Clash Meta 内核）完成。本工具只用了它的出站部分和本地 SOCKS5 / HTTP 监听，没有用它的规则分流、DNS 和 TUN。感谢 Mihomo 的开发者。

## 进度

| 步骤 | 内容 | 状态 |
|---|---|---|
| 1 | 项目骨架（结构参考 [egoist/mygo-music](https://github.com/egoist/mygo-music)）和核心层：解析、端口分配、存储、Mihomo 映射引擎、命令行 | ✅ |
| 2 | 界面（MyGo 原生 UI）：节点列表、订阅导入与更新、粘贴链接、转为代理（含批量）、端口映射页、设置已完成；手动填写节点待做 | 进行中 |
| 3 | 测速、出口 IP、二维码识别、托盘 | 未开始 |
| 4 | 打包、自动更新 | 未开始 |

## 命令行

```bash
go build -trimpath -ldflags "-s -w" -tags no_easytier,no_zerotier -o bin/enet ./cmd/enet

bin/enet parse 订阅.txt                       # 列出节点（也可以是订阅地址，或从标准输入读）
bin/enet run 'vless://…'                      # 开一个 Mixed 端口，自动选端口
bin/enet run -node 3 -port 20001 -type socks5 https://订阅地址
bin/enet run -listen 0.0.0.0 -user ads -pass 密码 'anytls://…'   # 局域网必须带账号密码
```

## 开发

```bash
go tool mygo dev            # 运行开发版
CGO_ENABLED=0 go test ./...
go tool mygo vet .          # 检查界面代码的常见错误
```

| 目录 | 内容 |
|---|---|
| `main.go` | 入口，只调用 `app.Run()` |
| `internal/app` | 应用和界面：`app.go`（状态、窗口、存取）、`state.go`（端口启停、导入、订阅更新）、`ui_main.go`（侧栏、顶栏）、`ui_nodes.go`（节点列表、批量）、`ui_ports.go`（端口映射页）、`ui_proxy.go`（转代理、修改、批量弹窗）、`ui_import.go`（添加节点弹窗）、`ui_settings.go`（设置）、`ui_kit.go`（色板、主题、公共控件） |
| `internal/model` | 节点、订阅、映射、设置 |
| `internal/importer` | 分享链接、base64 订阅、Clash YAML；节点指纹；订阅更新时的节点匹配 |
| `internal/ports` | 端口检查与分配 |
| `internal/store` | JSON 存储（原子写入、`.bak` 备份） |
| `internal/engine` | 映射引擎：Mihomo 出站 + 本地 SOCKS5 / HTTP / Mixed 监听 |
| `cmd/enet` | 命令行（排查节点问题用） |
| `mygo.json` | 应用名、标识、版本（`go tool mygo dev` / `build` 读取） |

编译时加 `-tags no_easytier,no_zerotier`，去掉 Mihomo 里用不到的组件，二进制可以小约 11 MB。

## 许可证

[GPL-3.0](LICENSE)。程序链接了同样以 GPL-3.0 发布的 [Mihomo](https://github.com/MetaCubeX/mihomo)，所以整个程序也以 GPL-3.0 开源。
