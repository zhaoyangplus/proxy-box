//go:build !stealth

package ui

import _ "embed"

//go:embed mark.png
var activeMark []byte

// Mark returns the PNG served at /mark.png for this build profile.
func Mark() []byte { return activeMark }
