//go:build !stealth

package main

import _ "embed"

const activeVersionFile = "VERSION"

//go:embed VERSION
var embeddedVersion string
