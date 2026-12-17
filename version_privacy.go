//go:build stealth

package main

import _ "embed"

const activeVersionFile = "PRIVACY_VERSION"

//go:embed PRIVACY_VERSION
var embeddedVersion string
