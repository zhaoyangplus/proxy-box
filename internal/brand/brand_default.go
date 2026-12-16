//go:build !stealth

package brand

// Stealth reports whether the alternate profile is compiled in.
func Stealth() bool { return false }

func defaultProfile() Profile { return Official() }

// stealthFor is never selected in a default build; it exists so CurrentFor compiles.
func stealthFor(goos string) Profile { return OfficialFor(goos) }
