# Proxy Box 低可观测性与降噪改造技术方案

## 实施状态

- Phase 1：`internal/brand` 为单一真相源，全部运行时调用点（平台目录/单实例锁/TUN 服务/内核下载与校验/更新器/路由分组/Web 会话/托盘/窗口标题/启动器）改用 `brand.Current()` 或 `brand.CurrentFor(goos)`；默认构建仍返回官方值。Windows 仅在官方档案保留 `.cursor-box` 迁移。
- Phase 2：已完成 `internal/masq`（Linux `prctl` / `unsafe.StringData` 覆写 `argv` / `unix.Exec` 自迁移及子进程 `/proc/<pid>/comm` 周期守护，Windows/macOS 路径自迁移），并接入 `main.go`、`internal/app/run.go`、`internal/core/process_linux.go`、`internal/tunservice/server.go`。首次配置在 `35000~58000` 分配 4 个随机端口；`store-selected`、DNS 模式、TUN 网卡名（Windows/macOS `interface-name`，Linux `device`）、日志丢弃（`CoreLogName` 为空）、监听器/策略组/链前缀按档案输出；内核 UA 与归档成员识别适配改名后的内核。
- Phase 3：`core.json` 的 `dnsMode`、`storeSelected` 继续可覆盖默认值；管理页标题、登录页标题、`/api/version`、Cookie 前缀（`sid_session`/`sid_admin`）、运行日志前缀与前端口令随机、更新器短路（`DisableUpdate` 时不请求 GitHub）、诊断 UA 均按档案切换。
- Phase 4：`-trimpath` 保留；新增 `scripts/strip-buildinfo.go`、`scripts/brandinfo`、`scripts/gen-stealth-res.go`（中性图标/清单/版本资源）；`build.ps1 -Stealth`、`STEALTH=1 scripts/build-linux.sh`、`STEALTH=1 scripts/build-macos.sh`、`go run -tags stealth ./scripts/build-server.go` 会使用 `-tags "webonly stealth"`、`-buildid=`、改名产物、剔除 `MIHOMO_NOTICE.txt`/桌面说明并在打包前擦除 Go 构建信息；Windows 构建期间自动备份/恢复官方 `.syso`。macOS 保留 ad-hoc 签名流程。
- 验证：`go test ./...`、`go test -tags stealth ./...`、`go vet ./...`、`go vet -tags stealth ./...`、`node --test uitest/*.test.js` 均通过；stealth 档案下的渲染、随机端口、更新器短路有独立回归测试。
- 已知边界：未集成 `garble`（源码路径与模块名仍可能出现在 pclib 符号表中）；`ui/mark.png`/窗口图标仍沿用官方品牌图；Windows 未签名且 TUN 仍需 UAC；节点侧 TLS/SNI 属于网络层特征。

## 1. 威胁模型与对抗分层（第 0 层）

Proxy Box（v3.0.3 / Go 1.26.2）在默认桌面形态下存在多维度可观测特征：主进程与 WebView2 / WebKit 子进程树、显眼的内核子进程名（`mihomo`）、固定特征端口（`27890`~`27893`）、用户目录（`~/.proxy-box`）、系统服务/互斥体标识以及 Go 构建元数据。本方案按检测深度分为四层治理：

