package main

import (
	"proxy-box/internal/app"
	"proxy-box/internal/brand"
	"proxy-box/internal/masq"
)

// The server archive sets -X main.defaultMode=server.
var defaultMode string

func main() {
	masq.Init(brand.Current().HostProcessTitle)
	app.Run(appVersion, defaultMode)
}
