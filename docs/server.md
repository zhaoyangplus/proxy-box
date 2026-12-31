# Proxy Box Server

[English](#english) · [简体中文](#运行服务器版)

## 运行服务器版

[下载 v3.0.5 服务器包并校验](https://github.com/zhaoyangplus/proxy-box/blob/v3.0.5/README.md#linux-服务器版)。请选择文件名以 `ProxyBox-server-linux-` 开头的压缩包。服务器版与桌面版共用 `SHA256SUMS.txt`，本版本的标签源码已包含服务器构建脚本。

服务器版不需要桌面环境、GTK 或 WebKit。请用独立的普通用户运行。管理页面可管理服务器上的订阅、内核、节点、分流、智能选线、测速和实时连接。关闭浏览器后服务继续运行。

在「实时连接」中可以查看默认规则和命中统计。连接样本与临时筛选只保存在当前浏览器页面，刷新或关闭页面后会清空。自动切换历史保存在服务器进程的内存中，重启服务后清空。桌面版的托盘空闲卸载机制不适用于服务器管理页面。

解压对应架构的 `ProxyBox-server-linux-amd64.tar.gz` 或 `ProxyBox-server-linux-arm64.tar.gz`，进入解压目录，保留 `mihomo` 与 `ProxyBox-server` 在同一目录。

```sh
./ProxyBox-server
```

首次启动自动生成随机管理密码，终端只显示文件路径。默认在服务器上通过 `cat ~/.proxy-box/server-password` 查看。设置 `PROXYBOX_HOME` 后，文件位于指定目录。请妥善保存密码，不要将它写在访问链接中。

**推荐使用 SSH 隧道。** 在自己的电脑执行下列命令，将 `user@server` 换成实际 SSH 登录地址。保持终端开启，在本机浏览器打开 [http://127.0.0.1:8787](http://127.0.0.1:8787) 并输入管理密码。

```sh
ssh -N -L 127.0.0.1:8787:127.0.0.1:8787 user@server
```

首次使用时添加自己的订阅，再在「总览」启动内核。应用规则匹配服务器进程。管理页面不会接管浏览器所在电脑的网络。代理端口和 mihomo 控制接口仅监听服务器回环地址。系统代理、TUN 服务安装、桌面应用启动和程序自更新在此模式下不可用。请勿与桌面版共用运行中的配置或内核目录。

## HTTPS 访问

任选一种方式。`--origin` 表示浏览器地址栏里的完整来源，包含协议、主机名和非默认端口，部署在根路径。仅更改 HTTP 监听地址不能开启远程访问。

**已有反向代理**，让 Proxy Box 在同一主机上仅监听回环地址，使用 HTTPS 在代理端终止 TLS。

```sh
./ProxyBox-server --listen 127.0.0.1:8787 --origin https://box.example.com
```

例如，在现有的 HTTPS Nginx 虚拟主机中配置以下转发。保留原始 Host 和 Origin，关闭缓冲以便实时事件及时送达。

```nginx
location / {
    proxy_pass http://127.0.0.1:8787;
    proxy_set_header Host $http_host;
    proxy_buffering off;
    proxy_read_timeout 90s;
}
```

**直接提供 HTTPS**，使用浏览器信任且与域名匹配的证书和私钥。下例中的域名与文件路径需替换为实际值。建议仅允许可信网络访问管理端口。

```sh
./ProxyBox-server --listen 0.0.0.0:8787 --origin https://box.example.com:8787 \
  --tls-cert /path/to/fullchain.pem --tls-key /path/to/privkey.pem
```

### 密码与服务管理

- `--password-file /path/to/password` 可指定已有的单行密码文件，限制为 16～512 字节。Linux 上请设为 `chmod 600`，并确保运行用户可以读取。更换密码后需重启服务。
- 单个管理密码允许多台设备各自登录。每次登录有效期 12 小时。点击侧栏或「设置」中的「退出登录」只撤销当前会话，重启服务将撤销所有会话。
- 如果看到 403，核对浏览器实际的协议、主机与端口是否匹配配置，例如 `localhost` 和 `127.0.0.1` 是两个不同的地址。
- 默认配置目录为 `~/.proxy-box`，Linux 内核与地理数据目录为 `${XDG_DATA_HOME:-~/.local/share}/proxy-box/core`。使用 `Ctrl+C` 或 `SIGTERM` 停止服务，保留之前的内核启动偏好。

### systemd 用户服务

将解压目录放到 `~/proxy-box-server`，把下列内容保存为 `~/.config/systemd/user/proxy-box.service`。示例使用默认 SSH 隧道方案。

```ini
[Unit]
Description=Proxy Box Server

[Service]
ExecStart=%h/proxy-box-server/ProxyBox-server
Restart=on-failure
RestartSec=5
UMask=0077
NoNewPrivileges=yes

[Install]
WantedBy=default.target
```

```sh
systemctl --user daemon-reload
systemctl --user enable --now proxy-box
journalctl --user -u proxy-box -n 30
```

如需退出 SSH 后仍运行用户服务，可由管理员为该用户启用 `loginctl enable-linger 用户名`。

### 从源码构建

以下命令仅适用于包含 `scripts/build-server.go` 的源码版本。在仓库根目录运行。将两个命令中的 `amd64` 同时换为 `arm64` 即可构建 ARM64 包。打包会核对内核的 SHA-256。

```sh
go run ./scripts/fetch-mihomo.go linux amd64 dist/mihomo-linux-amd64
go run ./scripts/build-server.go amd64
```

支持服务器模式的完整构建也可使用 `./ProxyBox --server`。原有的 `--web` 仍用于打开本机浏览器。

## English

[Download and verify the v3.0.5 server package](https://github.com/zhaoyangplus/proxy-box/blob/v3.0.5/README.en.md#linux-server). Choose an archive starting with `ProxyBox-server-linux-`. Server and desktop builds share one `SHA256SUMS.txt`. The tagged source includes the server build script.

Run the extracted `./ProxyBox-server` as a dedicated, unprivileged user. Keep the bundled `mihomo` beside it. No desktop libraries are needed. Builds that include the server feature also accept `--server`. Use `--web` for the local desktop browser workflow.

Live connections shows default rule samples and rule hit counts. Reloading or closing the browser page clears its samples and temporary filters. Automatic switch history stays in the server process until you clear it or restart the service. The desktop tray idle timer does not apply to the browser dashboard.

1. Read the generated password on the server with `cat ~/.proxy-box/server-password`. If you set `PROXYBOX_HOME`, use that directory instead. The server logs the path only.
2. Run `ssh -N -L 127.0.0.1:8787:127.0.0.1:8787 user@server` on your computer. While connected, sign in at [http://127.0.0.1:8787](http://127.0.0.1:8787).
3. Add a subscription and start the core. The browser manages the server's nodes, routing, tests, settings and live connections. Closing the browser leaves the process running. App rules match server processes. Proxy and controller ports remain on loopback. Desktop actions, self-update and TUN installation are disabled.

For an HTTPS reverse proxy on the same host, set `--origin https://box.example.com` and retain the default loopback listener. Serve at the origin root, preserve Host and Origin, and disable response buffering for events. For direct remote access, set `--listen 0.0.0.0:8787 --origin https://box.example.com:8787 --tls-cert /path/to/fullchain.pem --tls-key /path/to/privkey.pem`. Restrict management access to trusted networks. If you receive HTTP 403, check the exact scheme, host and port.

Use `--password-file` for a private, single-line password file (16–512 bytes, mode 0600). Restart after changing the password. Sessions expire after 12 hours. Signing out revokes the current session. Restarting the server revokes all sessions. Use SIGTERM or Ctrl+C to stop gracefully. The [systemd example](#systemd-用户服务) uses a user service. The [build commands](#从源码构建) require a source checkout containing `scripts/build-server.go`.