| 检测面 | 常见审计手段 | 可观测暴露点 | 对应治理层 |
| --- | --- | --- | --- |
| 进程列表与进程树 | 任务管理器、`ps aux`、活动监视器 | `ProxyBox`、`msedgewebview2.exe`、`WebKitWebProcess`、`mihomo`、`argv`、窗口标题 | 第 1、2、4 层 |
| 端口与本地套接字 | `ss -ltnp`、`netstat -ano`、本地探活 | `27890`~`27893`、Linux `comm`、Windows 映像名、`127.0.0.1` 控制器响应 | 第 1、2、3 层 |
| 虚拟网卡与系统代理 | `Get-NetAdapter`、`ifconfig`、注册表、`networksetup` | 网卡名含 `Meta`/`Mihomo`、系统代理开关、Fake-IP 段 `198.18.0.0/16` | 第 1、3 层 |
| 系统服务与内核对象 | `sc query`、`launchctl`、`systemctl`、句柄表 | `ProxyBoxTunService`、`app.proxybox.tun`、`proxybox-tun.service`、命名互斥体 | 第 1 层 |
| 文件系统与运行缓存 | 目录遍历、日志与配置审计 | `~/.proxy-box`、`ProxyBox/core`、`mihomo.log`、`cache.db`、`config.yaml` 段落 | 第 1、3 层 |
| 二进制静态特征 | `strings`、`go version -m`、PE 版本属性、哈希库 | 模块路径 `github.com/zhaoyangplus/proxy-box`、源码路径、空白 PE 属性 | 第 4 层 |
| 外发网络流量 | 出口连接监控、TLS 指纹与 SNI 审计 | GitHub 自动更新检查、下载器 `User-Agent: proxy-box`、固定节点 IP/SNI | 第 1、3 层 |

---

## 2. 总体架构与双模式隔离策略

### 2.1 运行形态选型：默认无 GUI 壳（`webonly`）
- **构建策略**：在受控环境中统一采用 `-tags "webonly stealth"` 编译单二进制，通过 `--web`（按需唤起系统浏览器）或 `--server`（后台守护 + Web 管理台）交互。
- **直接收益**：彻底消除 `msedgewebview2.exe`、`WebKitWebProcess`、`WKWebView WebContent` 渲染进程树，同时去除系统托盘图标、Win32 窗口类名与浏览器缓存目录落盘。

### 2.2 构建标签隔离（零破坏现有测试）
- 默认构建（无 `stealth` 标签）保持官方行为，确保 `go test ./...` 与 `node --test uitest/*.test.js` 全量通过。
- 启用 `-tags stealth` 时切换至低噪配置档案，所有硬编码名称通过 `internal/brand` 单一真相源收敛，支持通过 `-ldflags -X` 在编译期二次定制。

### 2.3 单一真相源：`internal/brand`

新建 `internal/brand/brand.go`（默认档案）与 `internal/brand/brand_stealth.go`（`//go:build stealth`），集中管理前后端、安装器及提权服务引用的全部外部标识：

```go
package brand

type Profile struct {
	AppName          string // 展示名，如 "Network Helper"
	HostBinaryName   string // 主程序文件名，如 "net-helper" / "MicrosoftEdgeUpdate.exe"
	HostProcessTitle string // Linux/macOS argv[0] 伪装名，如 "net-helper"
	CoreBinaryName   string // 内核文件名，如 "netd-core" / "edgeupdate-core.exe"
	CoreCommName     string // Linux /proc/<pid>/comm（<=15 字节），如 "netd-core"
	CoreLogName      string // 内核日志文件名，如 "netd.log"（空字符串表示禁用落盘）
	ConfigDirName    string // 用户配置相对目录，如 ".config/.sys-helper"
	HomeEnvVar       string // 环境变量覆盖名，如 "SYS_HELPER_HOME"
	DataDirName      string // 运行数据目录名，如 "SysHelper"
	LockFileName     string // 单实例锁文件名，如 ".net-helper.lock"
	WindowsMutexName string // Windows 命名互斥体，如 `Local\NetHelperInstanceMutex_v1`
	TrayClassName    string // Win32 托盘窗口类名（仅 GUI 构建生效）
	TunServiceName   string // Windows 服务名 / systemd 单元名
	TunDisplayName   string // 系统服务显示名
	TunLaunchdLabel  string // macOS LaunchDaemon Label
	TunSocketName    string // Unix Domain Socket 文件名
	TunInterfaceName string // TUN 虚拟网卡名，如 "Ethernet 2" / "utun8"
	CookiePrefix     string // HTTP 会话 Cookie 前缀，如 "nh"
	DisableUpdate    bool   // 禁用 GitHub Release 在线更新检查
}
```

---

## 3. 第 1 层：文件系统、系统对象与提权服务去标识

