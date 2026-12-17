#!/bin/sh
# PROXYBOX_DIST overrides the output directory. Default: <repo>/dist
# STEALTH=1 selects the Privacy edition. Both editions are packaged on macOS.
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
short=${version#v}
# Apple bundle version fields use up to three numeric components. The app
# reports the complete release version through its CLI and management UI.
if [ "$privacy" = "1" ]; then short=${short%.*}; fi

if [ "$(uname -s)" != "Darwin" ]; then
  echo "macOS packaging needs a Mac to build and sign the application bundle." >&2
  exit 1
fi
if [ "$privacy" = "1" ] && ! command -v codesign >/dev/null 2>&1; then
  echo "codesign is required to package the macOS Privacy edition." >&2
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
display_name="Proxy Box"
bundle_id=app.proxybox.desktop
if [ "$privacy" = "1" ]; then
  brandinfo=$(go run -tags stealth ./scripts/brandinfo darwin)
  host=$(printf '%s\n' "$brandinfo" | sed -n 's/^host=//p')
  core_name=$(printf '%s\n' "$brandinfo" | sed -n 's/^core=//p')
  if [ "$host" != "ProxyBox-Privacy" ] || [ "$core_name" != "mihomo" ]; then
    echo "Unexpected Privacy identifiers in brandinfo for macOS" >&2
    exit 1
  fi
  display_name="Proxy Box Privacy"
  bundle_id=app.proxybox.privacy
fi

dist=${PROXYBOX_DIST:-$root/dist}
mkdir -p "$dist"
dist=$(CDPATH= cd -- "$dist" && pwd)

build_app() (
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
  if [ "$privacy" = "1" ] && [ -z "$mihomo_src" ]; then
    echo "Privacy package requires the official mihomo for darwin/$arch." >&2
    echo "Run: go run ./scripts/fetch-mihomo.go darwin $arch \"$dist/mihomo-darwin-$arch\"" >&2
    exit 1
  fi

  stage=$(mktemp -d "$dist/.proxybox-darwin-XXXXXX")
  trap 'rm -rf "$stage"' 0
  app=$stage/$host.app
  resources=$app/Contents/Resources
  mkdir -p "$app/Contents/MacOS" "$resources"
  if [ "$privacy" = "1" ]; then
    go run ./scripts/embed-mihomo.go build darwin "$arch" "$mihomo_src" "$app/Contents/MacOS/$host" \
      "-s -w -X main.appVersion=${version}"
    cp "$root/assets/MIHOMO_NOTICE.txt" "$root/assets/MIHOMO_LICENSE.txt" "$resources/"
  else
    case $arch in
      amd64) cgo_arch="-arch x86_64" ;;
      arm64) cgo_arch="-arch arm64" ;;
    esac
    CGO_ENABLED=1 CGO_CFLAGS="$cgo_arch" CGO_LDFLAGS="$cgo_arch" \
      GOOS=darwin GOARCH="$arch" go build -trimpath -ldflags "-s -w -X main.appVersion=${version}" -o "$app/Contents/MacOS/$host" .
  fi
  chmod 755 "$app/Contents/MacOS/$host"
  cat > "$app/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key>
  <string>${display_name}</string>
  <key>CFBundleDisplayName</key>
  <string>${display_name}</string>
  <key>CFBundleIdentifier</key>
  <string>${bundle_id}</string>
  <key>CFBundleVersion</key>
  <string>${short}</string>
  <key>CFBundleShortVersionString</key>
  <string>${short}</string>
  <key>ProxyBoxReleaseVersion</key>
  <string>${version}</string>
  <key>CFBundleExecutable</key>
  <string>${host}</string>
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
    iconset=$stage/ProxyBox.iconset
    mkdir -p "$iconset"
    src="$root/assets/icon-1024.png"
    if [ "$privacy" = "1" ]; then
      src="$root/assets/icon-stealth-1024.png"
    fi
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
    iconutil -c icns "$iconset" -o "$resources/ProxyBox.icns"
  else
    echo "sips or iconutil is missing. $host.app will have no .icns." >&2
  fi
  if [ "$privacy" != "1" ] && [ -n "$mihomo_src" ]; then
    cp "$mihomo_src" "$resources/$core_name"
    chmod 755 "$resources/$core_name"
    cp "$root/assets/MIHOMO_NOTICE.txt" "$resources/MIHOMO_NOTICE.txt"
  fi
  if command -v codesign >/dev/null 2>&1; then
    # Sign the final application without changing the upstream mihomo bytes.
    codesign --force --sign - "$app"
    codesign --verify --strict "$app"
  else
    echo "codesign is not installed. Left $host.app unsigned." >&2
  fi
  if [ "$privacy" = "1" ]; then
    go run ./scripts/embed-mihomo.go verify darwin "$arch" "$app/Contents/MacOS/$host"
  elif [ -n "$mihomo_src" ]; then
    go run ./scripts/verify-core.go darwin "$arch" "$resources/$core_name"
  fi
  zip_path=$dist/$host-darwin-$arch.zip
  if command -v ditto >/dev/null 2>&1; then
    ditto -c -k --keepParent "$app" "$stage/package.zip"
  elif command -v zip >/dev/null 2>&1; then
    (cd "$stage" && zip -r -y package.zip "$host.app")
  else
    echo "ditto or zip is required to pack $host.app" >&2
    exit 1
  fi
  mv -f "$stage/package.zip" "$zip_path"
  hash_file "$zip_path"
)

for arch do
  build_app "$arch"
done
