//go:build linux && cgo && !webonly && !gio

package desktop

import _ "embed"

//go:embed icon-256.png
var windowIconPNG []byte
