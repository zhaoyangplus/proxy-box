#!/bin/sh
# PROXYBOX_DIST overrides the output directory. Default: <repo>/dist
# PROXYBOX_MIHOMO, when set to a file, is copied into ProxyBox.app.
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
short=$1.$2.$3

dist=${PROXYBOX_DIST:-$root/dist}
mkdir -p "$dist"

if [ "${STEALTH:-0}" = "1" ]; then
  stealth_version=${STEALTH_VERSION:-10.0.19041.1}
  brandinfo=$(go run -tags stealth ./scripts/brandinfo darwin)
  host=$(printf '%s\n' "$brandinfo" | sed -n 's/^host=//p')
  core_name=$(printf '%s\n' "$brandinfo" | sed -n 's/^core=//p')
  if [ -z "$host" ] || [ -z "$core_name" ]; then
    echo "brandinfo did not return host and core names" >&2
    exit 1
  fi
  plist_version="$stealth_version"
  for arch in $arches; do
    case $arch in
      amd64|arm64) ;;
      *)
        echo "unsupported arch: $arch" >&2
        exit 1
        ;;
    esac
    stage=$(mktemp -d)
    app=$stage/$host.app
    mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
    CGO_ENABLED=0 GOOS=darwin GOARCH="$arch" go build -trimpath -buildvcs=false \
      -tags "webonly stealth" \
      -ldflags "-s -w -buildid= -X main.appVersion=${stealth_version}" \
      -o "$app/Contents/MacOS/$host" .
    chmod 755 "$app/Contents/MacOS/$host"
    go run ./scripts/strip-buildinfo.go "$app/Contents/MacOS/$host" >/dev/null
    cat > "$app/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key>
  <string>${host}</string>
  <key>CFBundleDisplayName</key>
  <string>${host}</string>
  <key>CFBundleIdentifier</key>
  <string>com.nethelper.client</string>
  <key>CFBundleVersion</key>
  <string>${plist_version}</string>
  <key>CFBundleShortVersionString</key>
  <string>${plist_version}</string>
  <key>CFBundleExecutable</key>
  <string>${host}</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>LSMinimumSystemVersion</key>
  <string>12.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
</dict>
</plist>
EOF
    mihomo_src=""
    if [ "$arch" = "amd64" ] && [ -n "${PROXYBOX_MIHOMO_AMD64:-}" ] && [ -f "${PROXYBOX_MIHOMO_AMD64}" ]; then
      mihomo_src=$PROXYBOX_MIHOMO_AMD64
    elif [ "$arch" = "arm64" ] && [ -n "${PROXYBOX_MIHOMO_ARM64:-}" ] && [ -f "${PROXYBOX_MIHOMO_ARM64}" ]; then
      mihomo_src=$PROXYBOX_MIHOMO_ARM64
    elif [ -f "$dist/mihomo-darwin-$arch" ]; then
      mihomo_src=$dist/mihomo-darwin-$arch
    elif [ -f "$root/dist/mihomo-darwin-$arch" ]; then
      mihomo_src=$root/dist/mihomo-darwin-$arch
    elif [ -n "${PROXYBOX_MIHOMO:-}" ] && [ -f "${PROXYBOX_MIHOMO}" ]; then
      mihomo_src=$PROXYBOX_MIHOMO
    elif [ -f "$root/dist/mihomo" ]; then
      mihomo_src=$root/dist/mihomo
    fi
    if [ -n "$mihomo_src" ]; then
      cp "$mihomo_src" "$app/Contents/Resources/$core_name"
      chmod 755 "$app/Contents/Resources/$core_name"
    fi
    if command -v codesign >/dev/null 2>&1; then
      codesign --deep --force --sign - "$app"
    fi
    zip_path=$dist/$host-darwin-$arch.zip
    rm -f "$zip_path"
    if command -v ditto >/dev/null 2>&1; then
      ditto -c -k --keepParent "$app" "$zip_path"
    elif command -v zip >/dev/null 2>&1; then
      (cd "$stage" && zip -r -y "$zip_path" "$host.app")
    else
      echo "ditto or zip is required to pack $host.app" >&2
      exit 1
    fi
    rm -rf "$stage"
    hash_file "$zip_path"
  done
  exit 0
fi
if [ "$(uname -s)" != "Darwin" ]; then
  echo "macOS native build needs a Mac so WKWebView and the status item can be linked." >&2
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

