# Proxy Box

Windows、macOS、Linux（amd64 与 arm64）上的本地代理工作台。自带 [mihomo](https://github.com/MetaCubeX/mihomo) v1.19.34，不依赖 Clash 或 v2rayN。

日常流量和专属流量走两条独立通道。应用分流可以把任意进程或安装目录指定到专属通道、日常代理或直连。默认不开启虚拟网卡；需要接管不走系统代理的程序时，再安装常驻 TUN 服务。

**当前版本 v3.0.2。** 六端安装包和校验和：https://github.com/zhaoyangplus/proxy-box/releases/latest

## 两条通道

| 界面名称 | 默认端口 | 内核分组 | 用途 |
| :--- | :--- | :--- | :--- |
| 日常代理 | `27890` | `PROXY` / `⚡ AUTO` | 浏览器和系统代理。路由模式可以是规则分流、全局代理或全部直连，并可按需绕过中国大陆 |
| 专属通道 | `27892` | `🤖 AI-IDE` / `⚡ AI-Auto` | 指定为「专属」的应用，以及内置的 AI 域名。自动避开受限地区节点。界面上把 `⚡ AI-Auto` 显示为「自动优选」 |
| 测速 | `27893` | `🧪 SPEEDTEST` | 单独测下载速度，不占用上面两条通道 |
| 控制接口 | `27891` | 本机 API | 只监听 `127.0.0.1`，启动时生成随机密钥 |

分组名保持 `PROXY`、`🤖 AI-IDE`、`⚡ AI-Auto`，配置字段也没有改名。界面里原来的「AI 专属」现在都叫「专属通道」。

规则分流时：国内网站直连；已指定的专属应用和内置 AI 域名走专属通道；其余流量走日常代理。

## 应用分流

在「应用分流」里查看正在运行的程序，或手动添加路径。每条规则可以是：

- **专属**：走专属通道
- **代理**：走日常代理
- **直连**：不经过代理
- **默认**：不写自定义规则，沿用内置规则

安装目录用目录匹配，零散的可执行文件用进程名匹配。规则排在内置 AI 域名规则之前。没有自定义规则时，总览会显示「未配置自定义应用」。

Cursor、Antigravity、Claude Code、Codex 仍可以单独托管配置：写入各自的代理地址和终端环境变量，关闭或还原时只撤回 Proxy Box 写入的键。首次修改前会在配置目录的 `backups/` 留一份原始备份。

## 可选 TUN

不安装服务时是免 TUN 模式，只处理走到代理端口上的流量。

开启 TUN 后，虚拟网卡按上面的应用规则接管流量，包括不走系统代理的程序。默认协议栈是 `mixed`。第一次开启需要系统授权：

- **Windows**：安装自动启动的系统服务
- **macOS**：安装 LaunchDaemon
- **Linux**：优先给程序同目录的 `mihomo` 授予网络权限；做不到时再安装 systemd 服务

之后可以随时关闭。卸载服务会撤掉对应的系统项。

## 节点、订阅和诊断

- 订阅支持 Base64、明文 URI 和 Clash YAML，可以筛选、定时更新，并读取流量和到期信息。
- 日常代理和专属通道各自筛选、测延迟和测速。
- 连接诊断按通道检查本机端口、出口地区和常用服务。出口落在受限地区时会提示。
- 订阅下载会先尝试当前代理，失败后再直连。内核下载同样会复用本机代理，并在直连过慢时改用镜像，同时校验官方 SHA-256。

## 界面

原生窗口：Windows 用 WebView2，macOS 用 WKWebView，Linux 用 WebKitGTK 4.1。托盘可以切换系统代理、路由模式和节点。Linux 桌面若不支持系统代理或托盘，程序会说明限制，专属通道端口仍然可用。

没有图形库时：

```sh
./ProxyBox --web
```

浏览器模式使用一次性会话 Cookie，并且只接受本机同源请求。应用内更新从 GitHub Releases 下载，校验域名、SHA-256 和可执行文件头之后再替换重启。

## 安装

请下载压缩包。压缩包里已经放好对应架构的 `mihomo`，解压后即可运行。单独的 `.exe` 不含内核，第一次启动会再下载。校验和见同一次 Release 的 `SHA256SUMS.txt`。

### Windows

- `ProxyBox-windows-amd64.zip`：含 `ProxyBox-windows-amd64.exe`、`ProxyBox.exe`、`mihomo.exe`、`MIHOMO_NOTICE.txt`
- `ProxyBox-windows-arm64.zip`：含 `ProxyBox-windows-arm64.exe`、`mihomo.exe`、`MIHOMO_NOTICE.txt`

`ProxyBox.exe` 与 amd64 主程序相同，供旧版应用内更新识别。解压后运行和本机架构同名的程序。

### macOS

- Apple 芯片：`ProxyBox-darwin-arm64.zip`
- Intel：`ProxyBox-darwin-amd64.zip`

解压得到 `ProxyBox.app`，内核在 `Contents/Resources/mihomo`。拖到「应用程序」即可。签名是 ad-hoc（`codesign --deep --force --sign -`），没有付费开发者公证。若系统拦截，执行：

```sh
xattr -dr com.apple.quarantine /Applications/ProxyBox.app
```

### Linux

- `ProxyBox-linux-amd64.tar.gz`
- `ProxyBox-linux-arm64.tar.gz`

包内有 `ProxyBox`、`mihomo`、图标、`proxy-box.desktop`、`MIHOMO_NOTICE.txt` 和 `INSTALL.txt`。桌面窗口需要 WebKitGTK 4.1 和 GTK 3。Ubuntu 24.04：

```sh
sudo apt-get install libwebkit2gtk-4.1-0 libgtk-3-0
chmod 755 ProxyBox mihomo
./ProxyBox
```

把 `proxy-box.desktop` 复制到 `~/.local/share/applications/` 之前，把 `Exec` 和 `Icon` 改成这两个文件的绝对路径。

## 从源码编译

打包脚本读取仓库根目录的 `VERSION`。脚本本身不下载内核；发布用的压缩包会在 CI 里另取官方 `mihomo` 再打进去。

Windows（`CGO_ENABLED=0`，同时生成 amd64 和 arm64）：

```powershell
.\build.ps1
```

macOS 需要在 macOS 上编译，并开启 CGO 以链接 Cocoa / WebKit：

```sh
sh scripts/build-macos.sh
```

Linux 需要在对应架构的机器上编译，并安装 `libwebkit2gtk-4.1-dev`、`libgtk-3-dev`、`libdbus-1-dev` 和 `pkg-config`：

```sh
sh scripts/build-linux.sh amd64
sh scripts/build-linux.sh arm64
```

只编译浏览器模式：

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags webonly -o ProxyBox .
```

## 数据

配置和备份默认在用户主目录的 `.proxy-box`。设置环境变量 `PROXYBOX_HOME` 后，配置直接放在这个目录，不再追加 `.proxy-box`。

内核和地理数据在：

- Windows：`%LOCALAPPDATA%\ProxyBox\core`
- macOS：`~/Library/Application Support/ProxyBox/core`
- Linux：`${XDG_DATA_HOME:-~/.local/share}/proxy-box/core`

本机服务只监听 `127.0.0.1`。程序不会把配置或订阅内容上传到 Proxy Box 的服务器。

## 友情链接

- [LINUX DO](https://linux.do)
