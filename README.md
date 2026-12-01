# Proxy Box - 跨平台 AI 工具免 TUN 代理工作台

面向 **Windows、macOS 与 Linux（amd64 & arm64）** 的轻量桌面代理工作台。内置 **mihomo（v1.19.34）** 内核，默认无需开启全局虚拟网卡，也无需依赖外部 Clash / v2rayN 客户端，通过双通道端口隔离实现**日常上网**与 **Cursor / Google Antigravity / Claude Code / OpenAI Codex** 各自独立选路。需要接管非 HTTP 流量时，可以另行安装常驻 TUN 服务。

- **最新版本下载（六端安装包 + SHA256SUMS）**：https://github.com/zhaoyangplus/proxy-box/releases/latest

## 核心功能

### 1. 内置内核与双通道端口隔离（免 TUN）

| 通道 / 端口 | 代理分组 | 用途与隔离机制 |
| :--- | :--- | :--- |
| 日常混合端口（默认 `27890`） | `PROXY` / `⚡ AUTO` | 供浏览器与系统代理使用，支持 `rule` / `global` / `direct` 路由模式与按需「绕过大陆（GEOSITE / GEOIP）」 |
| AI 专用端口（默认 `27892`） | `🤖 AI-IDE` / `⚡ AI-AUTO` | 仅供 AI 工具使用，自动排除香港 / 澳门 / 俄罗斯等受限地区与流量提示信息节点，支持自动优选低延迟合规节点 |
| 独立测速端口（默认 `27893`） | `🧪 SPEEDTEST` | 供批量下载测速使用，测速期间不中断日常上网与 AI 会话 |
| 本地控制端口（默认 `27891`） | Mihomo API | 仅绑定 `127.0.0.1` 并自动生成随机 Secret，不对外暴露 |

- 首次启动按本机 OS/架构自动下载官方 mihomo 内核并校验 SHA-256 与可执行文件头（PE / Mach-O / ELF），也支持手动导入本地内核或放在程序同目录使用。

### 2. 四大 AI 工具无损托管与一键还原

所有应用托管开关默认关闭、按需单开关开启，不会擅自改动任何本地配置：

- **Cursor**：自动写入 `"cursor.general.disableHttp2": true`（回退 HTTP/1.1 避免绕过代理）、`http.proxy` 及内置终端环境变量。
- **Google Antigravity**：同步 IDE 代理及内置终端环境变量，并提供免 TUN 代理启动器（`--launch antigravity`）与快捷方式生成，确保后台 `language_server` 进程同步继承代理。
- **Claude Code**：写入 `~/.claude/settings.json` 的 `HTTP_PROXY` / `HTTPS_PROXY` / `NO_PROXY`。
- **OpenAI Codex**：Windows 托管 `~/.codex/.env`，macOS / Linux 以标记块方式托管 `~/.codex/config.toml`。
- **无损回滚**：首次修改前在 `~/.proxy-box/backups/` 留存字节级原始备份；关闭托管或点击「一键还原」时自动恢复原状，若期间有手动修改其他编辑器选项，仅回滚代理相关键值，不覆盖用户设置。

### 3. 订阅管理、批量测速与出口合规诊断

- **多订阅管理**：支持 Base64、明文 URI 列表与 Clash YAML，支持正则筛选、定时自动更新与订阅流量/到期信息解析。
- **独立批量测速**：按需对存活节点进行下载速度测试，结果实时缓存并在节点列表中展示，不干扰主通道。
- **并发连通性诊断**：一键检测 AI 通道与日常通道的本地握手、Cloudflare Trace 出口国家/地区合规性（误选受限地区会主动预警），以及 Cursor / Claude / Antigravity 端点延迟。

### 4. 原生轻量桌面、系统托盘与 `--web` 模式

- **纯 Go + 原生 WebView**：Windows 使用 WebView2、macOS 使用 WKWebView、Linux 使用 WebKitGTK 4.1，无 Electron 体积负担，各端安装包约 3~9 MB。
- **系统托盘**：支持托盘快速切换系统代理、路由模式、节点与显隐主窗口（Linux 需桌面环境支持 StatusNotifierItem；极简 WM 如 Hyprland / Sway / i3 会如实提示系统代理不支持，可继续使用 AI 独立端口）。
- **浏览器回退模式**：运行 `./ProxyBox --web` 可直接通过系统浏览器访问本地控制台（带一次性会话 Cookie 与同源校验）。
- **应用内自动更新**：基于 GitHub Releases，优先复用当前代理并支持直连回退，强制校验 GitHub 官方域名、SHA-256 摘要与对应平台架构头（PE / Mach-O / ELF）后原子替换重启。

