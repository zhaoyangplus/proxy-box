**Proxy Box Gio 预览版 · v3.0.5-gio.1**

![Gio 原生总览 · 模拟数据](https://raw.githubusercontent.com/zhaoyangplus/proxy-box/gio-v3.0.5-preview.1/docs/images/gio-overview.png)

此版本来自 [`go-gio-re` 分支](https://github.com/zhaoyangplus/proxy-box/tree/go-gio-re)，发布标签为 `gio-v3.0.5-preview.1`。桌面窗口由 Go 和 Gio 绘制，保留原有代理内核、订阅与分流配置。Windows 无需 WebView2，Linux 无需 GTK 或 WebKitGTK。预览版手动更新，`main` 与稳定版发布保持独立。

[中文使用说明](https://github.com/zhaoyangplus/proxy-box/blob/gio-v3.0.5-preview.1/README.md) · [English guide](https://github.com/zhaoyangplus/proxy-box/blob/gio-v3.0.5-preview.1/README.en.md) · [反馈问题](https://github.com/zhaoyangplus/proxy-box/issues)

### 选择系统与 CPU 架构

| 系统 | x86-64 / amd64 | ARM64 / aarch64 |
| --- | --- | --- |
| Windows | [Intel / AMD · ZIP](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/ProxyBox-Gio-windows-amd64.zip) | [Windows on ARM · ZIP](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/ProxyBox-Gio-windows-arm64.zip) |
| macOS | [Intel · ZIP](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/ProxyBox-Gio-darwin-amd64.zip) | [Apple Silicon · ZIP](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/ProxyBox-Gio-darwin-arm64.zip) |
| Linux | [x86-64 · tar.gz](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/ProxyBox-Gio-linux-amd64.tar.gz) | [ARM64 · tar.gz](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/ProxyBox-Gio-linux-arm64.tar.gz) |

下载对应压缩包和 [SHA256SUMS.txt](https://github.com/zhaoyangplus/proxy-box/releases/download/gio-v3.0.5-preview.1/SHA256SUMS.txt)，校验 SHA-256 后完整解压。六个包都包含 mihomo v1.19.34、`MIHOMO_NOTICE.txt` 与 `FONT-OFL.txt`。请自行准备节点或订阅。

### 先退出稳定版，再试用预览版

建议保留稳定版原目录，把预览版解压到新目录。两版默认使用单实例机制，共用 `~/.proxy-box` 配置和当前用户的内核目录。请先备份这两个目录，不要并行运行或覆盖安装。首次试用建议在新终端中设置 `PROXYBOX_HOME`，例如 Linux 上运行 `PROXYBOX_HOME="$HOME/.proxy-box-gio-test" ./ProxyBox`。这只切换配置与备份目录，内核和节点缓存、系统代理、TUN 服务以及托管应用仍可能受到影响。

- **Windows** 运行 `ProxyBox-windows-amd64.exe` 或 `ProxyBox-windows-arm64.exe`。开启关闭到托盘后，隐藏且空闲约 30 秒会释放窗口资源，后台代理继续运行。双击托盘恢复上次页面，临时筛选与连接采样会清空。未保存的表单会延后释放。
- **macOS** 打开 `ProxyBox.app`。应用使用临时签名，未经 Apple 公证。请先核实来源和下载校验值。
- **Linux** 进入解压后的程序目录，在 X11 或 Wayland 下运行 `./ProxyBox`。图形库、字体和快捷方式说明见包内 `INSTALL.txt`。

macOS、Linux 暂无托盘，关闭主窗口会退出程序。原生窗口需要可用的图形驱动。界面内置由 [Noto Sans SC](https://github.com/google/fonts/tree/main/ofl/notosanssc) 子集化并改名的 Proxy Box Sans，遵循 SIL OFL 1.1。部分文字仍需系统字体。

### 建议试用的功能

- 在总览查看两个通道的节点、健康检查和切换历史。在「代理节点」搜索、测速或建立 2～4 跳的代理链。
- 在「智能分流」设置应用与网站规则，通过模拟分流查看优先级和冲突。到「实时连接」核对默认规则样本和命中统计。
- 在「连接诊断」选择通道并点击「开始诊断」。上方展示的是本机状态和 TUN / DNS 配置，Cloudflare 探测出口只代表本次探测。
- 需要节点卡片、地区筛选或网页外观设置时，点击「打开网页版」。浏览器管理页按需启动，与原生窗口共用同一内核。仍可单独以 `--web` 或 `--server` 启动。本次只发布桌面包。

预览版采用按可见范围绘制的节点列表。实际内存占用与页面、节点规模、连接数、字体和图形驱动有关。反馈时请说明测试环境，并遮盖订阅链接、密钥、IP 与个人路径。需要回退时，先完整退出预览版，再启动[稳定版 v3.0.5](https://github.com/zhaoyangplus/proxy-box/releases/tag/v3.0.5)。

### English

The **v3.0.5-gio.1** preview uses a Go and Gio desktop window. Choose your archive above, verify it against `SHA256SUMS.txt` and extract everything. Quit the stable build before testing. Keep the two installations separate and back up the shared settings and core directories. `PROXYBOX_HOME` redirects configuration and backups only. Cached nodes and system settings can still be affected.

Windows runs without WebView2. The tray can unload the window after around 30 idle seconds and restore the last tab on demand. Temporary filters and connection samples are cleared when unloaded. macOS uses an ad hoc signature without Apple notarization. On macOS and Linux, closing the window exits the app. Linux uses X11 or Wayland and requires compatible graphics drivers. Click 打开网页版 to open the browser interface on demand. The `--web` and `--server` modes remain available. Updates are manual.
