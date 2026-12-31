<p align="center">
  <img src="ui/mark.png" width="88" alt="Proxy Box">
</p>
<h1 align="center">Proxy Box Gio 预览版</h1>
<p align="center">简体中文 · <a href="README.en.md">English</a></p>

**为应用和网站选择不同的网络出口。** 浏览器可以用日常代理，开发工具走专属通道。通过模拟分流预估命中规则，再在实时连接里核对实际出口。

[下载预览版](https://github.com/zhaoyangplus/proxy-box/releases/tag/gio-v3.0.5-preview.1) · [快速开始](#快速开始) · [预览说明](docs/gio-release.md) · [反馈问题](https://github.com/zhaoyangplus/proxy-box/issues)

**v3.0.5-gio.1** 是 [`go-gio-re` 分支](https://github.com/zhaoyangplus/proxy-box/tree/go-gio-re)的 GitHub 预发布版本，标签为 `gio-v3.0.5-preview.1`。桌面窗口由 Go 和 Gio 绘制，保留原有 Go 后端、mihomo 内核和浏览器界面。预览版需手动更新，`main` 分支和稳定版发布流程保持独立。需要回退时请使用[稳定版 v3.0.5](https://github.com/zhaoyangplus/proxy-box/releases/tag/v3.0.5)。

![Gio 原生总览，含双通道、流量曲线和路由控制](docs/images/gio-overview.png)

截图使用模拟数据。[查看原生节点列表](docs/images/gio-nodes.png)

## 下载与校验

按系统与 CPU 架构选择一个压缩包。六个包均包含 [mihomo v1.19.34](https://github.com/MetaCubeX/mihomo/releases/tag/v1.19.34) 和[第三方声明](assets/MIHOMO_NOTICE.txt)。请完整解压，节点和订阅需要自行准备。

| 系统 | x86-64 / amd64 | ARM64 / aarch64 |
| --- | --- | --- |
| Windows | [Intel / AMD · ZIP](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/ProxyBox-Gio-windows-amd64.zip) | [Windows on ARM · ZIP](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/ProxyBox-Gio-windows-arm64.zip) |
| macOS | [Intel · ZIP](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/ProxyBox-Gio-darwin-amd64.zip) | [Apple Silicon · ZIP](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/ProxyBox-Gio-darwin-arm64.zip) |
| Linux | [x86-64 · tar.gz](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/ProxyBox-Gio-linux-amd64.tar.gz) | [ARM64 · tar.gz](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/ProxyBox-Gio-linux-arm64.tar.gz) |

下载同一发布页的 [SHA256SUMS.txt](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/SHA256SUMS.txt)，在解压前核对所选文件的 SHA-256。以下命令以各平台的一种架构为例。

| 系统 | 在下载目录执行，并与清单中的同名文件核对 |
| --- | --- |
| Windows PowerShell | `Get-FileHash .\ProxyBox-Gio-windows-amd64.zip -Algorithm SHA256` |
| macOS | `shasum -a 256 ProxyBox-Gio-darwin-arm64.zip` |
| Linux | `sha256sum ProxyBox-Gio-linux-amd64.tar.gz` |

## 首次试用

**先完整退出稳定版，并把预览版解压到单独目录。** Windows 用户请确认托盘中也已退出。两版默认共用 `~/.proxy-box` 的设置、订阅和备份，以及同一用户的内核目录。建议先备份这两个目录。请勿同时运行两个版本，或直接覆盖稳定版程序。默认的单实例机制可能会唤起已经运行的程序。

首次试用可在新终端中用 `PROXYBOX_HOME` 指向独立配置目录。**它只改变配置和备份位置**，内核、节点缓存、系统代理、TUN 服务和托管应用仍可能共用或受到影响。测试时可先让单个客户端手动连接本机代理端口，暂不开启系统代理和 TUN。需要完全隔离时请使用单独的虚拟机。

| 系统 | 正常启动 | 单独配置试用，在解压目录执行 |
| --- | --- | --- |
| Windows | 运行 `ProxyBox-windows-amd64.exe` 或 `ProxyBox-windows-arm64.exe`。x64 包另含同一程序的 `ProxyBox.exe` | 在新 PowerShell 窗口将 `$env:PROXYBOX_HOME = Join-Path $HOME ".proxy-box-gio-test"` 设好，再运行对应的 `.\ProxyBox-windows-amd64.exe` 或 `.\ProxyBox-windows-arm64.exe` |
| macOS | 打开 `ProxyBox.app`。如需移入「应用程序」，请避免覆盖同名稳定版 | `PROXYBOX_HOME="$HOME/.proxy-box-gio-test" ./ProxyBox.app/Contents/MacOS/ProxyBox` |
| Linux | 进入 `ProxyBox-Gio-linux-amd64` 或 `ProxyBox-Gio-linux-arm64`，运行 `./ProxyBox` | 进入解压后的程序目录，再运行 `PROXYBOX_HOME="$HOME/.proxy-box-gio-test" ./ProxyBox` |

内核和节点缓存所在目录为 Windows 的 `%LOCALAPPDATA%\ProxyBox\core`、macOS 的 `~/Library/Application Support/ProxyBox/core` 或 Linux 的 `${XDG_DATA_HOME:-~/.local/share}/proxy-box/core`。

回退时先完整退出预览版，再从原目录启动稳定版。若两版共用配置，预览期间保存的设置也会影响稳定版。

### 桌面与图形环境

- **Windows** 免装 WebView2，需可用的图形驱动。开启「设置 → 常用 → 关闭时最小化到托盘」后，窗口隐藏约 30 秒会释放绘制资源，正在编辑或等待操作完成时会延后。后台代理和选线继续运行。双击托盘图标可重建上次的页面，临时筛选和窗口内连接样本会清空。彻底退出请使用托盘菜单。
- **macOS** 使用 Metal，应用包声明最低系统版本为 macOS 12。应用采用临时签名，未经 Apple 公证。首次启动受阻时，请核实来源和校验值后再到「系统设置 → 隐私与安全性」检查系统提示。
- **Linux** 需要 X11 或 Wayland，以及可用的 EGL/OpenGL ES 或 Vulkan 图形驱动。Gio 桌面不依赖 GTK 或 WebKitGTK。解压目录中的 `INSTALL.txt` 包含启动及桌面快捷方式说明。
- **macOS 和 Linux** 本次预览暂不提供托盘，关闭主窗口会退出程序。指定程序或导入内核时，请手动输入完整文件路径。

原生界面内置 **Proxy Box Sans** 字体，由 [Noto Sans SC](https://github.com/google/fonts/tree/main/ofl/notosanssc) 子集化并改名，遵循 [SIL OFL 1.1](internal/nativeui/fonts/OFL.txt)。各压缩包均附 `FONT-OFL.txt`。生僻字和其他文字仍会使用系统字体。若节点名显示为方框，请安装对应语言字体后重启程序。Ubuntu 24.04 缺少图形运行库或中文字体时可执行以下命令。

```sh
sudo apt-get install libegl1 libgles2 libwayland-client0 libwayland-cursor0 libwayland-egl1 \
  libx11-6 libx11-xcb1 libxcursor1 libxfixes3 libxkbcommon0 libxkbcommon-x11-0 fonts-noto-cjk
```

如果虚拟机、远程桌面或旧驱动无法创建图形窗口，可退出程序后用 `--web` 启动。Linux 仍需满足下载包的动态库依赖。

## 快速开始

1. 打开「订阅管理 → 添加订阅」，填写订阅地址并更新。支持 Clash YAML、Base64 和明文 URI。已启用订阅保护的用户需先解锁。
2. 在「总览」启动内核，为日常代理和专属通道分别选择「智能优选」，也可到「代理节点」手动选点。
3. 选择「规则分流」。需要浏览器跟随时开启系统代理，也可只在某个客户端填写下表中的地址。
4. 发起一次新连接，从「实时连接」查看应用、域名、命中规则和代理链。要检查本机状态和外部服务，在「连接诊断」选择通道，再点击「开始诊断」。

| 入口 | 默认地址 | 用途 |
| --- | --- | --- |
| 日常代理 | `127.0.0.1:27890` | 系统代理、浏览器和常规流量 |
| 专属通道 | `127.0.0.1:27892` | 指定应用和内置 AI 域名 |
| 控制接口 | `127.0.0.1:27891` | 本机内核管理，使用随机密钥 |
| 测速端口 | `127.0.0.1:27893` | 独立测试节点下载速度 |

以总览和「设置 → 端口」显示的实际端口为准。修改端口会重启运行中的内核并中断连接和测速，手动配置的客户端需要同步更新。

### 分流、选线和排查

- 在 **智能分流** 中按进程名、安装目录或域名指定日常代理、专属通道、直连、节点或链路。规则模式下，日常入口先处理局域网和程序自身规则，随后应用规则优先于网站规则，再匹配内置规则。网站之间更具体的域名优先，同一域名精确匹配优先。全局和全部直连模式下，专属入口仍使用专属通道。
- 在 **模拟分流** 中输入域名、IP 或 HTTP(S) 网址，可补充完整进程路径检查目录规则。模拟按 TCP 规则顺序推演，不访问目标。涉及地理库、DNS 或缺少路径信息时，结果可能需要进一步确认。
- 创建 **代理链** 时，从「代理节点 → 代理链 → 新建链路」选择 2～4 个不同节点，测试后保存。使用链路时暂停通道自动优选。固定节点或链路某一跳缺失时，相关连接会被阻止。
- 在 **设置 → 智能选线** 分通道设置自动优选、检测与重试间隔、冷却、最低评分提升和手动选择保护。总览的「切换历史」记录最近 100 次后台切换或失败情况。批量测速会消耗流量，在「设置 → 常用」可修改默认的单节点 10 MB 上限。
- 在 **实时连接** 中，「默认规则」汇总 `MATCH` 和 `FINAL` 连接，「命中统计」按规则与通道汇总。两个视图共用当前窗口最近 1000 条连接样本，已结束列表最多保留 300 条。仅在查看实时连接时采样，极短连接可能漏采。
- **连接诊断** 在停机时也能显示已保存的配置。TUN / DNS 一栏显示配置，网络实测另行发起。Cloudflare 返回的出口只代表该探测请求，其他服务可能走不同规则。若应用忽略系统代理，请检查客户端代理设置，必要时再到「智能分流 → TUN 设置」授权并启用。
- 在 **订阅管理** 中可设置至少 10 个字符的密码保护订阅及本地节点缓存。完全退出后自动锁定，忘记密码无法恢复加密内容。

## 原生窗口和浏览器

Gio 窗口直接调用进程内的应用接口。点击右上角「打开网页版」才会为浏览器启动本机管理页面。两者共用同一内核及配置，临时筛选和连接样本各自保留。原生版按可见范围绘制节点列表，网页版保留卡片视图、地区筛选和外观设置。两种界面的内存占用受节点数量、连接数、字体和图形驱动影响，预览版不承诺固定降幅。

| 使用方式 | 在 Linux 解压目录中运行 | 说明 |
| --- | --- | --- |
| 原生窗口 | `./ProxyBox` | 默认模式 |
| 仅浏览器 | `./ProxyBox --web` | 使用默认浏览器，在启动终端中按 `Ctrl+C` 结束程序 |
| 服务器管理 | `./ProxyBox --server` | 默认监听 `127.0.0.1:8787`，首次生成 `~/.proxy-box/server-password`，不接管桌面系统代理 |

Windows 请换成包内 EXE，macOS 请换成 `./ProxyBox.app/Contents/MacOS/ProxyBox`。`--web` 与 `--server` 不能同时使用。本次只发布桌面压缩包。无图形库的服务器可使用下方 `webonly` 构建，管理密码、SSH 隧道和 HTTPS 的用法见[服务器说明](docs/server.md)。

## 构建与测试

使用 [go.mod](go.mod) 指定的 Go 版本与 Node.js 22 或更新版本。检出 `go-gio-re` 后，在仓库根目录操作。原生页面位于 [internal/nativeui](internal/nativeui/)，与 [浏览器界面](ui/)共用[本机接口](internal/app/http.go)。`-tags gio` 启用原生桌面，打包脚本通过 `PROXYBOX_GIO=1` 选择预览版。

| 平台 | 构建环境 | 打包命令 |
| --- | --- | --- |
| Windows | `CGO_ENABLED=0` | 在 PowerShell 设置 `$env:PROXYBOX_GIO="1"` 后运行 `.\build.ps1` |
| macOS | Xcode 命令行工具，启用 cgo | `PROXYBOX_GIO=1 sh scripts/build-macos.sh` |
| Linux | 在对应 CPU 架构上启用 cgo | `PROXYBOX_GIO=1 sh scripts/build-linux.sh amd64`，ARM64 改为 `arm64` |

Ubuntu 24.04 编译依赖如下。

```sh
sudo apt-get install build-essential pkg-config libwayland-dev libx11-dev libx11-xcb-dev \
  libxkbcommon-dev libxkbcommon-x11-dev libxcursor-dev libxfixes-dev \
  libegl-dev libgles-dev libvulkan-dev libffi-dev fonts-noto-cjk
```

打包前可按[预览构建流程](.github/workflows/gio-preview.yml)下载并验证目标内核，例如 `go run ./scripts/fetch-mihomo.go linux amd64 dist/mihomo-linux-amd64`。单独构建和验证可运行以下命令。

```sh
go build -tags gio -o ProxyBox .
go test -tags gio ./...
go vet -tags gio ./...
node --test uitest/*.test.js
```

在 Linux 上，可用 `CGO_ENABLED=0 go test ./...` 测试无图形界面路径，用 `CGO_ENABLED=0 go build -tags webonly -o ProxyBox-web .` 构建浏览器及服务器入口。需要运行真实内核回归时，可将 `PROXYBOX_SELECTION_BINARY` 和 `PROXYBOX_CHAIN_BINARY` 设为可信本地 mihomo 的绝对路径，再运行 `go test -tags gio ./internal/app -run '^TestLive(Selection|RoutePreview)$' -count=1 -v`。

## 反馈与致谢

[反馈问题](https://github.com/zhaoyangplus/proxy-box/issues)时，请附上系统版本、CPU 架构、图形环境与复现步骤。比较内存时请说明使用的页面、节点数量、是否开启浏览器，以及是否计入 mihomo。请遮盖订阅地址、密钥、IP 和个人路径。

感谢 [Gio](https://gioui.org/)、[mihomo](https://github.com/MetaCubeX/mihomo) 和 [flag-icons](https://github.com/lipis/flag-icons)。网页版使用的旗帜遵循 [MIT 许可](ui/flags/LICENSE.txt)。社区链接 · [LINUX DO](https://linux.do)
