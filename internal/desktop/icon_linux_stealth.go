//go:build linux && cgo && !webonly && stealth

package desktop

import _ "embed"

//go:embed icon-stealth-256.png
var windowIconPNG []byte
