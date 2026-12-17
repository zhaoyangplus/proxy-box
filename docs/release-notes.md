## Proxy Box v3.0.4

这次主线更新可以自己搭建 **2～4 跳代理链**，也可以用密码保护订阅和本地节点缓存。沿用单节点分流的用户可以继续使用原有规则，两项新功能都按需启用。

[中文使用指南](https://github.com/zhaoyangplus/proxy-box/blob/v3.0.4/README.md) · [English guide](https://github.com/zhaoyangplus/proxy-box/blob/v3.0.4/README.en.md) · [Linux Server](https://github.com/zhaoyangplus/proxy-box/blob/v3.0.4/docs/server.md)

### 与 v3.0.3 相比

| 功能 | v3.0.3 | v3.0.4 |
| --- | --- | --- |
| 代理链 | 能在实时连接里查看经过的节点，应用和网站可固定到单个节点 | 可自行选择入口、中转和出口，测试整条链路，再分配给日常代理、专属通道、应用或网站 |
| 订阅保护 | 订阅列表和本地节点缓存以明文保存 | 可同时加密两者，完全退出后自动锁定，复制原始链接需再次验证密码 |
| 订阅更新 | 已支持下载失败时回退 | 下载期间若修改了地址或请求参数，会丢弃旧结果。更新后若内核重载失败，会尝试恢复原订阅、缓存和运行配置 |
| 应用分流与 TUN | 支持应用规则和可选 TUN | 改进同一应用多个进程的归类。界面分别显示 TUN 授权与实际运行状态，切换失败时尝试恢复原配置 |
| Linux 服务器版 | 两个服务器包在打标签后补发，单独提供校验文件 | 标签源码包含服务器版，amd64 和 arm64 包随桌面版一同构建，统一使用 `SHA256SUMS.txt` |

### 使用与升级提示

- **只让一个网站走代理链**。启动内核，在「代理节点 → 新建链路」中选好入口和出口，点「下一步 → 测试链路」查看延迟及可获取的出口 IP 和地区。点「保存」，再到「智能分流 → 网站规则」选择「链式代理」。其他网站继续使用原来的规则。
- **将链路用于整个通道**。选择「保存并使用」后，该通道暂停自动优选。某一跳的节点缺失时，经过这条链路的连接会被阻止。请替换缺失节点或恢复对应订阅。
- **开启订阅保护前**，请妥善保存至少 10 个字符的密码。下次启动需在「订阅管理」解锁。**忘记密码无法恢复加密内容**。需要无人值守重启的服务器请留意这一点。
- **如需退回 v3.0.3**，先在 v3.0.4 关闭订阅保护，再将使用链路的通道和规则切回普通节点或其他旧版支持的策略。

### Changes since v3.0.3

- **Build your own proxy chains.** v3.0.3 showed the path of a live connection and let you pin a single node. You can now test and save a chain of two to four nodes, then use it for either channel or for an individual app or site. A channel using a chain pauses automatic selection. A missing hop blocks traffic through that chain.
- **Encrypt subscriptions and cached nodes.** This is optional. Set a password of at least 10 characters. Enter it after restarting the process and when copying an original subscription URL. **Lost passwords cannot be recovered.** Unattended servers will also need a manual unlock after restart.
- **Recover from failed changes.** Proxy Box discards stale downloads after a URL or request setting changes. If a subscription reload fails, it tries to restore the previous subscriptions, cache and running configuration. App grouping handles multiple processes more consistently. TUN now reports permissions and active status separately.
- **Linux Server ships with the desktop builds.** The v3.0.3 server archives were added after tagging. Both architectures now build from the tagged source and share the desktop checksum file.

Before downgrading to v3.0.3, disable subscription protection and switch any channels or rules using chains to a supported route.

### 下载与校验 · Downloads

八个压缩包都内含 mihomo v1.19.34，与上版相同。独立 Windows EXE 首次运行时可能需要下载内核。请使用 [SHA256SUMS.txt](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.4/SHA256SUMS.txt) 校验下载文件。

All eight archives include mihomo v1.19.34. Standalone Windows executables may download the core on first use. Verify downloads against `SHA256SUMS.txt`.

| Platform | x86-64 | ARM64 |
| --- | --- | --- |
| Windows | `ProxyBox-windows-amd64.zip` | `ProxyBox-windows-arm64.zip` |
| macOS | `ProxyBox-darwin-amd64.zip` | `ProxyBox-darwin-arm64.zip` |
| Linux Desktop | `ProxyBox-linux-amd64.tar.gz` | `ProxyBox-linux-arm64.tar.gz` |
| Linux Server | `ProxyBox-server-linux-amd64.tar.gz` | `ProxyBox-server-linux-arm64.tar.gz` |

macOS 使用临时签名，未经 Apple 公证。Linux 桌面版需要 WebKitGTK 4.1 和 GTK 3，无图形界面的主机请选择 Server 包。

macOS builds are ad hoc signed and have no notarization. Linux desktop builds require WebKitGTK 4.1 and GTK 3. Choose Server for a headless host.

[完整变更 · Full changelog](https://github.com/zhaoyangplus/proxy-box/compare/v3.0.3...v3.0.4)
