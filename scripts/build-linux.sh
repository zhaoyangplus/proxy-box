#!/bin/sh
# PROXYBOX_DIST overrides the output directory. Default: <repo>/dist
# STEALTH=1 selects the Privacy edition.
set -eu

root=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
cd "$root"

[ "$#" -ne 0 ] || set -- amd64 arm64

privacy=${STEALTH:-0}
if [ "${STEALTH_GARBLE:-0}" = "1" ] || { [ "$privacy" = "1" ] && [ -n "${GARBLE_BIN:-}" ]; }; then
  echo "STEALTH_GARBLE and GARBLE_BIN are no longer supported; use the standard Go builder." >&2
  exit 1
fi
if [ "$privacy" = "1" ] && [ -n "${STEALTH_VERSION:-}" ]; then
  echo "STEALTH_VERSION is no longer supported; the Privacy build version comes from PRIVACY_VERSION." >&2
  exit 1
fi
version_file=VERSION
version_pattern='^v[0-9]+\.[0-9]+\.[0-9]+$'
if [ "$privacy" = "1" ]; then
  version_file=PRIVACY_VERSION
  version_pattern='^v[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$'
fi
version=$(tr -d '\r\n' < "$root/$version_file")
if ! printf '%s\n' "$version" | LC_ALL=C grep -Eq "$version_pattern"; then
  echo "Invalid build version in $version_file" >&2
  exit 1
fi
if [ "$(uname -s)" != "Linux" ]; then
  echo "Linux desktop packages must be assembled on Linux (or WSL with a Linux output directory) to preserve executable modes." >&2
  echo "For cross-platform Linux server packaging, use scripts/build-server.go." >&2
  exit 1
fi

hash_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1"
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1"
  fi
}

host=ProxyBox
core_name=mihomo
if [ "$privacy" = "1" ]; then
  brandinfo=$(go run -tags stealth ./scripts/brandinfo linux)
  host=$(printf '%s\n' "$brandinfo" | sed -n 's/^host=//p')
  core_name=$(printf '%s\n' "$brandinfo" | sed -n 's/^core=//p')
  if [ "$host" != "ProxyBox-Privacy" ] || [ "$core_name" != "mihomo" ]; then
    echo "Unexpected Privacy identifiers in brandinfo for Linux" >&2
    exit 1
  fi
fi

dist=${PROXYBOX_DIST:-$root/dist}
mkdir -p "$dist"
dist=$(CDPATH= cd -- "$dist" && pwd)

build_arch() (
  arch=$1
  case $arch in
    amd64|arm64) ;;
    *)
      echo "unsupported arch: $arch" >&2
      exit 1
      ;;
  esac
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
  if [ "$privacy" = "1" ] && [ -z "$mihomo_src" ]; then
    echo "Privacy package requires the official mihomo for linux/$arch." >&2
    echo "Run: go run ./scripts/fetch-mihomo.go linux $arch \"$dist/mihomo-linux-$arch\"" >&2
    exit 1
  fi

  stage=$(mktemp -d "$dist/.proxybox-linux-XXXXXX")
  trap 'rm -rf "$stage"' 0
  name=$host-linux-$arch
  pack=$stage/$name
  mkdir -p "$pack"
  if [ "$privacy" != "1" ] && [ -n "$mihomo_src" ]; then
    cp "$mihomo_src" "$pack/$core_name"
    chmod 755 "$pack/$core_name"
    go run ./scripts/verify-core.go linux "$arch" "$pack/$core_name"
    cp "$root/assets/MIHOMO_NOTICE.txt" "$pack/MIHOMO_NOTICE.txt"
  fi
  if [ "$privacy" = "1" ]; then
    go run ./scripts/embed-mihomo.go build linux "$arch" "$mihomo_src" "$pack/$host" \
      "-s -w -X main.appVersion=${version}"
    cp "$root/assets/MIHOMO_NOTICE.txt" "$root/assets/MIHOMO_LICENSE.txt" "$pack/"
    cat > "$pack/INSTALL.txt" <<'EOF'
安装 Proxy Box Privacy（Linux）

1. 解压本压缩包。主程序内置官方 mihomo，启动时会离线校验并准备内核，无需另行下载。
2. 运行 ./ProxyBox-Privacy。此构建使用本机浏览器界面，无需 GTK 或 WebKitGTK。
EOF
  else
    CGO_ENABLED=1 GOOS=linux GOARCH="$arch" go build -trimpath \
      -ldflags "-s -w -X main.appVersion=${version}" -o "$pack/$host" .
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
    cat > "$pack/INSTALL.txt" <<'EOF'
安装 Proxy Box（Linux）

1. 解压本压缩包。
2. 桌面窗口需要 WebKitGTK 4.1 和 GTK 3。
   Ubuntu 24.04 安装运行库：sudo apt-get install libwebkit2gtk-4.1-0 libgtk-3-0
3. chmod 755 ProxyBox
4. 运行 ./ProxyBox
5. 如果希望使用浏览器而非原生窗口：./ProxyBox --web
6. 可选：把 proxy-box.desktop 和 proxy-box.png 放在同一目录，复制 desktop 文件到 ~/.local/share/applications/。
   把 Exec 改成 ProxyBox 的绝对路径，把 Icon 改成 proxy-box.png 的绝对路径。
EOF
  fi
  chmod 755 "$pack/$host"
  if [ ! -x "$pack/$host" ] || { [ "$privacy" != "1" ] && [ -n "$mihomo_src" ] && [ ! -x "$pack/$core_name" ]; }; then
    echo "Output filesystem cannot preserve executable permissions; choose a Linux directory for PROXYBOX_DIST." >&2
    exit 1
  fi
  archive=$dist/$name.tar.gz
  tar -C "$stage" -czf "$stage/$name.tar.gz" "$name"
  mv -f "$stage/$name.tar.gz" "$archive"
  hash_file "$archive"
)

for arch do
  build_arch "$arch"
done