build_app() {
  arch=$1
  case $arch in
    amd64|arm64) ;;
    *)
      echo "unsupported arch: $arch" >&2
      exit 1
      ;;
  esac
  stage=$(mktemp -d)
  app=$stage/ProxyBox.app
  mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
  case $arch in
    amd64) cgo_arch="-arch x86_64" ;;
    arm64) cgo_arch="-arch arm64" ;;
  esac
  CGO_ENABLED=1 CGO_CFLAGS="$cgo_arch" CGO_LDFLAGS="$cgo_arch" \
    GOOS=darwin GOARCH="$arch" go build -trimpath -ldflags "-s -w -X main.appVersion=${version}" -o "$app/Contents/MacOS/ProxyBox" .
  chmod 755 "$app/Contents/MacOS/ProxyBox"
  cat > "$app/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key>
  <string>Proxy Box</string>
  <key>CFBundleDisplayName</key>
  <string>Proxy Box</string>
  <key>CFBundleIdentifier</key>
  <string>app.proxybox.desktop</string>
  <key>CFBundleVersion</key>
  <string>${short}</string>
  <key>CFBundleShortVersionString</key>
  <string>${short}</string>
  <key>CFBundleExecutable</key>
  <string>ProxyBox</string>
  <key>CFBundleIconFile</key>
  <string>ProxyBox</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>LSMinimumSystemVersion</key>
  <string>12.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
</dict>
</plist>
EOF
  if command -v sips >/dev/null 2>&1 && command -v iconutil >/dev/null 2>&1; then
    iconset=$(mktemp -d)/ProxyBox.iconset
    mkdir -p "$iconset"
    src="$root/assets/icon-1024.png"
    sips -z 16 16 "$src" --out "$iconset/icon_16x16.png" >/dev/null
    sips -z 32 32 "$src" --out "$iconset/icon_16x16@2x.png" >/dev/null
    sips -z 32 32 "$src" --out "$iconset/icon_32x32.png" >/dev/null
    sips -z 64 64 "$src" --out "$iconset/icon_32x32@2x.png" >/dev/null
    sips -z 128 128 "$src" --out "$iconset/icon_128x128.png" >/dev/null
    sips -z 256 256 "$src" --out "$iconset/icon_128x128@2x.png" >/dev/null
    sips -z 256 256 "$src" --out "$iconset/icon_256x256.png" >/dev/null
    sips -z 512 512 "$src" --out "$iconset/icon_256x256@2x.png" >/dev/null
    sips -z 512 512 "$src" --out "$iconset/icon_512x512.png" >/dev/null
    cp "$src" "$iconset/icon_512x512@2x.png"
    iconutil -c icns "$iconset" -o "$app/Contents/Resources/ProxyBox.icns"
    rm -rf "$(dirname "$iconset")"
  else
    echo "sips or iconutil is missing. ProxyBox.app will have no .icns." >&2
  fi
  mihomo_src=""
  if [ "$arch" = "amd64" ] && [ -n "${PROXYBOX_MIHOMO_AMD64:-}" ] && [ -f "${PROXYBOX_MIHOMO_AMD64}" ]; then
    mihomo_src=$PROXYBOX_MIHOMO_AMD64
  elif [ "$arch" = "arm64" ] && [ -n "${PROXYBOX_MIHOMO_ARM64:-}" ] && [ -f "${PROXYBOX_MIHOMO_ARM64}" ]; then
    mihomo_src=$PROXYBOX_MIHOMO_ARM64
  elif [ -f "$dist/mihomo-darwin-$arch" ]; then
    mihomo_src=$dist/mihomo-darwin-$arch
  elif [ -f "$root/dist/mihomo-darwin-$arch" ]; then
    mihomo_src=$root/dist/mihomo-darwin-$arch
  elif [ -n "${PROXYBOX_MIHOMO:-}" ] && [ -f "${PROXYBOX_MIHOMO}" ]; then
    mihomo_src=$PROXYBOX_MIHOMO
  elif [ -f "$root/dist/mihomo" ]; then
    mihomo_src=$root/dist/mihomo
  elif [ -f "$root/mihomo" ]; then
    mihomo_src=$root/mihomo
  fi
  if [ -n "$mihomo_src" ]; then
    cp "$mihomo_src" "$app/Contents/Resources/mihomo"
    chmod 755 "$app/Contents/Resources/mihomo"
    if [ -f "$root/assets/MIHOMO_NOTICE.txt" ]; then
      cp "$root/assets/MIHOMO_NOTICE.txt" "$app/Contents/Resources/MIHOMO_NOTICE.txt"
    fi
  fi
  if command -v codesign >/dev/null 2>&1; then
    codesign --deep --force --sign - "$app"
  else
    echo "codesign is not installed. Left ProxyBox.app unsigned."
  fi
  zip_path=$dist/ProxyBox-darwin-$arch.zip
  rm -f "$zip_path"
  if command -v ditto >/dev/null 2>&1; then
    ditto -c -k --keepParent "$app" "$zip_path"
  elif command -v zip >/dev/null 2>&1; then
    (cd "$stage" && zip -r -y "$zip_path" ProxyBox.app)
  else
    echo "ditto or zip is required to pack ProxyBox.app" >&2
    exit 1
  fi
  rm -rf "$stage"
  hash_file "$zip_path"
}

for arch in $arches; do
  build_app "$arch"
done