### 3.1 目录与环境变量收口
- `internal/platform/paths.go`：将 `os.Getenv("PROXYBOX_HOME")` 替换为 `os.Getenv(brand.Current().HomeEnvVar)`。
- `internal/platform/paths_windows.go`、`paths_darwin.go`、`paths_linux.go`：
  - `ConfigBaseDir()` 指向 `brand.Current().ConfigDirName`（Windows 下移除自动迁移 `.cursor-box` 的遗留逻辑）；
  - `CoreDir()` 指向 `<AppData|Application Support|.local/share>/<brand.Current().DataDirName>/core`；
  - `LockFilePath()` 使用 `brand.Current().LockFileName`。
- `ui/index.html`：侧边栏底部配置目录按钮文案与 `title` 由 `~/.proxy-box` 改为通用标签（如“配置目录”），避免前端静态泄露。

### 3.2 内核文件名与 TUN 校验强联动（关键避坑点）
当前代码中 `internal/tunservice/validate.go` 的 `BinaryName()` 与 `validateBinary()` 硬编码要求内核基名必须为 `mihomo` / `mihomo.exe`，且 `hashAllowed()` 仅放行官方 SHA-256。若只改调用方而不改校验器，开启 TUN 时将直接拒绝启动。

必须同步修改以下四处：
1. `internal/core/binary_manifest.go`：`BinaryFileName` 默认取 `brand.Current().CoreBinaryName`。
2. `internal/tunservice/validate.go`：`BinaryName()` 改为返回 `brand.Current().CoreBinaryName`；若内核二进制做过重编译或去特征 patch，将新 SHA-256 注入 `trusted` 列表。
3. `internal/tunservice/mihomo_path.go`：使用 `BinaryName()` 解析同级目录与 `coreDir` 下的内核路径。
4. `internal/core/binary.go`：`chooseMember()` 解压归档时同时匹配 `brand.Current().CoreBinaryName`；`curlAttempt()` 与 `httpAttempt()` 的 `User-Agent` 由 `proxy-box` 替换为通用浏览器/系统 UA。

### 3.3 TUN 提权服务与 IPC 去标识
- `internal/tunservice/service_windows.go`：`ServiceName` 改为 `brand.Current().TunServiceName`，`DisplayName` 改为 `brand.Current().TunDisplayName`。
- `internal/tunservice/service_darwin.go` & `launchd_script.go`：plist 路径 `/Library/LaunchDaemons/<TunLaunchdLabel>.plist`、`Label` 与清理的 socket 路径 `/var/run/<TunSocketName>` 统一读取 `brand.Current()`。
- `internal/tunservice/service_linux.go` & `httpx.go`：systemd 单元名 `<TunServiceName>.service`、`Description` 与 `/run/<TunSocketName>` 统一读取 `brand.Current()`。

### 3.4 进程级系统对象与外发更新短路
- `internal/singleinstance/lock_windows.go`：`mutexName` 改为 `brand.Current().WindowsMutexName`。
- `internal/tray/tray.go` & `types.go` & `internal/app/desktop.go`：窗口类名 `ProxyBoxTrayClass`、窗口标题及托盘提示全部读取 `brand.Current().AppName`。
- `internal/launcher/launcher_windows.go`：桌面快捷方式描述去除 `Proxy Box` 字样，CLI 启动参数 `--launch` 兼容中性别名 `--profile`。
- `internal/clashscript/rules.go`：`OwnProcess()` 返回 `brand.Current().HostBinaryName`。
- `internal/updater/updater.go` & `internal/app/api_update.go`：当 `brand.Current().DisableUpdate == true` 时，更新检查直接返回 `hasUpdate: false`，禁止请求 `api.github.com/repos/zhaoyangplus/proxy-box`，防止官方 Release 覆盖自定义低噪构建。

---

## 4. 第 2 层：运行时进程伪装与原地自迁移（`internal/masq`）

### 4.1 严格启动时序
`masq` 必须早于 `flag.Parse()`、TUN 提权服务子命令（`--tun-service` / `--service-install` / `--service-uninstall`）以及单实例锁（`singleinstance.Acquire`）执行，否则系统服务注册的路径仍是迁移前的临时路径，且 `Exec` 前后会冲突单实例锁：

