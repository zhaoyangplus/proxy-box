package app

import (
	"context"

	"proxy-box/internal/core"
	"proxy-box/internal/tunservice"
)

func wireTun(a *appRuntime, mgr *core.Manager) {
	mgr.SetTunController(coreDirTun{dir: a.coreDir})
	a.tunReady = func() bool { return tunservice.Ready(a.coreDir) }
	a.installTun = func() error { return tunservice.Install(a.coreDir) }
	a.uninstallTun = func() error { return tunservice.Uninstall(a.coreDir) }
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
