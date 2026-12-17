// Package ui embeds the assets shared by the desktop and web frontends.
package ui

import "embed"

// Files contains the brand-independent resources served to the browser.
// The active application mark lives in Mark so stealth builds do not embed
// (or serve) the official artwork.
//
//go:embed index.html app.js appearance.js styles.css flags shared features
var Files embed.FS