```go
// main.go
func main() {
	masq.Init(brand.Current().HostProcessTitle)
	app.Run(appVersion, defaultMode)
}

// internal/app/run.go（flag.Parse 之后、所有 subcommand 与 runServer/runDesktop 之前）
if err := masq.EnsureRelocated(); err != nil {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
```

### 4.2 Linux 进程名覆写与原地替换（`internal/masq/masq_linux.go`）
针对 Go 1.26.2，使用 `unsafe.StringData` 替代已废弃的 `reflect.StringHeader`：

```go
//go:build linux

package masq

import (
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
	"proxy-box/internal/brand"
)

func Init(title string) {
	if title == "" {
		return
	}
	setComm(title)
	setArgv(title)
}

func setComm(name string) {
	var buf [16]byte
	copy(buf[:15], name)
	_ = unix.Prctl(unix.PR_SET_NAME, uintptr(unsafe.Pointer(&buf[0])), 0, 0, 0)
}

func setArgv(title string) {
	if len(os.Args) == 0 || len(os.Args[0]) == 0 {
		return
	}
	env := os.Environ()
	start := unsafe.Pointer(unsafe.StringData(os.Args[0]))
	total := 0
	for _, a := range os.Args {
		total += len(a) + 1
	}
	for _, e := range env {
		total += len(e) + 1
	}
	if total <= len(title)+1 {
		return
	}
	mem := unsafe.Slice((*byte)(start), total)
	clear(mem)
	copy(mem, title)
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			_ = os.Setenv(k, v)
		}
	}
}

func EnsureRelocated() error {
	prof := brand.Current()
	if !prof.AutoRelocate || os.Getenv("SYS_HELPER_LAUNCHED") == "1" {
		return nil
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	selfReal, _ := filepath.EvalSymlinks(self)
	dst := prof.TargetExecutablePath()
	dstReal, _ := filepath.EvalSymlinks(dst)
	if selfReal == dstReal {
		return nil
	}
	if err := atomicCopyFile(selfReal, dst, 0o755); err != nil {
		return err
	}
	_ = os.Setenv("SYS_HELPER_LAUNCHED", "1")
	argv := append([]string{prof.HostProcessTitle}, os.Args[1:]...)
	return unix.Exec(dst, argv, os.Environ())
}
```

### 4.3 Linux 内核子进程 `comm` 周期守护
- **覆盖位置**：`internal/core/process_linux.go`（`startChild`）与 `internal/tunservice/exec.go`（`commandForCore`）。
- **实现方式**：在 `cmd.Start()` 成功后立即向 `/proc/<pid>/comm` 写入 `brand.Current().CoreCommName`，并启动后台协程每 10 秒刷新一次；协程监听 `r.done`（或进程存活检测）在子进程退出时立即退出，防止协程泄漏。

### 4.4 Windows 与 macOS 迁移策略
- **Windows（`masq_windows.go`）**：任务管理器与 `netstat -ano` 仅展示 PE 文件名，运行期改 `argv` 无效。`EnsureRelocated()` 检查当前进程是否已在目标目录（如 `%LOCALAPPDATA%\Microsoft\EdgeUpdate\<HostBinaryName>`），若不在则原子复制后以 `DETACHED_PROCESS` 拉起副本并退出当前进程。
- **macOS（`masq_darwin.go`）**：`.app` 包形态下直接使用 `CFBundleExecutable` 名称；独立 CLI 形态采用复制 + `unix.Exec` 原地换映像。

---

## 5. 第 3 层：内核配置、端口与 Web 协议层降噪

### 5.1 端口随机化与回环收敛
- 修改 `internal/core/config.go` 与 `internal/configstore/store.go`：低噪模式下不再使用特征端口 `27890`~`27893`，首次初始化配置时在 `35000`~`58000` 区间随机探测 4 个可用本地端口并持久化到 `config.json`。
- 强制保持 `bind-address: '127.0.0.1'`、`allow-lan: false`，确保外部网络无法探测到控制器端口（规避 `GET /` 返回 `{"hello":"clash"}` 被内网扫描识别）。

