<p align="center">
  <img src="ui/mark.png" width="88" alt="Proxy Box">
</p>
<h1 align="center">Proxy Box Gio Preview</h1>
<p align="center"><a href="README.md">简体中文</a> · English</p>

**Choose a network route for each app or website.** Use the daily channel for a browser, the dedicated channel for developer tools, or pin one site to a specific node. Preview which rule should win and check live connections to see the route actually used.

[Download the preview](https://github.com/zhaoyangplus/proxy-box/releases/tag/gio-v3.0.5-preview.1) · [Quick start](#quick-start) · [Release notes](docs/gio-release.md) · [Report an issue](https://github.com/zhaoyangplus/proxy-box/issues)

**v3.0.5-gio.1** is a GitHub prerelease from [`go-gio-re`](https://github.com/zhaoyangplus/proxy-box/tree/go-gio-re), tagged `gio-v3.0.5-preview.1`. Go and Gio draw the desktop window. The Go backend, mihomo core and browser interface remain available. Preview updates are manual. This release leaves `main` and the stable release channel unchanged. To roll back, use [stable v3.0.5](https://github.com/zhaoyangplus/proxy-box/releases/tag/v3.0.5).

![Native Gio overview with both channels, traffic chart and routing controls](docs/images/gio-overview.png)

Screenshots use demo data. [View the native node list](docs/images/gio-nodes.png)

## Downloads and verification

Choose one archive for your operating system and processor. All six contain [mihomo v1.19.34](https://github.com/MetaCubeX/mihomo/releases/tag/v1.19.34) and its [third-party notice](assets/MIHOMO_NOTICE.txt). Extract the entire archive and supply your own subscription.

| Platform | x86-64 / amd64 | ARM64 / aarch64 |
| --- | --- | --- |
| Windows | [Intel / AMD · ZIP](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/ProxyBox-Gio-windows-amd64.zip) | [Windows on ARM · ZIP](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/ProxyBox-Gio-windows-arm64.zip) |
| macOS | [Intel · ZIP](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/ProxyBox-Gio-darwin-amd64.zip) | [Apple Silicon · ZIP](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/ProxyBox-Gio-darwin-arm64.zip) |
| Linux | [x86-64 · tar.gz](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/ProxyBox-Gio-linux-amd64.tar.gz) | [ARM64 · tar.gz](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/ProxyBox-Gio-linux-arm64.tar.gz) |

Download [SHA256SUMS.txt](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/SHA256SUMS.txt) from the same release. Before extracting, compare your file's SHA-256 with its entry in the list. Substitute your archive name in the command for your platform.

| System | Run in your download directory |
| --- | --- |
| Windows PowerShell | `Get-FileHash .\ProxyBox-Gio-windows-amd64.zip -Algorithm SHA256` |
| macOS | `shasum -a 256 ProxyBox-Gio-darwin-arm64.zip` |
| Linux | `sha256sum ProxyBox-Gio-linux-amd64.tar.gz` |

## First run

**Quit the stable version completely and unpack the preview in a separate folder.** On Windows, also check the system tray. Both versions share `~/.proxy-box` for settings, subscriptions and backups by default, as well as the user's core directory. Back up both directories. Avoid overwriting the stable program or running the two builds at once. A second launch can activate the existing instance.

For a first trial, set `PROXYBOX_HOME` in a fresh terminal to use separate settings and backups. **The core directory, cached nodes, system proxy, TUN service and managed applications can still be shared or affected.** Start by configuring one client to use a loopback port and leave the system proxy and TUN off. Use a separate virtual machine if you need full isolation.

| System | Normal launch | Trial with separate settings |
| --- | --- | --- |
| Windows | Run `ProxyBox-windows-amd64.exe` or `ProxyBox-windows-arm64.exe`. The x64 archive also includes the same program as `ProxyBox.exe`. | In a new PowerShell window, set `$env:PROXYBOX_HOME = Join-Path $HOME ".proxy-box-gio-test"` and then run `.\ProxyBox-windows-amd64.exe` or `.\ProxyBox-windows-arm64.exe`. |
| macOS | Open `ProxyBox.app`. If you move it to Applications, keep the stable app separate. | `PROXYBOX_HOME="$HOME/.proxy-box-gio-test" ./ProxyBox.app/Contents/MacOS/ProxyBox` |
| Linux | Enter `ProxyBox-Gio-linux-amd64` or `ProxyBox-Gio-linux-arm64` and run `./ProxyBox`. | From that directory, run `PROXYBOX_HOME="$HOME/.proxy-box-gio-test" ./ProxyBox`. |

The shared core and node cache are in `%LOCALAPPDATA%\ProxyBox\core` on Windows, `~/Library/Application Support/ProxyBox/core` on macOS and `${XDG_DATA_HOME:-~/.local/share}/proxy-box/core` on Linux.

To roll back, quit the preview and launch the stable build from its original location. If you used the same configuration directory, changes made in the preview also affect the stable build.

### Desktop requirements

- **Windows** runs without WebView2 and requires a working graphics driver. With minimize to tray enabled in 设置 → 常用, the hidden window releases drawing resources after about 30 seconds. Open forms and pending operations delay this step. The core and automatic selection continue running. Double-click the tray icon to reopen the last page. Temporary filters and connection samples are cleared after unloading. Use the tray menu to quit.
- **macOS** uses Metal. The bundle specifies macOS 12 as its minimum version. It has an ad hoc signature and has not been notarized by Apple. If macOS blocks the first launch, verify the source and checksum before reviewing the prompt under System Settings → Privacy & Security.
- **Linux** needs an X11 or Wayland session and a working EGL/OpenGL ES or Vulkan driver. The Gio build runs without GTK or WebKitGTK. See `INSTALL.txt` for desktop shortcut instructions.
- **macOS and Linux** have no tray in this preview. Closing the main window exits the app. Enter full paths manually when adding an executable or importing a core.

The native interface is in Chinese. It embeds **Proxy Box Sans**, a renamed subset of [Noto Sans SC](https://github.com/google/fonts/tree/main/ofl/notosanssc) under the [SIL Open Font License 1.1](internal/nativeui/fonts/OFL.txt). Each archive includes `FONT-OFL.txt`. Additional scripts and uncommon characters use system fonts. If node names show missing glyphs, install the relevant fonts and restart the app. To install the runtime libraries and fonts on Ubuntu 24.04, run the following command.

```sh
sudo apt-get install libegl1 libgles2 libwayland-client0 libwayland-cursor0 libwayland-egl1 \
  libx11-6 libx11-xcb1 libxcursor1 libxfixes3 libxkbcommon0 libxkbcommon-x11-0 fonts-noto-cjk
```

If a virtual machine, remote desktop or older graphics driver cannot initialize the native window, exit the program and relaunch with `--web`. The Linux download still needs its linked runtime libraries.

## Quick start

1. Select 订阅管理 → 添加订阅 to add a subscription, then update it. Clash YAML, Base64 and plain URI lists are supported. Unlock protected subscriptions first.
2. Start the core in 总览. Use 智能优选 to choose nodes for 日常代理 (daily) and 专属通道 (dedicated), or select them manually in 代理节点.
3. Choose 规则分流 for rule-based routing. Enable 系统代理 to use the system proxy, or point a single client to a listener below.
4. Open a new connection and inspect its process, destination, rule and chain in 实时连接. In 连接诊断, choose a channel and click 开始诊断 to run connectivity checks.

| Listener | Default address | Purpose |
| --- | --- | --- |
| Daily | `127.0.0.1:27890` | Browsers, system proxy and general traffic |
| Dedicated | `127.0.0.1:27892` | Selected apps and built-in AI domains |
| Controller | `127.0.0.1:27891` | Local core management with a random secret |
| Speed test | `127.0.0.1:27893` | Isolated download tests |

Check the actual ports in 总览 and 设置 → 端口. Applying new ports restarts a running core and interrupts connections and speed tests. Update any clients configured by hand.

### Routes and troubleshooting

- **Set a route** in 智能分流 by process name, installation directory or domain. Choose daily, dedicated, direct, a specific node or a chain. In rule mode the daily listener checks local network and self-traffic rules first. Custom app rules take priority over site rules, followed by built-in rules. More specific domains win, with exact matches ahead of suffix matches for the same domain. The dedicated listener stays on its own channel in global and direct modes.
- **Preview a TCP route** in 模拟分流. Enter a domain, IP or HTTP(S) URL and optionally the full executable path. The preview does not contact the target. Some results require the geographic database, DNS results or more precise process information.
- **Create a chain** in 代理节点 → 代理链 → 新建链路. Select two to four different nodes, then test and save. Using a chain pauses automatic selection for that channel. A missing pinned node or hop blocks traffic assigned to it.
- **Tune automatic selection** for each channel in 设置 → 智能选线. Adjust probe intervals, retries, cooldown, minimum score improvement and protection of manual choices. 总览 → 切换历史 retains the last 100 automatic switch or failure records. Batch speed tests consume data. The default limit per node is 10 MB, configurable in 设置 → 常用.
- **Review sampled connections** in 实时连接. 默认规则 groups `MATCH` and `FINAL` connections. 命中统计 groups hits by rule and channel. The views share the last 1,000 samples in this window. The ended list holds up to 300 entries. Sampling runs while you view live connections and can miss short sessions.
- **Read diagnostic results** in 连接诊断. You can inspect saved settings while the core is stopped. TUN and DNS values describe configuration. The exit IP returned by Cloudflare applies to that probe, and another service may follow different rules. If an app ignores the system proxy, check its proxy settings or authorize and enable TUN under 智能分流 → TUN 设置.
- **Protect subscriptions** and cached nodes in 订阅管理 with a password of at least ten characters. Quitting completely locks the data. A forgotten password cannot be recovered.

## Native and browser interfaces

The Gio window calls the application directly in process. Clicking 打开网页版 starts a local browser interface on demand. Both interfaces share the same core and settings. Each keeps its own temporary filters and connection samples. Gio uses a virtualized node list. The browser interface retains card views, region filters and appearance settings. Memory use varies with node and connection counts, fonts and drivers. There is no guaranteed reduction.

| Mode | Example from the extracted Linux directory | Behavior |
| --- | --- | --- |
| Native desktop | `./ProxyBox` | Opens the Gio window by default |
| Browser only | `./ProxyBox --web` | Opens the default browser. Press `Ctrl+C` in the launch terminal to stop the app. |
| Server | `./ProxyBox --server` | Listens on `127.0.0.1:8787` by default. Creates `~/.proxy-box/server-password` on first use and leaves the desktop system proxy alone. |

Use the packaged EXE on Windows or `./ProxyBox.app/Contents/MacOS/ProxyBox` on macOS. Choose either `--web` or `--server`. This preview ships only desktop archives. For a headless host without desktop libraries, use the `webonly` build below. See the [server guide](docs/server.md#english) for passwords, SSH forwarding and HTTPS.

## Build and test

Use the Go version in [go.mod](go.mod) and Node.js 22 or newer. Check out `go-gio-re` and run commands from the repository root. [Gio pages](internal/nativeui/) and the [browser interface](ui/) share the [application handlers](internal/app/http.go). Use `-tags gio` for the native desktop, or set `PROXYBOX_GIO=1` for the packaging scripts.

| Platform | Environment | Packaging |
| --- | --- | --- |
| Windows | `CGO_ENABLED=0` | Set `$env:PROXYBOX_GIO="1"` in PowerShell and run `.\build.ps1`. |
| macOS | Xcode Command Line Tools, cgo enabled | `PROXYBOX_GIO=1 sh scripts/build-macos.sh` |
| Linux | cgo enabled on the target architecture | `PROXYBOX_GIO=1 sh scripts/build-linux.sh amd64` or replace `amd64` with `arm64`. |

Install the Ubuntu 24.04 build dependencies as follows.

```sh
sudo apt-get install build-essential pkg-config libwayland-dev libx11-dev libx11-xcb-dev \
  libxkbcommon-dev libxkbcommon-x11-dev libxcursor-dev libxfixes-dev \
  libegl-dev libgles-dev libvulkan-dev libffi-dev fonts-noto-cjk
```

To include the core, follow the [preview workflow](.github/workflows/gio-preview.yml) to fetch and verify it before packaging. For example, run `go run ./scripts/fetch-mihomo.go linux amd64 dist/mihomo-linux-amd64` for Linux x86-64.

```sh
go build -tags gio -o ProxyBox .
go test -tags gio ./...
go vet -tags gio ./...
node --test uitest/*.test.js
```

On Linux, run `CGO_ENABLED=0 go test ./...` for the fallback and `CGO_ENABLED=0 go build -tags webonly -o ProxyBox-web .` for the browser and server entry points. For live core regression tests, set `PROXYBOX_SELECTION_BINARY` and `PROXYBOX_CHAIN_BINARY` to the absolute path of a trusted local mihomo executable. Then run `go test -tags gio ./internal/app -run '^TestLive(Selection|RoutePreview)$' -count=1 -v`.

## Feedback and credits

When [reporting an issue](https://github.com/zhaoyangplus/proxy-box/issues), include the OS, CPU architecture, graphics environment and steps to reproduce it. For memory comparisons, specify the page, node count, whether a browser was open and whether you counted mihomo. Redact subscription URLs, keys, IP addresses and personal paths.

Thanks to [Gio](https://gioui.org/), [mihomo](https://github.com/MetaCubeX/mihomo) and [flag-icons](https://github.com/lipis/flag-icons). The browser's flag icons use the [MIT license](ui/flags/LICENSE.txt). Community · [LINUX DO](https://linux.do)
