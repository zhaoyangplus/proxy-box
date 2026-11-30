# Proxy Box - 多端 AI IDE 免 TUN 代理工作台

面向 Windows、macOS 与 Linux 的轻量桌面代理工作台，同时支持 **Clash Verge (Rev)**、**Clash Mi** 与 **v2rayN (v6 / v7+)** 三大主流代理客户端，让你在**不开启全局虚拟网卡（TUN 模式）**的前提下，一键打通 **Cursor**、**Google Antigravity**、**Claude Code** 与 **OpenAI Codex**，支持独立入站端口双向节点隔离，并在切换订阅/配置时实时自动优选低延迟合规节点。

## 支持的代理客户端

| 代理客户端 | 自动端口与状态识别机制 | AI 专属分流规则支持 |
| :--- | :--- | :--- |
| **Clash Verge (Rev)** | 自动读取 `verge.yaml` / `config.yaml` 混合端口（如 `7897`）及激活订阅 | **全自动注入/还原**全局 `Script.js`（建立 `🤖 AI-IDE` 组并剔除香港节点） |
| **Clash Mi** | 自动扫描 `%APPDATA%\clashmi`、内核监听端口及系统代理，并实测 HTTP 协议握手 | **一键生成并复制** Mihomo 防香港 JS 智能覆写脚本与 YAML 覆写规则 |
| **v2rayN (v6 / v7+)** | 自动解析 `guiConfigs\guiNConfig.json`，自动区分 v6 双端口（`10809` HTTP）与 v7 合并混合端口（`10808`）并实测 HTTP 协议 | **一键生成并复制** v2rayN 原生「从剪贴板导入规则」JSON 数组（含进程、域名与本地回环保护） |

## 核心功能

1. **多客户端智能优选与自由切换**
   - 默认「✨ 自动优选」会自动选中当前正在运行且 HTTP 代理端口畅通的客户端，也可在顶部胶囊栏随时手动切换 **Clash Verge / Clash Mi / v2rayN**。
2. **无损配置与一键还原（带原始备份）**
   - **Cursor**：自动开启 `"cursor.general.disableHttp2": true`（强制回退 HTTP/1.1 防止绕过代理裸连），同步写入 `http.proxy` 与内置终端环境变量。
   - **Claude Code**：自动写入 `~/.claude/settings.json` 的 `HTTP_PROXY` / `HTTPS_PROXY` / `NO_PROXY`。
   - **Google Antigravity**：同步 IDE 代理及内置终端环境变量。
   - 修改前自动在 `~/.proxy-box/` 留存快照与备份，点击「还原默认」仅回滚代理相关键值，绝不覆盖你期间修改的其他编辑器设置。
3. **免 TUN 增强代理启动器与桌面快捷方式**
   - 内置「免 TUN 代理启动」及「桌面图标生成」（`ProxyBox.exe --launch antigravity` / `--launch cursor` / `--launch codex`），每次双击自动检测当前正在运行的代理客户端端口并注入环境变量与 `--proxy-server` 参数启动，确保后台 `language_server_windows_x64.exe` 同步继承代理。
4. **实测连通性与出口地区合规诊断 + 系统托盘常驻**
   - 并发实测本地端口握手、Cloudflare Trace 出口国家/地区合规性（若误选香港/大陆节点会主动预警），以及 Cursor / Claude / Antigravity 三大服务端点延迟。
5. **软件内一键自动更新（基于 GitHub Releases）**
   - 自动复用当前代理通道（失败时回退直连）检查最新 Release、展示更新日志，支持一键下载、PE 校验、原子替换并自动重启。

## 安装

按本机系统下载对应压缩包。文件校验和在 Release 附件 `SHA256SUMS.txt` 里。

### Windows

下载 `ProxyBox-windows-amd64.zip` 或 `ProxyBox-windows-arm64.zip`。

amd64 包里有 `ProxyBox-windows-amd64.exe`，另有一份相同内容的 `ProxyBox.exe`，供 v2.3 的应用内更新继续下载。arm64 包里是 `ProxyBox-windows-arm64.exe`。构建时如果 `dist\mihomo.exe` 已经在磁盘上，它只进入 amd64 的 zip。脚本不会从网络下载内核。

解压后运行与本机架构同名的程序。

### macOS

下载 `ProxyBox-darwin-arm64.zip`（Apple 芯片）或 `ProxyBox-darwin-amd64.zip`（Intel）。解压得到 `ProxyBox.app`，放到 `/Applications`。

这个包使用免费的 ad-hoc 签名。构建时执行 `codesign --deep --force --sign -`。没有付费 Developer ID，也没有公证。系统拦截首次打开时，在终端执行：

```sh
xattr -dr com.apple.quarantine /Applications/ProxyBox.app
```

### Linux

下载 `ProxyBox-linux-amd64.tar.gz` 或 `ProxyBox-linux-arm64.tar.gz`。解压后给程序可执行权限：

```sh
chmod 755 ProxyBox
```

桌面窗口依赖 WebKitGTK 4.1 和 GTK 3。在 Ubuntu 24.04 上安装运行库：

```sh
sudo apt-get install libwebkit2gtk-4.1-0 libgtk-3-0
```

没有这些库时，用浏览器界面：

```sh
./ProxyBox --web
```

压缩包里的 `proxy-box.desktop` 是桌面项。复制到 `~/.local/share/applications/` 之前，把 `Exec` 改成 `ProxyBox` 的绝对路径。同目录的 `INSTALL.txt` 写了同样的步骤。

## 编译

三个脚本都读取仓库根目录的 `VERSION`，使用 `CGO_ENABLED=0`，并且不下载 mihomo。

Windows 会同时编出 amd64 和 arm64：

```powershell
.\build.ps1
```

产物在 `dist\`：`ProxyBox-windows-amd64.exe`、`ProxyBox.exe`、`ProxyBox-windows-arm64.exe`，以及 `ProxyBox-windows-amd64.zip` 和 `ProxyBox-windows-arm64.zip`。

macOS：

```sh
sh scripts/build-macos.sh
```

产物是 `dist/ProxyBox-darwin-amd64.zip` 和 `dist/ProxyBox-darwin-arm64.zip`。每份 zip 里是一个 `ProxyBox.app`。机器上有 `codesign` 时，脚本做 ad-hoc 签名。没有 `codesign` 时，脚本仍然打出 zip。

Linux：

```sh
sh scripts/build-linux.sh
```

产物是 `dist/ProxyBox-linux-amd64.tar.gz` 和 `dist/ProxyBox-linux-arm64.tar.gz`。每个压缩包里有可执行文件、`proxy-box.desktop` 和 `INSTALL.txt`。构建桌面窗口的开发包是 `libwebkit2gtk-4.1-dev` 和 `libgtk-3-dev`。
