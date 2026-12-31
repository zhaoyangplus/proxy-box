#!/bin/sh
# PROXYBOX_DIST overrides the output directory. Default: <repo>/dist
# PROXYBOX_GIO=1 selects the Gio desktop preview.
set -eu

root=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
cd "$root"

if [ "$#" -eq 0 ]; then
  arches="amd64 arm64"
else
  arches=$*
fi

version=$(tr -d '[:space:]' < "$root/VERSION")
rest=${version#v}
if [ "$rest" = "$version" ]; then
  echo "VERSION must look like vMAJOR.MINOR.PATCH" >&2
  exit 1
fi
old_ifs=$IFS
IFS=.
set -- $rest
IFS=$old_ifs
if [ "$#" -ne 3 ]; then
  echo "VERSION must look like vMAJOR.MINOR.PATCH" >&2
  exit 1
fi
case $1$2$3 in
  *[!0-9]*)
    echo "VERSION must look like vMAJOR.MINOR.PATCH" >&2
    exit 1
    ;;
esac
if [ -z "$1" ] || [ -z "$2" ] || [ -z "$3" ]; then
  echo "VERSION must look like vMAJOR.MINOR.PATCH" >&2
  exit 1
fi

dist=${PROXYBOX_DIST:-$root/dist}
prefix=ProxyBox
if [ "${PROXYBOX_GIO:-}" = 1 ]; then
  prefix=ProxyBox-Gio
fi
mkdir -p "$dist"
if [ "$(uname -s)" != "Linux" ]; then
  echo "Linux native build needs a Linux host with the desktop build dependencies." >&2
  echo "On this host, build the browser fallback instead: CGO_ENABLED=0 go build -tags webonly ." >&2
  exit 1
fi
export CGO_ENABLED=1

hash_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1"
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1"
  fi
}

build_arch() {
  arch=$1
  case $arch in
    amd64|arm64) ;;
    *)
      echo "unsupported arch: $arch" >&2
      exit 1
      ;;
  esac
  stage=$(mktemp -d)
  pack=$stage/$prefix-linux-$arch
  mkdir -p "$pack"
  set --
  if [ "${PROXYBOX_GIO:-}" = 1 ]; then
    set -- -tags gio
  fi
  CGO_ENABLED=1 GOOS=linux GOARCH="$arch" go build "$@" -ldflags "-s -w -X main.appVersion=${version}" -o "$pack/ProxyBox" .
  chmod 755 "$pack/ProxyBox"
  mihomo_src=""
  if [ "$arch" = "amd64" ] && [ -n "${PROXYBOX_MIHOMO_AMD64:-}" ] && [ -f "${PROXYBOX_MIHOMO_AMD64}" ]; then
    mihomo_src=$PROXYBOX_MIHOMO_AMD64
  elif [ "$arch" = "arm64" ] && [ -n "${PROXYBOX_MIHOMO_ARM64:-}" ] && [ -f "${PROXYBOX_MIHOMO_ARM64}" ]; then
    mihomo_src=$PROXYBOX_MIHOMO_ARM64
  elif [ -f "$dist/mihomo-linux-$arch" ]; then
    mihomo_src=$dist/mihomo-linux-$arch
  elif [ -f "$root/dist/mihomo-linux-$arch" ]; then
    mihomo_src=$root/dist/mihomo-linux-$arch
  elif [ -n "${PROXYBOX_MIHOMO:-}" ] && [ -f "${PROXYBOX_MIHOMO}" ]; then
    mihomo_src=$PROXYBOX_MIHOMO
  elif [ -f "$root/dist/mihomo" ]; then
    mihomo_src=$root/dist/mihomo
  elif [ -f "$root/mihomo" ]; then
    mihomo_src=$root/mihomo
  fi
  if [ -n "$mihomo_src" ]; then
    cp "$mihomo_src" "$pack/mihomo"
    chmod 755 "$pack/mihomo"
    if [ -f "$root/assets/MIHOMO_NOTICE.txt" ]; then
      cp "$root/assets/MIHOMO_NOTICE.txt" "$pack/MIHOMO_NOTICE.txt"
    fi
  fi
  cp "$root/assets/icon-256.png" "$pack/proxy-box.png"
  cat > "$pack/proxy-box.desktop" <<'EOF'
[Desktop Entry]
Type=Application
Version=1.0
Name=Proxy Box
Comment=Local proxy workbench
Exec=ProxyBox
Icon=proxy-box.png
Terminal=false
Categories=Network;
StartupNotify=true
EOF
  if [ "${PROXYBOX_GIO:-}" = 1 ]; then
    cp "$root/internal/nativeui/fonts/OFL.txt" "$pack/FONT-OFL.txt"
    cat > "$pack/INSTALL.txt" <<'EOF'
安装 Proxy Box Gio 预览版（Linux）

1. 解压整个压缩包，在 X11 或 Wayland 桌面下运行 ./ProxyBox。
2. Ubuntu 24.04 如缺少运行库或中文字体，可安装以下软件包。
   sudo apt-get install libegl1 libgles2 libwayland-client0 libwayland-cursor0 libwayland-egl1 libx11-6 libx11-xcb1 libxcursor1 libxfixes3 libxkbcommon0 libxkbcommon-x11-0 fonts-noto-cjk
3. 如需完整网页界面，运行 ./ProxyBox --web。
4. 此预览版的 Linux 桌面不支持托盘驻留，关闭主窗口会退出程序。
5. 如需桌面快捷方式，将 proxy-box.desktop 中的 Exec 和 Icon 分别改为 ProxyBox 与 proxy-box.png 的绝对路径，再将该文件复制到 ~/.local/share/applications/。
EOF
  else
    cat > "$pack/INSTALL.txt" <<'EOF'
安装 Proxy Box（Linux）

1. 解压本压缩包。
2. 桌面窗口需要 WebKitGTK 4.1 和 GTK 3。
   Ubuntu 24.04 安装运行库：sudo apt-get install libwebkit2gtk-4.1-0 libgtk-3-0
3. chmod 755 ProxyBox
4. 运行 ./ProxyBox
5. 没有 WebKitGTK 时，用浏览器界面：./ProxyBox --web
6. 可选：把 proxy-box.desktop 和 proxy-box.png 放在同一目录，复制 desktop 文件到 ~/.local/share/applications/。
   把 Exec 改成 ProxyBox 的绝对路径，把 Icon 改成 proxy-box.png 的绝对路径。
EOF
  fi
  archive=$dist/$prefix-linux-$arch.tar.gz
  rm -f "$archive"
  tar -C "$stage" -czf "$archive" "$prefix-linux-$arch"
  rm -rf "$stage"
  hash_file "$archive"
}

for arch in $arches; do
  build_arch "$arch"
done
