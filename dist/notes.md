# Proxy Box v3.0.1

## 更新内容

- **开箱内置 `mihomo` 内核**：Windows、macOS、Linux 六端发布压缩包均已内置对应架构的官方 `mihomo v1.19.34` 内核（附带 `MIHOMO_NOTICE.txt`），解压即用，首次启动无需等待内核下载。
- **在线下载镜像加速与已有代理复用**：单独运行裸可执行文件或重新下载内核时，自动复用当前已开启的系统代理 / 环境变量代理；直连较慢或超时（12 秒低于 32 KB/s）时自动切换多个 GitHub Release 加速镜像并严格校验官方 SHA-256（也支持通过 `PROXYBOX_MIRROR` 指定自定义镜像前缀）。
- **修复 Windows 高 DPI 模糊**：内置 `PerMonitorV2` Manifest 与跨屏 DPI 缩放处理，修复 125%–200% 缩放下界面发糊的问题。
- **统一三端应用图标**：Windows（可执行文件、标题栏、任务栏、托盘、快捷方式）、macOS（`.icns`）、Linux（窗口与 `.desktop`）及浏览器标签统一使用深绿渐变圆角徽标。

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
