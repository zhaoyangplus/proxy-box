// Command brandinfo prints the active brand profile for build scripts.
// Usage: go run -tags stealth ./scripts/brandinfo [windows|darwin|linux]
// With a target OS argument it prints the profile for that target, otherwise for the host.
package main

import (
	"fmt"
	"os"

	"proxy-box/internal/brand"
)

func main() {
	p := brand.Current()
	if len(os.Args) > 1 && os.Args[1] != "" {
		p = brand.CurrentFor(os.Args[1])
	}
	fmt.Printf("host=%s\n", p.HostBinaryName)
	fmt.Printf("core=%s\n", p.CoreBinaryName)
	fmt.Printf("app=%s\n", p.AppName)
}
