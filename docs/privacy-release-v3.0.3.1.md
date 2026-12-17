# Proxy Box Privacy v3.0.3.1

**独立隐私版 · 预发布（Pre-release） · 不进入主线**

Proxy Box Privacy 是仓库中 `stealth` 构建标签对应的隐私增强版，由 `feat/stealth-app` 分支单独维护，版本来自根目录的 `PRIVACY_VERSION`。它和标准版是两条发布通道：

- **标准版不受影响**：`main`、`VERSION`、`v*` 标签和标准版 Release 流程都保持不变；标准版继续从 GitHub Releases 的 Latest 正式版检查更新，当前仍是 `v3.0.3`。
- **隐私版单独发布**：本版使用 `privacy-v3.0.3.1` 标签，以 GitHub Pre-release 发布并排除在 Latest 之外，不会成为标准版的更新目标。
- **隐私版不自动更新**：应用内更新已禁用，不会请求 GitHub 更新接口；获取新版本请手动下载、校验并替换。

这是一套减少本地留存、收紧默认联网和兜底直连的隐私加固构建，**不是用于规避检查、隐藏流量特征或对抗终端/网络审计的隐身工具**，具体边界见下文。

## 本次更新

- **内置官方内核，离线可用**。主程序内置未修改的官方 mihomo v1.19.34。首次启动时在本地解出内核并校验 SHA-256，不联网下载；通过校验的缓存会复用，重启不会重写。压缩包内没有旁置内核文件。
- **后台联网默认关闭**。计划订阅刷新、后台 Geo 下载、自动健康探测默认全部关闭，可在「设置 → 后台联网授权」逐项开启。手动刷新订阅、开通或重试 Geo、手动测速和诊断仍可能联网；诊断默认只做本地自检，需要出网时显式加 `--self-test-network`。
- **仅走代理（失败即拒绝）**。网站分流和应用分流都可以选择该策略。匹配的新连接已经进入本代理、但没有可用节点、节点连接失败，或所选节点不能承载该 UDP 流量时，直接拒绝，不再回退直连。日常、专属和测速入口都生效，启用期间不能切到全局或直连模式。
- **独立且克制的默认配置**。使用独立的配置、运行数据和单实例标识，不导入或覆盖标准版配置。管理面默认只监听本机回环地址，内核日志不落盘，内核配置不自动更新 Geo，POSIX 隐私数据目录仅当前用户可访问。

## 下载

| 平台 | x86-64 | ARM64 |
| --- | --- | --- |
| Windows | `ProxyBox-Privacy-windows-amd64.zip` | `ProxyBox-Privacy-windows-arm64.zip` |
| macOS | `ProxyBox-Privacy-darwin-amd64.zip` | `ProxyBox-Privacy-darwin-arm64.zip` |
| Linux 桌面（浏览器界面） | `ProxyBox-Privacy-linux-amd64.tar.gz` | `ProxyBox-Privacy-linux-arm64.tar.gz` |
| Linux 服务器 | `ProxyBox-Privacy-server-linux-amd64.tar.gz` | `ProxyBox-Privacy-server-linux-arm64.tar.gz` |

请选择与操作系统和处理器匹配的完整压缩包。GitHub 自动附带的 Source code 压缩包只是源码快照，不是可直接运行的成品。发布页同时提供 `SHA256SUMS.txt`。

## 校验文件

先核对 SHA-256，再解压运行。`SHA256SUMS.txt` 列出本次发布的全部成品压缩包。

**Windows（PowerShell）**

```powershell
(Get-FileHash .\ProxyBox-Privacy-windows-amd64.zip -Algorithm SHA256).Hash.ToLower()
Get-Content .\SHA256SUMS.txt
```

把输出的哈希值与列表中对应行比较。

**Linux**

```sh
sha256sum -c SHA256SUMS.txt
```

**macOS**

```sh
shasum -a 256 -c SHA256SUMS.txt
```

如果只下载了其中一部分文件，只保留校验文件中已下载文件对应的行，或逐个比较上表对应文件的哈希。

## 安装与使用

### Windows

解压后双击 `ProxyBox-Privacy.exe`（或 PowerShell 执行）：

```powershell
Expand-Archive .\ProxyBox-Privacy-windows-amd64.zip -DestinationPath .\ProxyBox-Privacy
.\ProxyBox-Privacy\ProxyBox-Privacy.exe
```

Windows 可执行文件未做商业代码签名，SmartScreen 可能提示未知发布者；请先核对 SHA-256。

### macOS

```sh
ditto -x -k ProxyBox-Privacy-darwin-arm64.zip .
open ./ProxyBox-Privacy.app
```

