package tunservice

import (
	"context"
	"runtime"
	"time"
)

// Status separates OS registration from reachability of this user's helper.
// A responsive helper may be idle while the normal core is running.
type Status struct {
	Mode                             string
	Known, Installed, Running, Ready bool
}

func Inspect(coreDir string) Status {
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	if runtime.GOOS == "linux" {
		if path, err := locateMihomo(coreDir); err == nil && CapsReady(path) {
			return Status{Mode: "setcap", Known: true, Ready: true}
		}
	}
	state := serviceStatus(ctx)
	if client, err := Open(coreDir); err == nil {
		if _, err := client.Running(ctx); err == nil {
			state.Ready = true
			state.Running = true
		}
	}
	return state
}
