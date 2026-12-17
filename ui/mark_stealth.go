//go:build stealth

package ui

import _ "embed"

//go:embed mark_stealth.png
var activeMark []byte

// Mark returns the vendor-neutral PNG served at /mark.png in stealth builds.
func Mark() []byte { return activeMark }