macOS 包由原生 runner 构建并做临时签名（ad hoc），**没有 Apple 开发者签名，也未经公证**。首次打开若被 Gatekeeper 拦截，可在 Finder 中右键选择「打开」，或到「系统设置 → 隐私与安全性」中允许。

### Linux 桌面（浏览器界面）

```sh
tar -xzf ProxyBox-Privacy-linux-amd64.tar.gz
cd ProxyBox-Privacy-linux-amd64
./ProxyBox-Privacy --web
```

隐私桌面包使用浏览器界面，不需要 GTK 或 WebKitGTK。

### Linux 服务器

以普通用户解压并运行：

```sh
tar -xzf ProxyBox-Privacy-server-linux-amd64.tar.gz
cd ProxyBox-Privacy-server-linux-amd64
./ProxyBox-Privacy
```

服务器包不需要桌面环境。默认只监听 `127.0.0.1` 的随机端口，启动后终端会打印实际管理地址和管理员密码文件路径，用浏览器打开该地址并输入密码即可。远程管理建议通过 SSH 本地端口转发访问回环地址，不要把管理端口直接暴露到公网；如需固定监听地址，可使用 `--listen 127.0.0.1:8787`。

### 首次使用

1. 打开后在「总览」点击「启动内核」。首次启动只在本机用户数据目录离线解出并校验内置内核，不需要联网。
2. 按需在「订阅管理」手动添加或刷新订阅。
3. 需要阻止回退直连的网站或应用，在「网站分流」或「应用分流」中把对应条目的策略设为「仅走代理（失败即拒绝）」。
4. 如需计划刷新订阅、后台 Geo 下载或自动健康探测，到「设置 → 后台联网授权」按需分别开启。

## 数据目录与迁移

隐私版配置独立保存，默认目录为 `~/.proxy-box-privacy`，可用环境变量 `PROXYBOX_PRIVACY_HOME` 指定其他位置。它不会读取、导入或覆盖标准版 `~/.proxy-box` 的配置，也不会写入标准版的更新状态。

旧实验版 `stealth` 构建的二进制缓存、配置令牌和 TUN 服务不会自动迁移。升级时建议在新档案中重新导入订阅和路由；如果安装过旧实验版的 TUN 服务，先用旧版卸载入口卸载，再在新版中重新配置，不要复制旧内核、令牌或服务文件。

隐私版没有应用内更新。升级时重新下载对应平台的新包，核对 SHA-256 后替换程序即可，配置目录保持不变。

## 保护范围与限制

- **不是匿名网络或反检测工具**。本版不隐藏源地址、目的地址、节点 IP 或 SNI，不改写 TLS 指纹，不规避终端或网络审计，也不是整机断网开关。主程序、内核和服务都使用真实名称和标识。
- **「仅走代理」只保护已进入本代理且命中规则的新连接**。远程客户端的进程名、由客户端自行发出的 DNS 请求、绕过显式代理的流量、已经建立的连接，以及 TUN 或系统代理退出后未被接管的流量都不在保障范围内。进程规则依赖本机进程识别，网站规则依赖可识别的域名。原生控制器口令允许管理员直接重配内核，不应共享。
- **后台授权只约束自动任务**。关闭开关会阻止新的后台任务，已经在传输的请求可能先完成；用户主动触发的操作和客户端主动发往代理的流量不受这三个开关限制。
- **验收范围有限**。发布流水线的自动化测试验证成品登录、默认后台授权关闭、无旁置内核时的离线提取与校验、内核启动停止、缓存复用、不落盘内核日志，以及匹配流量的规则；不覆盖管理员级的整机 TUN 接管。macOS 包为临时签名，未经 Apple 公证。

## 从源码构建

版本只来自 `PRIVACY_VERSION`，不修改标准版 `VERSION`。在仓库根目录先准备对应平台和架构的官方内核，例如 `go run ./scripts/fetch-mihomo.go windows amd64 dist/mihomo-windows-amd64.exe`；其他平台同理。随后：

- Windows：`./build.ps1 -Stealth`
- Linux 桌面：`STEALTH=1 sh scripts/build-linux.sh <arch>`
- Linux 服务器：`go run -tags stealth ./scripts/build-server.go <arch>`
- macOS（在 Mac 上）：`STEALTH=1 sh scripts/build-macos.sh <arch>`

完整构建、验包和运行时说明见 [Proxy Box Privacy 设计与验收文档](https://github.com/zhaoyangplus/proxy-box/blob/privacy-v3.0.3.1/design/stealth-denoising-plan.md)。