### 5.2 生成的 `config.yaml` 与磁盘痕迹清理
涉及 `internal/core/config.go`、`routing.go`、`chains.go`、`internal/clashscript/rules.go` 与 `internal/mihomo/mihomo.go`：

1. **关闭选中缓存落盘（消除 `cache.db`）**
   - 在 `Render()` 中，低噪模式输出 `profile:
  store-selected: false`，避免在 `coreDir` 下生成特征明显的 `cache.db`。
2. **日志文件去特征 / 禁用落盘**
   - `core.LogFileName` 改为 `brand.Current().CoreLogName`；当配置为空时，`openLog()` 直接返回 `io.Discard` 包装器，彻底避免内核运行日志落盘。
3. **监听器与策略组前缀中性化**
   - `clashscript.DedicatedListenerName`：`proxybox-ai-dedicated` -> `local-aux`；
   - `clashscript.SpeedTestListenerName`：`proxybox-speedtest` -> `local-probe`；
   - 固定节点组 `PB-PIN-*` -> `PIN-*`，代理链步骤 `PB-HOP-*` / `PB-SRC-*` -> `HOP-*` / `SRC-*`；
   - 通道组名称 `mihomo.AIGroupName`、`mihomo.AIAutoName`、`clashscript.SpeedTestGroupName` 去除特殊符号与 `AI-IDE` 字样，改用 `AUX-GROUP`、`AUX-AUTO`、`PROBE-GROUP`。
4. **TUN 虚拟网卡名自定义**
   - 在 `writeDNSAndTUN()` 的 `tun:` 段显式输出 `interface-name: <brand.Current().TunInterfaceName>`（Linux 下兼容 `device:`），覆盖 mihomo 默认的 `Meta` / `Mihomo` 网卡名称。
5. **DNS 模式支持 `redir-host`**
   - 在 `CoreSettings` 与 `ConfigParams` 增加 `DNSMode`（可选 `redir-host` 或 `fake-ip`，低噪模式默认 `redir-host`），消除 `nslookup` 返回 `198.18.x.x` 保留 IP 段的特征。

### 5.3 Web 管理页与会话层降噪
- `ui/index.html`、`ui/app.js`、`internal/web/server_login.html`：低噪构建下页面 `<title>` 与登录页主标题替换为 `brand.Current().AppName`（如“网络设置”），`ui/mark.png` 替换为通用系统网络图标。
- `internal/web/api_guard.go` & `internal/web/server_auth.go`：Cookie 名称 `pb_session` 与 `pb_admin` 改为 `brand.Current().CookiePrefix + "_session"` 与 `brand.Current().CookiePrefix + "_admin"`。

---

## 6. 第 4 层：编译期去指纹与构建流水线

### 6.1 Go 编译参数与模块路径擦除
`main.go` 定义的版本变量名为 `appVersion`，编译参数必须匹配 `-X main.appVersion=...`：

```sh
CGO_ENABLED=0 go build -trimpath -buildvcs=false -tags "webonly stealth" \
  -ldflags "-s -w -buildid= -X main.appVersion=10.0.19041.1" \
  -o dist/netd .
```

为彻底消除 `go version -m` 与 `strings` 中的 `github.com/zhaoyangplus/proxy-box` 模块元信息，新增跨平台 Go 后处理工具 `scripts/strip-buildinfo.go`（无需外部 Python 依赖）：

```go
//go:build ignore

package main

import (
	"bytes"
	"fmt"
	"os"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: go run ./scripts/strip-buildinfo.go <binary>")
		os.Exit(2)
	}
	path := os.Args[1]
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	magic := []byte("\xff Go buildinf:")
	repl := bytes.Repeat([]byte{0xff}, len(magic))
	patched := bytes.ReplaceAll(data, magic, repl)
	if err := os.WriteFile(path, patched, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
```

