// Package ui embeds the assets shared by the desktop and web frontends.
package ui

import "embed"

// Files contains only resources served to the browser.
//
//go:embed index.html app.js appearance.js styles.css mark.png flags shared features
var Files embed.FS
