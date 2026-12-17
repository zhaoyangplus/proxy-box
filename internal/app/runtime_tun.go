package app

import (
	"context"
	"path/filepath"
	"runtime"
	"time"

	"proxy-box/internal/brand"
	"proxy-box/internal/core"
	"proxy-box/internal/tunservice"
)

func wireTun(a *appRuntime, mgr *core.Manager) {
	mgr.SetTunController(coreDirTun{dir: a.coreDir})
	a.tunReady = func() bool { return tunservice.Ready(a.coreDir) }
	a.installTun = func() error { return installTunWithOfflineCore(a.coreDir) }
	a.uninstallTun = func() error { return tunservice.Uninstall(a.coreDir) }
}

func installTunWithOfflineCore(dir string) error {
	if runtime.GOOS == "linux" && brand.Stealth() {
		plan, err := tunservice.InstallPlan(dir)
		if err != nil {
			return err
		}
		if plan == "setcap" {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			path, err := core.EnsureBinary(ctx, dir, nil, nil)
			if err != nil {
				return err
			}
			cached, err := filepath.Abs(filepath.Join(dir, core.BinaryFileName))
			if err != nil {
				return err
			}
			if path != cached {
				// No capability changes to files next to the host, even when a
				// source build uses a valid sidecar for an unprivileged run.
				return core.ErrPrivacyCoreUnavailable
			}
		}
	}
	return tunservice.Install(dir)
}

type coreDirTun struct {
	dir string
}

func (c coreDirTun) Start(ctx context.Context, binaryPath, coreDir string, ownerPID int) error {
	client, err := tunservice.Open(c.dir)
	if err != nil {
		return core.ErrTunServiceNotReady
	}
	if err := client.Start(ctx, binaryPath, coreDir, ownerPID); err != nil {
		return core.ErrTunServiceNotReady
	}
	return nil
}

func (c coreDirTun) Running(ctx context.Context) (bool, error) {
	client, err := tunservice.Open(c.dir)
	if err != nil {
		return false, err
	}
	return client.Running(ctx)
}

func (c coreDirTun) Stop(ctx context.Context) error {
	client, err := tunservice.Open(c.dir)
	if err != nil {
		return core.ErrTunServiceNotReady
	}
	return client.Stop(ctx)
}