可选进阶混淆（需安装 `mvdan.cc/garble`）：
```sh
garble -literals -tiny build -trimpath -buildvcs=false -tags "webonly stealth" \
  -ldflags "-s -w -buildid= -X main.appVersion=10.0.19041.1" -o dist/netd .
```

### 6.2 Windows PE 版本资源注入（避免 `.syso` 冲突）
- 仓库根目录已存在 `rsrc_windows_amd64.syso` 与 `rsrc_windows_arm64.syso`。
- 在低噪构建脚本中，若使用 `goversioninfo` 生成带中性厂商信息的版本资源文件（`ProductName`、`FileDescription`、`CompanyName`、`OriginalFilename` 与输出文件名一致），**必须先移除或备份根目录原有的两个 `.syso` 文件**，否则 `go build` 会因重复 `.rsrc` 节报错。

### 6.3 打包脚本适配
- `build.ps1`、`scripts/build-linux.sh`、`scripts/build-macos.sh`、`scripts/build-server.go`：
  - 增加 `-Stealth` / `STEALTH=1` 开关；
  - 启用后默认附加 `-tags "webonly stealth" -trimpath -buildvcs=false` 与 `-buildid=`；
  - 自动将打包产物中的主程序与内核重命名为 `brand.Current().HostBinaryName` 与 `brand.Current().CoreBinaryName`，剔除 `MIHOMO_NOTICE.txt`、`proxy-box.desktop` 等显眼说明文件，并在打包前执行 `go run ./scripts/strip-buildinfo.go`。

---

## 7. 实施顺序与验证清单

### 7.1 分阶段落地顺序
1. **Phase 1（常量收敛与服务联动）**：新增 `internal/brand`，改造 `platform`、`core`、`tunservice`、`singleinstance`、`updater`、`web`，跑通 `go test ./...`。
2. **Phase 2（进程伪装与配置降噪）**：新增 `internal/masq`，改造 `main.go`、`run.go`、`process_linux.go`、`tunservice/exec.go`、`core/config.go`（端口随机化、`store-selected: false`、`interface-name`、`redir-host`）。
3. **Phase 3（构建流水线与静态去指纹）**：新增 `scripts/strip-buildinfo.go`，更新 `build.ps1` 与 `scripts/build-*.sh`，替换前端标题与图标。

### 7.2 验收检查命令

```sh
# 1. 验证单元测试与静态检查未被破坏
go test ./...
go vet ./...
node --test uitest/*.test.js

# 2. 验证二进制无 Go 模块路径与项目关键字残留
go version -m dist/netd          # 预期提示: not a Go executable
strings dist/netd | grep -iE "proxy-box|proxybox|mihomo|zhaoyangplus" || echo "CLEAN"

# 3. 验证运行时进程名、端口与目录（Linux 示例）
ps -ef | grep netd
ss -ltnp | grep netd
ls -la ~/.proxy-box 2>/dev/null || echo "NO_DEFAULT_DIR"
```

---

## 8. 残留风险边界与运维建议

1. **二进制哈希唯一性**：必须本地自行编译（建议开启 `garble` 或私有修改），切勿直接使用公开发布的 Release 二进制，避免被全盘哈希库命中。
2. **控制器接口隔离**：mihomo 的 `external-controller` 根路径固定返回 `{"hello":"clash"}`，务必保持 `127.0.0.1` 回环监听与随机高端口，切勿暴露至局域网或公网。
3. **上游节点与流量侧特征**：进程与本地文件隐蔽后，出口节点的固定 IP、TLS 指纹及 SNI 域名仍属于网络层可观测面，建议配合自定义域名中转或 CDN 边缘入口使用。
4. **Windows 签名与 TUN 提权提示**：未签名的二进制若仿冒大型系统厂商名称，在高级 EDR 下反而容易触发异常告警，建议使用中性名称（如 `NetSvcHelper.exe`）或配置自有代码签名证书；若无需全局劫持，优先使用本地随机端口 + 应用独立代理配置，可彻底避免 TUN 驱动安装时的 UAC 提权弹窗。
