## Proxy Box v3.0.5

本次更新可在建立连接前模拟分流，连接后核对实际命中的规则。另有自动选线、订阅刷新、系统代理和后台资源占用方面的改进。

### 与 v3.0.4 相比

- **模拟分流**。从「智能分流」、连接详情或「连接诊断」打开，输入目标、进程和入口。模拟不会访问目标或修改配置。
- **规则优先级与冲突**。按实际配置顺序展示预计命中、被覆盖和可能命中的规则。缺少进程路径或依赖地理库时提示进一步确认。
- **默认规则归档**。在「实时连接」查看命中 MATCH 或 FINAL 的连接，按目标、应用、入口和通道分组，可直接添加网站规则。
- **规则命中统计**。按规则、规则值和通道去重统计，可展开查看样本。与默认规则归档共用当前窗口最近 1000 条采样连接，短连接可能漏采，记录不写入磁盘。
- **连接诊断**。区分本机配置和连通性实测，展示通道节点或链路、最近健康检查和异常排查建议。切换通道或离开页面会取消当前检测。
- **切换前复测**。自动优选如果根据旧的整组测速结果准备换节点，会复测最多 3 个候选。没有候选通过就保留原选择。
- **订阅刷新**。手动和定时更新仍会下载订阅、更新用量和检查时间。规范化后的节点内容相同且本地缓存可用时，跳过缓存重写和内核重载。支持加密缓存。
- **当前节点检测**。日常和专属通道通常每 15 秒分别检查当前节点。失败后按「设置 → 智能选线」的故障重试间隔复查，默认 10 秒。开启自动优选且允许切换时，连续失败会提前检测整组。全部直连和使用代理链的通道暂停自动检测。
- **桌面系统代理**。总览和托盘会核对系统代理。若外部关闭了代理或改用了其他地址，可在总览选择「重新启用」或「取消接管」。读取失败时提示状态未知。服务器版不接管系统代理。
- **自动切换历史**。两个通道合计保留最近 100 条记录，按通道合并连续相同的失败。历史仅保留在进程内存中，可手动清空。手动选点和内核自动组内部变更不计入历史。
- **后台检测**。内核仍会返回完整的连接数据，总览只提取流量总量与连接数，省去逐条构建连接详情的开销。完整状态检测降低了定时检查频率，配置变更、内核状态变化或窗口重新打开时会触发检查。轻量健康检查会复用节点信息。
- **托盘空闲卸载**。支持隐藏到托盘的桌面版会在窗口隐藏且空闲约 30 秒后卸载 WebView 页面，主程序和正在运行的内核继续工作。未保存的设置、打开的弹窗或未完成的页面操作会延后卸载。重新打开时回到上次所在页面。流量曲线、连接采样历史和临时筛选会随页面卸载清空。

现有的手动节点保护、切换冷却和最低评分提升继续生效。轻量检查会通过当前节点访问延迟测试 URL，不会自动下载测速文件。即使关闭自动优选，仍会检测延迟。

### Changes since v3.0.4

- Preview a route from Routing, connection details or Diagnostics. Inspect precedence, conflicting policies and unresolved conditions without contacting the target.
- Find sampled connections that used MATCH or FINAL, add site rules and inspect per-rule hit counts. The two views share up to 1,000 unique connection samples in the current window. Short connections can be missed.
- Diagnostics separates local settings from live probes and shows the selected node or chain, its health and troubleshooting advice. Switching channels or leaving the page cancels outstanding requests.
- Automatic selection retests up to three alternatives before switching on the basis of cached rankings. If all fail, the current selection stays in place.
- Identical subscription refreshes skip cache writes and core reloads, including with encrypted caches. Downloads and usage updates still run.
- Each active node is normally checked every 15 seconds. A failed check is retried after the configured interval, 10 seconds by default. Repeated failures can trigger an early group scan. Direct mode and channels using a chain pause these checks.
- On desktop, Overview and the tray indicate when the system proxy is disabled, changed externally or cannot be verified. Use 重新启用 to re-enable it or 取消接管 to stop managing it.
- Overview → 切换历史 shows up to 100 automatic switches and failed attempts in memory. Repeated failures are grouped per channel. Clear the history manually or exit the process to discard it.
- The core still sends the full connections response. Overview extracts totals and the connection count without building individual connection details. Full status checks run less often and respond to configuration changes, core state changes and reopening the window. Lightweight health checks reuse node metadata.
- On desktops with tray support, the WebView page unloads after about 30 seconds of idle time in the tray. The app and any running core continue working. Unsaved settings, open dialogs and pending page actions delay unloading. Reopening the window restores the last tab. Unloading clears the traffic chart, connection samples and temporary filters.

### 下载与校验 · Downloads

八个压缩包都内含 mihomo v1.19.34，与上版相同。独立 Windows EXE 首次运行时可能需要下载内核。请使用 [SHA256SUMS.txt](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.5/SHA256SUMS.txt) 校验下载文件。

All eight archives include mihomo v1.19.34. Standalone Windows executables may download the core on first use. Verify downloads against `SHA256SUMS.txt`.

| Platform | x86-64 | ARM64 |
| --- | --- | --- |
| Windows | `ProxyBox-windows-amd64.zip` | `ProxyBox-windows-arm64.zip` |
| macOS | `ProxyBox-darwin-amd64.zip` | `ProxyBox-darwin-arm64.zip` |
| Linux Desktop | `ProxyBox-linux-amd64.tar.gz` | `ProxyBox-linux-arm64.tar.gz` |
| Linux Server | `ProxyBox-server-linux-amd64.tar.gz` | `ProxyBox-server-linux-arm64.tar.gz` |

macOS 使用临时签名，未经 Apple 公证。Linux 桌面版需要 WebKitGTK 4.1 和 GTK 3，无图形界面的主机请选择 Server 包。

macOS builds are ad hoc signed and have no notarization. Linux desktop builds require WebKitGTK 4.1 and GTK 3. Choose Server for a headless host.

[完整变更 · Full changelog](https://github.com/zhaoyangplus/proxy-box/compare/v3.0.4...v3.0.5)
