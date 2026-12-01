# Proxy Box v3.0.2

## 更新内容

- **应用分流**：在「应用分流」中按进程名或安装目录，为任意应用指定专属通道、日常代理或直连。规则写在内置 AI 域名规则之前，关闭分流后仍走原来的默认规则。
- **可选 TUN 全协议接管**：需要接管非 HTTP 流量时，可安装常驻后台服务。Windows 使用系统服务，macOS 使用 LaunchDaemon，Linux 优先给同目录 `mihomo` 授权，否则安装 systemd 服务。不安装时仍是免 TUN 精准模式。
- **专属通道文案**：界面中的「AI 专属」统一显示为「专属通道」。代理组名 `PROXY`、`🤖 AI-IDE`、`⚡ AI-Auto` 不变。节点页会列出当前走专属通道的应用；`⚡ AI-Auto` 在界面上显示为「自动优选」。
- **安装包仍内置官方内核**：六端压缩包继续附带 `mihomo v1.19.34`，解压即可使用。

## 下载与安装

按本机系统下载对应压缩包（**推荐下载压缩包，已内置 `mihomo` 内核，开箱即用**）。校验和见同一次 Release 里的 `SHA256SUMS.txt`。

### Windows

- `ProxyBox-windows-amd64.zip`（推荐）：包含 `ProxyBox-windows-amd64.exe`、`ProxyBox.exe`（与前者相同，供旧版应用内更新兼容）、`mihomo.exe` 和 `MIHOMO_NOTICE.txt`。
- `ProxyBox-windows-arm64.zip`（推荐）：包含 `ProxyBox-windows-arm64.exe`、`mihomo.exe` 和 `MIHOMO_NOTICE.txt`。
- 单独发布的 `.exe` 为不含内核的轻量单文件，首次启动会自动通过代理或镜像源拉取内核。

解压后运行与本机架构同名的程序。

### macOS

- Apple 芯片使用 `ProxyBox-darwin-arm64.zip`。
- Intel 使用 `ProxyBox-darwin-amd64.zip`。
- 解压得到 `ProxyBox.app`（已内置 `Contents/Resources/mihomo`），放到 `/Applications`。

签名是免费的 ad-hoc 签名，构建命令为 `codesign --deep --force --sign -`。没有付费 Developer ID，也没有公证。系统拦截首次打开时，在终端执行：

```sh
xattr -dr com.apple.quarantine /Applications/ProxyBox.app
```

### Linux

- `ProxyBox-linux-amd64.tar.gz`
- `ProxyBox-linux-arm64.tar.gz`

每个包里有 `ProxyBox`、`mihomo`、`proxy-box.png`、`proxy-box.desktop`、`MIHOMO_NOTICE.txt` 和 `INSTALL.txt`。

桌面窗口依赖 WebKitGTK 4.1 和 GTK 3。在 Ubuntu 24.04 上安装运行库：

```sh
sudo apt-get install libwebkit2gtk-4.1-0 libgtk-3-0
```

解压后执行 `chmod 755 ProxyBox mihomo`，再运行 `./ProxyBox`。没有这些库时，用浏览器界面：

```sh
./ProxyBox --web
```

把 `proxy-box.desktop` 复制到 `~/.local/share/applications/` 之前，把 `Exec` 和 `Icon` 改成对应文件的绝对路径。
