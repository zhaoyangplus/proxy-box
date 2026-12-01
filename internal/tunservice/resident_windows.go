//go:build windows

package tunservice

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/svc"
)

type serviceHandler struct {
	coreDir string
	srv     *Server
}

func RunResident(coreDir string) error {
	err := svc.Run(ServiceName, &serviceHandler{coreDir: coreDir})
	if err == nil {
		return nil
	}
	return RunForeground(coreDir)
}

func (h *serviceHandler) Execute(args []string, changes <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	if err := h.start(); err != nil {
		return false, 1
	}
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for c := range changes {
		switch c.Cmd {
		case svc.Stop, svc.Shutdown:
			if h.srv != nil {
				_ = h.srv.Close()
			}
			status <- svc.Status{State: svc.StopPending}
			return false, 0
		}
	}
	return false, 0
}

func (h *serviceHandler) start() error {
	token, err := os.ReadFile(filepath.Join(h.coreDir, "tun-token"))
	if err != nil || len(token) != 32 {
		return errTokenMissing
	}
	h.srv, err = Listen(Options{Token: token, AuthorizedRoots: DefaultRoots(h.coreDir), StateDir: h.coreDir})
	return err
}
