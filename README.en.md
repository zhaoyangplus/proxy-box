<p align="center">
  <img src="ui/mark.png" width="88" alt="Proxy Box">
</p>
<h1 align="center">Proxy Box</h1>
<p align="center"><a href="README.md">简体中文</a> · English</p>

**Choose a route for each app and website on Windows, macOS and Linux.** Keep your browser on the daily channel, send your editor through a dedicated channel, or pin a single website to a particular node. Live connections show which rule and node handled each connection.

[Download v3.0.3](https://github.com/zhaoyangplus/proxy-box/releases/tag/v3.0.3) · [Latest release](https://github.com/zhaoyangplus/proxy-box/releases/latest) · [Linux server](#linux-server) · [Quick start](#quick-start) · [FAQ](#faq) · [Report an issue](https://github.com/zhaoyangplus/proxy-box/issues)

**Release branches** · Official releases come from `main`. The `feat/stealth-app` branch maintains optional privacy features separately. The v3.0.3 downloads do not include either feature below.

- **[Proxy chaining](#proxy-chaining)** lets you combine 2–4 nodes into a route for an entire channel or for specific apps and websites.
- **[Privacy mode](design/stealth-denoising-plan.md)** keeps the legacy `stealth` build tag and ships as Proxy Box Privacy. It embeds the official mihomo executable and verifies and installs it offline. Scheduled subscription refreshes, background Geo downloads, and automatic probes are off by default. Optional proxy-only rules reject matching traffic received by the proxy rather than falling back to a direct connection. This is not a system-wide kill switch and does not hide node IPs or SNI. The standalone Privacy edition is published as a pre-release on its own channel; it is not merged into `main` and does not change update checks for the standard edition: [Download Privacy v3.0.3.1](https://github.com/zhaoyangplus/proxy-box/releases/tag/privacy-v3.0.3.1).

![Overview with two independent channels, live traffic and routing controls](docs/images/overview.png)

> Screenshots use sample data. Bring your own subscription. The release archives include the proxy core. Chinese labels below match the desktop interface.

## Desktop installation

Choose a **v3.0.3 archive** for your operating system and processor. All six archives include [mihomo v1.19.34](https://github.com/MetaCubeX/mihomo). You can verify your download against [SHA256SUMS.txt](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/SHA256SUMS.txt).

| Platform | Intel / AMD | ARM |
| --- | --- | --- |
| Windows | [x64 · zip](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-windows-amd64.zip) | [ARM64 · zip](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-windows-arm64.zip) |
| macOS | [Intel · zip](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-darwin-amd64.zip) | [Apple Silicon · zip](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-darwin-arm64.zip) |
| Linux | [x86-64 · tar.gz](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-linux-amd64.tar.gz) | [ARM64 · tar.gz](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-linux-arm64.tar.gz) |

- **Windows** — Extract the entire archive and run the matching `ProxyBox-windows-*.exe`. The desktop window uses WebView2. Standalone EXE downloads on the release page omit the core and may need to fetch it on first use.
- **macOS** — Extract `ProxyBox.app` and move it to Applications. The app is ad hoc signed and has no Apple notarization. If macOS blocks the first launch, verify the source and checksum before allowing the app in System Settings → Privacy & Security.
- **Linux** — Extract the archive, enter the extracted directory and run `./ProxyBox`. The desktop window requires WebKitGTK 4.1 and GTK 3. On Ubuntu 24.04, run `sudo apt install libwebkit2gtk-4.1-0 libgtk-3-0`. See the bundled `INSTALL.txt` for desktop shortcut instructions.

## Linux server

Use **Proxy Box Server** on a machine without a desktop. Both v3.0.3 server archives include mihomo. No compiler, GTK or WebKit is required.

[Linux x86-64 (amd64)](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-server-linux-amd64.tar.gz) · [Linux ARM64](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-server-linux-arm64.tar.gz) · [SHA256SUMS-server.txt](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/SHA256SUMS-server.txt)

**1. Extract and start on the server**

Run `uname -m`. Choose amd64 for `x86_64` or ARM64 for `aarch64`. Put the matching archive and `SHA256SUMS-server.txt` in the same directory on the server. Run the following there as an unprivileged user. For ARM64, change the first line to `arch=arm64`.

```sh
arch=amd64
pkg="ProxyBox-server-linux-${arch}"
sha256sum --check --ignore-missing SHA256SUMS-server.txt &&
  tar -xzf "$pkg.tar.gz" &&
  cd "$pkg" &&
  ./ProxyBox-server
```

Leave this terminal open. The first launch generates an administrator password. By default the server listens only on `127.0.0.1:8787`.

**2. Connect from your computer**

Open a second terminal on your computer. Replace `user@server` with your SSH username and server address. This opens a remote shell and forwards the management port without exposing port 8787 to the internet.

```sh
ssh -o ExitOnForwardFailure=yes -L 127.0.0.1:8787:127.0.0.1:8787 user@server
```

In the new SSH session, run `cat ~/.proxy-box/server-password` to read the administrator password. Keep the session open. Visit [http://127.0.0.1:8787](http://127.0.0.1:8787) in your local browser and sign in.

**3. Add a subscription and start the core**

Add and refresh your subscription in 订阅管理, then start the core in 总览. The dashboard manages traffic on the server. The SSH tunnel forwards only the management page. Closing the browser leaves the server running. Press `Ctrl+C` in the first terminal to stop it.

[Deployment and troubleshooting](docs/server.md#english) · [systemd user service](docs/server.md#systemd-用户服务) · [HTTPS and reverse proxy examples](docs/server.md#https-访问)

## Quick start

1. Open **Subscriptions (订阅管理) → Add subscription (添加订阅)**. Enter the subscription URL, refresh it and check the node count. Supported formats include Base64, plain URI lists and Clash YAML.
2. In **Overview (总览)**, start the core if needed. Run **Smart selection (智能优选)** for the daily and dedicated channels separately, or choose a node manually in **Nodes (代理节点)**.
3. Select **Rule mode (规则分流)**. Enable **System proxy (系统代理)** for browsers that follow system settings. To configure a single client, enter one of the proxy addresses below in that client.
4. Make a new connection. Open **Live connections (实时连接)** and search for the app or domain to see its route. Check the exit region under **Diagnostics (连接诊断)**.

| Local endpoint | Default address | Purpose |
| --- | --- | --- |
| Daily (日常代理) | `127.0.0.1:27890` | Browsers, system proxy and general traffic |
| Dedicated (专属通道) | `127.0.0.1:27892` | Selected apps and built-in AI domains |
| Controller | `127.0.0.1:27891` | Local core management with a random secret |
| Speed test | `127.0.0.1:27893` | Independent download tests |

## Route apps and sites

In **Routing (智能分流)**, match apps by process name or installation directory. Match websites by domain. Each rule can use the daily channel, the dedicated channel, a direct connection, a pinned node or a proxy chain.

| Goal | Rule |
| --- | --- |
| Send all editor traffic through the dedicated channel | Under 应用规则, find the editor and select 专属 |
| Pin only `api.example.com` to one node | Under 网站规则, choose 仅此域名 (exact domain) and 指定节点 (pin node) |
| Connect directly to `example.org` and its subdomains | Choose 包含所有子域名 (include subdomains) and 直连 (direct) |

**App rules take precedence over site rules**, followed by built-in rules. In the example above, the editor still uses the dedicated channel for `example.org`. Set the editor back to 默认 (default) to let the site rule apply. More specific domains win, with exact matches taking priority for the same domain. The daily port keeps priority exceptions for LAN and Proxy Box traffic.

Custom rules apply in rule mode. Test changes with a new connection. Pins identify nodes by subscription and original node name. **Disabling a subscription, renaming a pinned node or filtering it out blocks matching connections.** Choose another node or reset the rule to restore access.

## Proxy chaining

1. Start the core. In **Nodes (代理节点)**, select the daily or dedicated channel and click **New chain (新建链路)**.
2. Choose the entry and exit nodes. Use **Add relay (添加中转)** to add up to two intermediate nodes. The last hop determines the IP address the destination sees.
3. Click **Next (下一步) → Test chain (测试链路)** to check end-to-end connectivity and latency.
4. Choose **Save and use (保存并使用)** to switch the current channel to the chain. To use it only for a specific app or site, click **Save (保存)** and select **Proxy chain (链式代理)** for its rule in Routing (智能分流).

If a node goes missing, Proxy Box blocks connections that use the chain. Replace the missing node under Nodes → My chains (代理节点 → 我的链路) or restore its subscription.

## Inspect live traffic

Click the chart in Overview or press `Ctrl+7` (`⌘7` on macOS). Inspect up to 60 seconds of upload and download rates, group active traffic by app or filter by channel. Open a connection to inspect its proxy chain or create a rule for the domain.

![Live traffic chart and a list of connections with application, domain, matched rule and node](docs/images/connections.png)

Only connections handled by the core appear here. The page samples about once a second while visible, so brief connections can be missed. The current window keeps up to 300 recently closed connections in memory. Pausing refresh, leaving the page or hiding the window interrupts sampling.

## Choose a node

The daily channel favors throughput. The dedicated channel favors stability. Rankings use latency, success rate, jitter and speed tests from the last 30 minutes. Missing speed data receives a neutral score. Background selection never starts a download speed test. Flags are inferred from node names. Use Diagnostics to check the actual exit region.

![Dark mode node browser showing region filters, latency and measured download rates](docs/images/nodes.png)

<details>
<summary><strong>Settings → Smart selection (设置 → 智能选线)</strong> · Per-channel defaults and limits</summary>

| Setting | Default | Range |
| --- | --- | --- |
| Automatic selection | On | On / off |
| Latency probe interval | 3 min | 1–60 min |
| Ranking interval | 5 min | 1–60 min |
| Failure retry interval | 10 s | 5–60 s |
| Switch cooldown | 3 min | 0–30 min |
| Minimum score gain | 5 points | 0–30 points |
| Respect manual choices | On | On / off |

- Changes apply when saved. Turning off automatic selection leaves latency probes running. The core’s automatic groups can still switch between members.
- Set cooldown or minimum gain to zero to disable that limit. A confirmed failure can bypass both limits.
- By default a manually selected node stays pinned even if it fails. Return to an automatic group or run smart selection yourself to release the lock.
- The dedicated channel can optionally check the top three candidates against `api.openai.com`. This checks reachability only, with no account permission checks. It is off by default.

</details>

## FAQ

**Why is an app missing after I added a rule?**

Check rule mode and open a new connection. For clients that ignore the system proxy, configure a local proxy address in the app or enable optional TUN under 智能分流. Initial setup requires system authorization. Windows uses a system service and macOS uses a LaunchDaemon. Linux tries to grant network capabilities to the core first, with a systemd service as a fallback.

**How do I resolve a port conflict or limit speed test traffic?**

Choose four distinct available ports in 设置 → 端口分配. Applying changes restarts a running core and interrupts connections and tests. Update manually configured clients as well. The per-node download cap defaults to 10 MB. Choose 5, 10 or 25 MB, or remove the cap. Uncapped tests still sample for about six seconds and can consume substantial bandwidth in batches.

**What changes when I upgrade?**

v3.0.3 keeps saved launch paths and moves per-app route choices to 智能分流. The previous automatic selection preference carries over to the dedicated channel. If subscriptions appear without nodes after upgrading an older macOS or Linux installation, refresh them. Reinstall the TUN service if it still points to the previous core directory.

**Where can I see my subscription URL?**

Subscription cards show only the protocol, host and port. Leave the URL blank when editing to keep the existing link. To encrypt local subscriptions and cached nodes, enable Subscription protection (订阅管理 → 订阅保护). With protection enabled, copying the full link to the system clipboard requires your password each time.

**Where is my data stored?**

Configuration and backups default to `~/.proxy-box`. Set `PROXYBOX_HOME` to use a specific configuration directory. Remove subscription URLs, secrets and personal paths before sharing logs.

For advanced core settings, stop the core and edit `core.json` in the configuration directory. With TUN enabled, `"dnsMode": "redir-host"` returns real IP addresses. The default is `fake-ip`. Set `"storeSelected": false` to keep mihomo from saving group selections across restarts. The default is `true`. The changes apply when you start the core again. [DNS configuration](https://wiki.metacubex.one/en/config/dns/) · [Cache configuration](https://wiki.metacubex.one/en/config/general/#cache)

| Platform | Core and geodata directory |
| --- | --- |
| Windows | `%LOCALAPPDATA%\ProxyBox\core` |
| macOS | `~/Library/Application Support/ProxyBox/core` |
| Linux | `${XDG_DATA_HOME:-~/.local/share}/proxy-box/core` |

## Code map

| Area | Entry points |
| --- | --- |
| CLI, desktop and server startup | [main.go](main.go) → [internal/app/run.go](internal/app/run.go) |
| HTTP API, events and access control | [Routes](internal/app/http.go), [events](internal/app/events.go), [sessions and request checks](internal/web/) |
| Core lifecycle, configuration and routing | [Runtime](internal/app/runtime.go), [configuration store](internal/configstore/), [mihomo configuration](internal/core/) |
| Pages and shared components | [Page entry point](ui/index.html), [features](ui/features/), [shared assets](ui/shared/) |

Go tests live beside the code they exercise. Each UI feature keeps its page, logic and styles together, with tests in [uitest](uitest/). When adding UI assets, check the [load order](ui/index.html) and [embedded files](ui/embed.go).

## Build from source

Use the Go version in [go.mod](go.mod) and Node.js 22 or newer. Packaging scripts read [VERSION](VERSION). The [release workflow](.github/workflows/release.yml) fetches and verifies the core separately.

| Platform | Run from the repository root |
| --- | --- |
| Windows | `.\build.ps1` builds both amd64 and arm64 |
| macOS | Run `sh scripts/build-macos.sh` on a Mac with Xcode Command Line Tools |
| Linux | Run `sh scripts/build-linux.sh amd64` or `sh scripts/build-linux.sh arm64` on the matching architecture |

Linux desktop builds need `libwebkit2gtk-4.1-dev`, `libgtk-3-dev`, `libgdk-pixbuf-2.0-dev`, `libdbus-1-dev` and `pkg-config`. For a browser-only build, run `CGO_ENABLED=0 go build -tags webonly -o ProxyBox .` and launch with `./ProxyBox --web`.

Run the checks before submitting a change.

```sh
go test ./...
go vet ./...
node --test uitest/*.test.js
```

## Credits and links

- [mihomo](https://github.com/MetaCubeX/mihomo) provides the proxy core. See the [third-party notice](assets/MIHOMO_NOTICE.txt).
- Region flags come from [flag-icons](https://github.com/lipis/flag-icons) under the [MIT license](ui/flags/LICENSE.txt).
- Community · [LINUX DO](https://linux.do)
