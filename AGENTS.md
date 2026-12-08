# AGENTS.md

ENet Tools turns proxy nodes (anytls, vless, hysteria2 …) into local SOCKS5 / HTTP / mixed ports for fingerprint browsers such as AdsPower, which only take those. Go, MyGo native UI, Mihomo's outbound layer.

## Never

- **No VPN function.** No TUN, no system proxy, no admin rights. Non-test code must not link a TUN implementation: `go list -deps ./... | grep -E 'sing_tun|sing-tun|listener/tun|/tun$'` lists only `wireguard-go/tun`: in Mihomo's fork it holds just the `Device` interface and its event constants, no code that creates a TUN; Mihomo's WireGuard outbound implements that interface with an in-memory network stack. Test checks both on every push and pull request, for amd64 and arm64: that list, and that the package imports only `errors` and `os`. A plain `grep tun` also matches `tunnel`, `kcptun` and `stun`, which are not TUN.
- **A port never moves on its own.** A browser profile holds it: a refresh that loses a node, or a port taken at start, marks the mapping; only the user changes its port.
- **No port beyond this computer without a user name and password.** The engine refuses it; keep it so. SOCKS5's UDP packets carry neither: a port's UDP relay takes them only from an address with an association open, asked for over TCP, past the password.
- **No name resolved on this computer.** A destination goes to the node as the browser gave it. Mihomo's UDP takes addresses alone and would ask this computer's DNS: a host name in a UDP packet is resolved through the node instead (`internal/engine/names.go`).
- **No data file written but through `internal/store`**, which writes atomically and keeps a `.bak`. The log is no data file: `internal/logs` appends to it, in the system's directory for logs, not the data directory.
- **No secret in the log.** Name the node, the port or the subscription; never record a node's config, a port's password or a subscription's address. An error that may quote an address goes through `logs.WithoutURL`.

## MyGo

Follow the `mygo-maintenance` skill in `.agents/skills/` (`go tool mygo install-skills` installs it; run it again after upgrading MyGo). Check an API against the pinned MyGo source before using it: v1.0's signals differ from v0.11's immediate mode.

## UDP

A SOCKS5 or mixed port relays UDP when its mapping says so (`Mapping.UDP`, off unless the user turns it on), on the port's own number. Otherwise, and when its node carries no UDP, it answers UDP ASSOCIATE with "command not supported", so a fingerprint browser knows. Mihomo's listeners answer yes to every one and name a relay that may not be there, which is why the engine answers SOCKS5 itself (`internal/engine/socks.go`).

A node's UDP is tried with the speed test: a STUN request through the node (`UDPExit`), which also says where its UDP comes out. The result only advises: the user may turn UDP on for any node.

## Upgrades

Dependabot opens a pull request for each new version of MyGo and of Mihomo, checking every day (`.github/dependabot.yml`), and merges nothing. The rest is upgraded by hand, and `metacubex/sing` only as Mihomo asks. Before merging one, on its branch:

- **MyGo:** run `go tool mygo install-skills` and commit what it changes, and compare the frames `ENET_FRAMES` saves with those of `main`, since a beta may move the layout and no test sees it.
- **Mihomo:** read its release notes for a part we never use, which a build tag may drop (see Build): no test sees the size of the binary. Test checks that it still links no TUN.

## Reference app

Lay out, build, test and release as [egoist/mygo-music](https://github.com/egoist/mygo-music) does, and borrow its UI patterns: `main.go` calls `app.Run()`; `internal/app` holds `app.go`, one `ui_*.go` per screen and `ui_kit.go` (palette, themes, shared controls); logic without a view lives in `internal/<domain>`. When unsure how to do something, read how it does it, outside this repository.

It is **AGPL-3.0**: never copy its code, docs or assets here.

Where we differ, on purpose: `mygo.json` instead of `mygo.config.ts` (no JavaScript runtime); atomic data files; solid text colors at 4.5:1 or more; search in the top bar, per page; a log of our own, in a file and on a page, where it prints to standard error.

## Log

`internal/logs` works as Mihomo's log does: the levels `debug`, `info`, `warning`, `error` and `silent`, one of them the least recorded (the user's choice, Mihomo's `log-level`), and lines in the form Mihomo prints. Record with `logs.Infof` and its siblings, never `log.Printf` or `fmt.Print`: a packaged app's standard error goes nowhere.

- A connection is recorded as Mihomo's tunnel records its own: made at info, a dial that fails as a warning. What Mihomo itself says is passed on at its level.
- UDP is recorded as connections are: each of a client's sockets as it first sends, at info, and a node that will not take it as a warning. One that ends with nothing come back is recorded too.
- A connection that ends with nothing come back is recorded too, which Mihomo's tunnel does not do: with most protocols it is the only sign of a destination the node could not reach. A warning when the node's side ended it, info when the client gave up, nothing for a connection the client sent nothing on (browsers open those ahead of need).
- What the app does to a port or a subscription is info; what the user must fix is a warning or an error; what comes by the hundred (speed tests) is debug.
- Something that repeats while nothing changes (a port that will not open, tried on every change) is recorded once.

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

`go tool mygo dev` runs the app. Build it with the tags `no_easytier,no_zerotier`, which drop Mihomo parts we never use (about 11 MB). `mygo build` has no flag for tags but takes those of `GOFLAGS` (`go version -m` on the binary shows them):

```bash
GOFLAGS=-tags=no_easytier,no_zerotier go tool mygo build -platform darwin/arm64,windows/amd64,linux/amd64
```

On macOS, `makensis` (the Windows installer) aborts with `std::bad_alloc` when `LANG` is unset: set `LANG=en_US.UTF-8`.

## Release

Set the version in `mygo.json`, give it a dated section in `CHANGELOG.md`, commit, and push the tag `v<version>`. `.github/workflows/release.yml` checks the tag against `mygo.json`, drafts the release with that section as its notes, and runs `mygo build -upload` for macOS, Windows and Linux, amd64 and arm64: the installers, plus the signed update archives, deltas from earlier versions and the `update-<platform>.json` manifests. It then writes `SHA256SUMS` again from every file (the three builds run at once and may lose each other's lines) and publishes the release once every platform is there; a version with a `-` is a prerelease. Re-run the failed jobs if one breaks.

Installed apps update from the manifests of the latest release (`internal/app/updates.go`, MyGo's updater plugin). The archives are signed with the key in the repository secret `MYGO_UPDATER_PRIVATE_KEY`, whose public half is `updates.publicKey` in `mygo.json`. Never change that key: installed apps accept updates signed with it alone, so a new one strands them. The maintainer keeps the key file, with a copy in a password manager; it never goes in the repository or the log.

Nothing is signed with a paid certificate: the macOS app is signed ad hoc, so Gatekeeper and SmartScreen warn on first open, as the release notes say.
