#!/bin/sh
# PROXYBOX_DIST overrides the output directory. Default: <repo>/dist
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
mkdir -p "$dist"

if [ "${STEALTH:-0}" = "1" ]; then
  stealth_version=${STEALTH_VERSION:-10.0.19041.1}
  brandinfo=$(go run -tags stealth ./scripts/brandinfo linux)
  host=$(printf '%s\n' "$brandinfo" | sed -n 's/^host=//p')
  core_name=$(printf '%s\n' "$brandinfo" | sed -n 's/^core=//p')
  if [ -z "$host" ] || [ -z "$core_name" ]; then
    echo "brandinfo did not return host and core names" >&2
    exit 1
  fi
  for arch in $arches; do
    case $arch in
      amd64|arm64) ;;
      *)
        echo "unsupported arch: $arch" >&2
        exit 1
        ;;
    esac
    stage=$(mktemp -d)
    pack=$stage/$host-linux-$arch
    mkdir -p "$pack"
    CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -buildvcs=false \
      -tags "webonly stealth" \
      -ldflags "-s -w -buildid= -X main.appVersion=${stealth_version}" \
      -o "$pack/$host" .
    chmod 755 "$pack/$host"
    go run ./scripts/strip-buildinfo.go "$pack/$host" >/dev/null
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
    fi
    if [ -n "$mihomo_src" ]; then
      cp "$mihomo_src" "$pack/$core_name"
      chmod 755 "$pack/$core_name"
    fi
    archive=$dist/$host-linux-$arch.tar.gz
    rm -f "$archive"
    tar -C "$stage" -czf "$archive" "$host-linux-$arch"
    rm -rf "$stage"
    hash_file "$archive"
  done
  exit 0
fi
if [ "$(uname -s)" != "Linux" ]; then
  echo "Linux native build needs a Linux host with WebKitGTK, GTK 3, and libdbus." >&2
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
  pack=$stage/ProxyBox-linux-$arch
  mkdir -p "$pack"
  CGO_ENABLED=1 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags "-s -w -X main.appVersion=${version}" -o "$pack/ProxyBox" .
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
  archive=$dist/ProxyBox-linux-$arch.tar.gz
  rm -f "$archive"
  tar -C "$stage" -czf "$archive" "ProxyBox-linux-$arch"
  rm -rf "$stage"
  hash_file "$archive"
}

for arch in $arches; do
  build_arch "$arch"
done
