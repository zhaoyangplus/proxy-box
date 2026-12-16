package main

import "proxy-box/internal/app"

// The server archive sets -X main.defaultMode=server.
var defaultMode string

func main() {
	app.Run(appVersion, defaultMode)
}