### 5. 应用分流与可选 TUN

- **应用分流**：按进程名或安装目录，把任意应用指定到专属通道、日常代理或直连。
- **可选 TUN**：Windows 安装系统服务，macOS 安装 LaunchDaemon，Linux 优先给同目录 `mihomo` 授权，否则安装 systemd 服务。不安装时继续使用免 TUN 精准模式。

## 安装

按本机系统与 CPU 架构从 [GitHub Releases](https://github.com/zhaoyangplus/proxy-box/releases/latest) 下载对应包，校验和见同次发布的 `SHA256SUMS.txt`。

### Windows

下载 `ProxyBox-windows-amd64.zip`（x64）或 `ProxyBox-windows-arm64.zip`（ARM64），解压后运行与本机架构同名的 `.exe`。

- amd64 发布中同时提供同内容的 `ProxyBox.exe`，用于兼容旧版 v2.3 应用内自动更新。
- 构建机上若已有 `dist\mihomo.exe`，仅打包进 amd64 zip；发布脚本不会自动联网下载内核。

### macOS

下载 `ProxyBox-darwin-arm64.zip`（Apple 芯片）或 `ProxyBox-darwin-amd64.zip`（Intel），解压得到 `ProxyBox.app` 并拖入 `/Applications`。

应用包采用免费 ad-hoc 签名（`codesign --deep --force --sign -`），未经付费 Apple Developer ID 公证。首次打开若被系统拦截，在终端执行一次移除隔离属性即可：

```sh
xattr -dr com.apple.quarantine /Applications/ProxyBox.app
```

### Linux

下载 `ProxyBox-linux-amd64.tar.gz` 或 `ProxyBox-linux-arm64.tar.gz`，解压后赋予可执行权限：

```sh
chmod 755 ProxyBox
```

桌面窗口依赖 WebKitGTK 4.1 与 GTK 3。在 Ubuntu 24.04 上安装运行库：

```sh
sudo apt-get install libwebkit2gtk-4.1-0 libgtk-3-0
./ProxyBox
```

无桌面库或不需要原生窗口时，使用浏览器模式：

```sh
./ProxyBox --web
```

压缩包内的 `proxy-box.desktop` 可复制到 `~/.local/share/applications/`，复制前请将 `Exec` 改为 `ProxyBox` 的绝对路径。

## 从源码编译

三个打包脚本均读取仓库根目录的 `VERSION`，不会在构建期联网下载 mihomo：

- **Windows（`CGO_ENABLED=0`，同时产出 amd64 与 arm64）**：

  ```powershell
  .\build.ps1
  ```

- **macOS（需在 macOS 主机运行，`CGO_ENABLED=1` 链接 Cocoa / WebKit）**：

  ```sh
  sh scripts/build-macos.sh
  ```

- **Linux（需在对应架构 Linux 主机运行，`CGO_ENABLED=1` 并安装 `libwebkit2gtk-4.1-dev libgtk-3-dev libdbus-1-dev pkg-config`）**：

  ```sh
  sh scripts/build-linux.sh amd64
  # 或 arm64
  sh scripts/build-linux.sh arm64
  ```

- **无 CGO 跨平台编译浏览器模式（`--web`）**：

  ```sh
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags webonly -o ProxyBox .
  ```

## 数据与隐私

- 配置文件与备份统一存放在 `~/.proxy-box/`（可通过环境变量 `PROXYBOX_HOME` 覆盖）。
- 内核与地理规则数据存放在各系统标准应用数据目录（Windows `%LOCALAPPDATA%\ProxyBox\core`、macOS `~/Library/Application Support/ProxyBox/core`、Linux `${XDG_DATA_HOME:-~/.local/share}/proxy-box/core`）。
- 所有本地服务仅监听 `127.0.0.1`，不向任何第三方上传配置或订阅信息。
