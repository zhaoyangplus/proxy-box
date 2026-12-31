//go:build !gio || webonly

package app

import (
	"context"
	"proxy-box/internal/singleinstance"
	"proxy-box/internal/updater"
)

const gioDesktop = false

func runGio(context.Context, *appRuntime, *updater.Updater, *singleinstance.Lock, func()) {
	panic("Gio is not enabled")
}
