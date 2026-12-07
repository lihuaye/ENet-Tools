# AGENTS.md

ENet Tools turns proxy nodes (anytls, vless, hysteria2 …) into local SOCKS5 / HTTP / mixed ports for fingerprint browsers such as AdsPower, which only take those. Go, MyGo native UI, Mihomo's outbound layer.

## Never

- **No VPN function.** No TUN, no system proxy, no admin rights. Non-test code must not link a TUN implementation: `go list -deps ./... | grep -E 'sing_tun|sing-tun|listener/tun|/tun$'` lists only `wireguard-go/tun`: in Mihomo's fork it holds just the `Device` interface and its event constants, no code that creates a TUN; Mihomo's WireGuard outbound implements that interface with an in-memory network stack. A plain `grep tun` also matches `tunnel`, `kcptun` and `stun`, which are not TUN.
- **A port never moves on its own.** A browser profile holds it: a refresh that loses a node, or a port taken at start, marks the mapping; only the user changes its port.
- **No port beyond this computer without a user name and password.** The engine refuses it; keep it so.
- **No data file written but through `internal/store`**, which writes atomically and keeps a `.bak`.

## MyGo

Follow the `mygo-maintenance` skill in `.agents/skills/` (`go tool mygo install-skills` installs it; run it again after upgrading MyGo). Check an API against the pinned MyGo source before using it: v1.0's signals differ from v0.11's immediate mode.

## Reference app

Lay out, build, test and release as [egoist/mygo-music](https://github.com/egoist/mygo-music) does, and borrow its UI patterns: `main.go` calls `app.Run()`; `internal/app` holds `app.go`, one `ui_*.go` per screen and `ui_kit.go` (palette, themes, shared controls); logic without a view lives in `internal/<domain>`. When unsure how to do something, read how it does it, outside this repository.

It is **AGPL-3.0**: never copy its code, docs or assets here.

Where we differ, on purpose: `cmd/enet` (a CLI for troubleshooting nodes); `mygo.json` instead of `mygo.config.ts` (no JavaScript runtime); atomic data files; solid text colors at 4.5:1 or more; search in the top bar, per page.

## Tests

Only write a test for behaviour that can actually break. If the code could change without the test noticing, or the test would fail on a harmless rewording, don't write it.

**Write tests for:**

- What input does: clicks, keys and drags, and the state they lead to.
- Logic without a view: parsing links and subscriptions, fingerprints, matching nodes on refresh, port checks, atomic writes.
- The engine end to end on loopback: Mihomo's servers started in the test, no internet.
- A regression you just fixed. Say in the test's comment what went wrong.

**Don't write tests that:**

- Check that labels show, default settings, or the order of rows in a form.
- Test MyGo or Mihomo themselves.
- Need the internet or depend on the wall clock.

**How:**

- Build views with `ui.NewTester`, find elements by their accessibility label, act on them, and check the app's state.
- Swap what the app calls outside itself (clipboard, dialogs, the engine) through package variables, restored with `defer`.
- When a test guards a subtle bug, break the code once and watch the test fail before trusting it.
- Look at visuals instead of asserting on them: with `ENET_FRAMES=<dir>` set, view tests save PNGs there, and skip without it.
- Start each test with a one-sentence comment saying the behaviour it checks.
- Run a new UI test with `-count=5`. Fix or delete a flaky test; don't retry it.

## Before committing

```bash
go vet ./... && go tool mygo vet . && CGO_ENABLED=0 go test ./...
```

## Build

`go tool mygo dev` runs the app. `go build -tags no_easytier,no_zerotier ./cmd/enet` builds the CLI; the tags drop Mihomo parts we never use (about 11 MB). `mygo build` has no flag for tags: pass them through `GOFLAGS` when packaging, not verified yet.
