# Proxy Box v3.0.1

v3.0.1 修了 Windows 在 125% 到 200% 缩放下界面发糊的问题，并给 Windows、macOS、Linux 和浏览器标签使用同一枚深绿徽标。

# Proxy Box v3.0.0

按本机系统下载对应压缩包。校验和见同一次 Release 里的 `SHA256SUMS.txt`。

## Windows

- `ProxyBox-windows-amd64.zip` 里有 `ProxyBox-windows-amd64.exe`。同目录的 `ProxyBox.exe` 与它相同，供 v2.3 应用内更新继续下载。
- `ProxyBox-windows-arm64.zip` 里是 `ProxyBox-windows-arm64.exe`。
- 构建机上已有的 `dist\mihomo.exe` 只打进 amd64 的 zip。发布脚本不会下载内核。

解压后运行与本机架构同名的程序。

## macOS

- Apple 芯片使用 `ProxyBox-darwin-arm64.zip`。
- Intel 使用 `ProxyBox-darwin-amd64.zip`。
- 解压得到 `ProxyBox.app`，放到 `/Applications`。

签名是免费的 ad-hoc 签名，构建命令为 `codesign --deep --force --sign -`。没有付费 Developer ID，也没有公证。系统拦截首次打开时，在终端执行：

```sh
xattr -dr com.apple.quarantine /Applications/ProxyBox.app
```

## Linux

- `ProxyBox-linux-amd64.tar.gz`
- `ProxyBox-linux-arm64.tar.gz`

每个包里有 `ProxyBox`、`proxy-box.desktop` 和 `INSTALL.txt`。

桌面窗口依赖 WebKitGTK 4.1 和 GTK 3。在 Ubuntu 24.04 上安装运行库：

```sh
sudo apt-get install libwebkit2gtk-4.1-0 libgtk-3-0
```

解压后执行 `chmod 755 ProxyBox`，再运行 `./ProxyBox`。没有这些库时，用浏览器界面：

```sh
./ProxyBox --web
```

把 `proxy-box.desktop` 复制到 `~/.local/share/applications/` 之前，把 `Exec` 改成 `ProxyBox` 的绝对路径。
