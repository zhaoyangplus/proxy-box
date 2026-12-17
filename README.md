<p align="center">
  <img src="ui/mark.png" width="88" alt="Proxy Box">
</p>
<h1 align="center">Proxy Box</h1>
<p align="center">简体中文 · <a href="README.en.md">English</a></p>

**在 Windows、macOS 和 Linux 上，为不同应用和网站选择各自的网络出口。** 浏览器走日常代理，开发工具走专属通道，某个网站还可以固定使用一个节点。打开实时连接，就能看到每条连接命中了哪条规则。

[下载 v3.0.3](https://github.com/zhaoyangplus/proxy-box/releases/tag/v3.0.3) · [最新版本](https://github.com/zhaoyangplus/proxy-box/releases/latest) · [Linux 服务器版](#linux-服务器版) · [快速开始](#快速开始) · [常见问题](#常见问题) · [反馈问题](https://github.com/zhaoyangplus/proxy-box/issues)

**版本说明**　正式版从 `main` 发布，`feat/stealth-app` 单独维护可选的隐私功能。下方 v3.0.3 下载包尚未包含以下两项功能。

- **[链式代理](#链式代理)**　将 2～4 个节点串成一条链路，可用于日常代理、专属通道，也可单独分配给某个应用或网站。
- **[隐私模式](design/stealth-denoising-plan.md)**　保留 `stealth` 构建标签，以 Proxy Box Privacy 发布。官方 mihomo 编入主程序，首次启动离线验证和提取，不联网下载；默认不保存内核日志，不发起计划订阅刷新、后台 Geo 下载或自动探测。应用或网站可设为「仅走代理（失败即拒绝）」：进入代理并匹配的流量不会回退直连。它不是整机断网开关，也不隐藏节点 IP/SNI。独立隐私版以预发布单独发布，不进入 `main`，也不影响标准版的更新检查：[下载 Privacy v3.0.3.1](https://github.com/zhaoyangplus/proxy-box/releases/tag/privacy-v3.0.3.1)。

![总览中的双通道节点、实时流量曲线和路由模式](docs/images/overview.png)

> 截图使用演示数据。Proxy Box 自带代理内核，节点和订阅需自行准备。

## 桌面版下载安装

按系统和处理器选择 **v3.0.3 压缩包**。六个压缩包都包含 [mihomo v1.19.34](https://github.com/MetaCubeX/mihomo)，无需另装代理客户端。下载后可对照 [SHA256SUMS.txt](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/SHA256SUMS.txt) 校验。

| 系统 | Intel / AMD | ARM |
| --- | --- | --- |
| Windows | [x64 · zip](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-windows-amd64.zip) | [ARM64 · zip](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-windows-arm64.zip) |
| macOS | [Intel · zip](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-darwin-amd64.zip) | [Apple Silicon · zip](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-darwin-arm64.zip) |
| Linux | [x86-64 · tar.gz](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-linux-amd64.tar.gz) | [ARM64 · tar.gz](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-linux-arm64.tar.gz) |

- **Windows** 解压整个目录，运行对应架构的 `ProxyBox-windows-*.exe`。桌面窗口使用 WebView2。发布页单独列出的 EXE 不含内核，首次使用时可能需要联网下载。
- **macOS** 解压后将 `ProxyBox.app` 移到「应用程序」。应用使用临时签名，未经 Apple 公证。若首次打开受阻，请先核实下载来源和校验值，再到「系统设置 → 隐私与安全性」允许打开。
- **Linux** 解压并进入程序目录，运行 `./ProxyBox`。桌面窗口依赖 WebKitGTK 4.1 和 GTK 3。在 Ubuntu 24.04 上可用 `sudo apt install libwebkit2gtk-4.1-0 libgtk-3-0` 安装。桌面快捷方式的配置见包内 `INSTALL.txt`。

## Linux 服务器版

服务器没有图形桌面时，使用 **Proxy Box Server**。两个 v3.0.3 服务器包均已内置 mihomo，无需编译或安装 GTK、WebKit。

[Linux x86-64 (amd64)](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-server-linux-amd64.tar.gz) · [Linux ARM64](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-server-linux-arm64.tar.gz) · [SHA256SUMS-server.txt](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/SHA256SUMS-server.txt)

**1. 在服务器上解压并启动**

运行 `uname -m` 查看架构。`x86_64` 选 amd64，`aarch64` 选 ARM64。把对应压缩包和 `SHA256SUMS-server.txt` 放到服务器的同一目录，在该目录用普通用户运行以下命令。ARM64 用户将第一行改为 `arch=arm64`。

```sh
arch=amd64
pkg="ProxyBox-server-linux-${arch}"
sha256sum --check --ignore-missing SHA256SUMS-server.txt &&
  tar -xzf "$pkg.tar.gz" &&
  cd "$pkg" &&
  ./ProxyBox-server
```

保留这个终端。首次启动会生成管理密码，默认只监听服务器的 `127.0.0.1:8787`。

**2. 在自己的电脑上连接**

另开一个终端，将 `user@server` 换成你的 SSH 用户名和服务器地址。此命令同时登录服务器并建立端口转发，无需对公网开放 8787 端口。

```sh
ssh -o ExitOnForwardFailure=yes -L 127.0.0.1:8787:127.0.0.1:8787 user@server
```

登录成功后，在这个 SSH 会话中运行 `cat ~/.proxy-box/server-password` 查看管理密码。保持连接，在自己电脑的浏览器打开 [http://127.0.0.1:8787](http://127.0.0.1:8787)，输入密码登录。

**3. 添加订阅并启动内核**

在「订阅管理」添加并更新订阅，然后在「总览」启动内核。这里管理的是服务器上的流量，SSH 隧道只转发管理页面。关闭浏览器不会停止服务，在第一个终端按 `Ctrl+C` 可停止服务。

[长期运行与 systemd 配置](docs/server.md#systemd-用户服务) · [HTTPS 与反向代理](docs/server.md#https-访问) · [密码与登录排查](docs/server.md#密码与服务管理)

## 快速开始

1. 打开 **订阅管理 → 添加订阅**，填入订阅地址，更新后确认节点数量。支持 Base64、明文 URI 和 Clash YAML。
2. 回到 **总览**，确认内核正在运行。分别为「日常代理」和「专属通道」点击 **智能优选**，也可以在「代理节点」中手动选择。
3. 选择 **规则分流**。希望浏览器跟随系统设置时，开启 **系统代理**。只想给某个客户端使用时，在客户端填写下表中的本机地址即可。
4. 发起一次新连接，在 **实时连接** 中搜索应用或域名，查看实际使用的节点。需要核对出口地区时，打开 **连接诊断**。

| 本机入口 | 默认地址 | 用途 |
| --- | --- | --- |
| 日常代理 | `127.0.0.1:27890` | 浏览器、系统代理和常规流量 |
| 专属通道 | `127.0.0.1:27892` | 指定应用及内置 AI 域名 |
| 控制接口 | `127.0.0.1:27891` | 本机内核管理，使用随机密钥 |
| 测速端口 | `127.0.0.1:27893` | 独立测试节点下载速度 |

## 让应用和网站走不同节点

在 **智能分流** 中按进程名或安装目录添加应用，或在「网站规则」中填写域名。每条规则都可以选择日常代理、专属通道、直连、指定节点或链式代理。

| 目标 | 设置方法 |
| --- | --- |
| 让编辑器的所有请求走专属通道 | 在「应用规则」找到编辑器，选择「专属」 |
| 只让 `api.example.com` 固定走一个节点 | 添加网站规则，选择「仅此域名」和「指定节点」 |
| 让 `example.org` 及其子域名直连 | 添加网站规则，选择「包含所有子域名」和「直连」 |

**应用规则优先于网站规则**，随后才是内置规则。例如，已指定专属通道的编辑器访问 `example.org` 时，仍会走专属通道。把应用恢复为「默认」，网站规则就能接管。网站之间优先匹配更具体的域名，同一域名优先精确匹配。日常端口保留局域网及程序自身的优先规则。

自定义规则只在规则分流模式下生效，请用新连接验证。固定节点按订阅和节点原名匹配。**若订阅停用或节点改名、被筛除，对应连接会被阻止**，请重新指定节点或恢复默认。

## 链式代理

1. 启动内核，在 **代理节点** 中选择「日常代理」或「专属通道」，点击 **新建链路**。
2. 先选入口和出口，按需点击 **添加中转**，最多可加两个中转节点。最后一跳决定目标网站看到的出口 IP。
3. 点击 **下一步 → 测试链路**，检查整条链路的连通性和延迟。
4. 点击 **保存并使用**，将当前通道切换到这条链路。若只想让某个应用或网站使用，点击 **保存**，再到「智能分流」为对应规则选择「链式代理」。

如果某一跳的节点缺失，使用该链路的连接会被阻止。可在「代理节点 → 我的链路」中替换缺失的节点，或恢复对应订阅。

## 查看流量和规则

点击总览曲线或按 `Ctrl+7`（macOS 用 `⌘7`）打开实时连接。可查看最近 60 秒的上下行曲线、按应用汇总流量、筛选通道。点开一条连接可以查看代理链，并直接为该域名创建网站规则。

![实时连接按应用和域名展示命中规则、节点与上下行流量](docs/images/connections.png)

这里只显示经过内核的连接。页面可见时约每秒采样一次，短连接可能漏采。「已结束」仅在当前窗口内存中保留最近 300 条采样记录。暂停刷新、切换页面或隐藏窗口会中断采样。

## 选择节点

日常代理更看重吞吐量，专属通道更看重稳定性。智能优选综合延迟、成功率、延迟波动和最近 30 分钟的测速记录评分。没有测速记录时使用中性值，后台不会自动下载测速文件。旗帜根据节点名称识别，真实出口以「连接诊断」为准。

![深色模式下按地区筛选节点并比较延迟与下载速度](docs/images/nodes.png)

<details>
<summary><strong>设置 → 智能选线</strong>　查看两条通道各自的默认值和范围</summary>

| 每条通道可单独设置 | 默认值 | 范围 |
| --- | --- | --- |
| 自动优选 | 开启 | 开关 |
| 自动延迟检测周期 | 3 分钟 | 1～60 分钟 |
| 智能优选周期 | 5 分钟 | 1～60 分钟 |
| 故障重试间隔 | 10 秒 | 5～60 秒 |
| 节点切换冷却 | 3 分钟 | 0～30 分钟 |
| 最低评分提升 | 5 分 | 0～30 分 |
| 尊重手动节点选择 | 开启 | 开关 |

- 保存即生效。关闭自动优选后仍按周期检测延迟，内核自动组仍可在组内切换。
- 冷却时间或最低评分提升设为 0 可取消对应限制。重试确认故障后，允许绕过这两项限制。
- 默认保留手动选择，即使故障也不会自动替换。切回自动组或主动执行智能优选即可解除锁定。
- 专属通道可额外测试前三名到 `api.openai.com` 的连通性。该测试默认关闭，不验证账号权限。

</details>

## 常见问题

**改了规则，为什么看不到应用流量？**

先确认已切到规则分流，并重新建立连接。不遵循系统代理的程序可手动设置代理地址，或在「智能分流」中开启可选的 TUN。首次启用需要系统授权。Windows 使用系统服务，macOS 使用 LaunchDaemon，Linux 优先授予内核网络权限，必要时使用 systemd 服务。

**端口冲突或测速流量过大怎么办？**

在「设置 → 端口分配」中选择四个不同的可用端口。应用更改会重启正在运行的内核，中断连接和测速。手动配置的客户端也需更新地址。单节点测速默认上限 10 MB，可选 5、10、25 MB 或无上限。无上限仍保留约 6 秒的采样窗口，批量测速可能消耗大量流量。

**升级后找不到应用路径或节点怎么办？**

v3.0.3 保留已有启动路径，应用出口统一在「智能分流」中配置。旧版自动优选偏好沿用到专属通道。若 macOS 或 Linux 旧版升级后订阅仍在但节点缺失，先更新订阅。TUN 服务若仍指向旧内核目录，请重新安装服务。

**订阅链接会显示在哪里？**

订阅卡片只显示协议、主机和端口。编辑订阅时，链接留空会保留原值。若要加密本地订阅和节点缓存，请在「订阅管理」开启「订阅保护」。开启后，复制完整链接需要再次验证密码，链接会进入系统剪贴板。

**数据存放在哪里？**

配置和备份默认放在 `~/.proxy-box`。设置 `PROXYBOX_HOME` 可直接指定配置目录。分享日志前请遮盖订阅地址、密钥和个人路径。

高级内核设置可在内核停止时编辑配置目录中的 `core.json`。启用 TUN 时，`"dnsMode": "redir-host"` 让 DNS 返回实际 IP 地址，缺省值为 `fake-ip`。`"storeSelected": false` 关闭 mihomo 对策略组选择的跨重启保存，缺省值为 `true`。下次启动内核时应用这些设置。 [DNS 配置](https://wiki.metacubex.one/config/dns/) · [缓存配置](https://wiki.metacubex.one/en/config/general/#cache)

| 系统 | 内核与地理数据 |
| --- | --- |
| Windows | `%LOCALAPPDATA%\ProxyBox\core` |
| macOS | `~/Library/Application Support/ProxyBox/core` |
| Linux | `${XDG_DATA_HOME:-~/.local/share}/proxy-box/core` |

## 代码导航

| 要修改的内容 | 入口 |
| --- | --- |
| 启动参数、桌面和服务器模式 | [main.go](main.go) → [internal/app/run.go](internal/app/run.go) |
| 本机 API、事件推送、访问控制 | [路由表](internal/app/http.go)、[事件](internal/app/events.go)、[会话与请求校验](internal/web/) |
| 内核运行、配置与分流 | [运行时](internal/app/runtime.go)、[配置存储](internal/configstore/)、[mihomo 配置生成](internal/core/) |
| 页面及共享组件 | [页面入口](ui/index.html)、[功能目录](ui/features/)、[公共资源](ui/shared/) |

Go 测试与实现放在同一个包中。前端各功能的页面、逻辑和样式放在同一目录，测试集中在 [uitest](uitest/)。增加前端资源时，检查 [加载顺序](ui/index.html) 和 [嵌入范围](ui/embed.go)。

## 从源码构建

使用 [go.mod](go.mod) 指定的 Go 版本和 Node.js 22 或更高版本。打包脚本读取 [VERSION](VERSION)，内核由[发布流程](.github/workflows/release.yml)单独下载并校验。

| 平台 | 在仓库根目录执行 |
| --- | --- |
| Windows | `.\build.ps1`，同时生成 amd64 和 arm64 |
| macOS | 在装有 Xcode 命令行工具的 Mac 上运行 `sh scripts/build-macos.sh` |
| Linux | 在对应架构上运行 `sh scripts/build-linux.sh amd64` 或 `sh scripts/build-linux.sh arm64` |

Linux 桌面构建需要 `libwebkit2gtk-4.1-dev`、`libgtk-3-dev`、`libgdk-pixbuf-2.0-dev`、`libdbus-1-dev` 和 `pkg-config`。只需要浏览器界面时，可用 `CGO_ENABLED=0 go build -tags webonly -o ProxyBox .` 编译，再运行 `./ProxyBox --web`。

提交前可运行以下检查。

```sh
go test ./...
go vet ./...
node --test uitest/*.test.js
```

## 致谢与链接

- [mihomo](https://github.com/MetaCubeX/mihomo) 提供代理内核，详见[第三方声明](assets/MIHOMO_NOTICE.txt)。
- 地区旗帜来自 [flag-icons](https://github.com/lipis/flag-icons)，使用 [MIT 许可](ui/flags/LICENSE.txt)。
- 友情链接 · [LINUX DO](https://linux.do)
