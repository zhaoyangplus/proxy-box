package desktop

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
)

// manualPaths is set for --web. File dialogs then ask the caller to paste a path.
var manualPaths bool

// UseManualPaths turns off the native file dialog for this process.
func UseManualPaths() { manualPaths = true }

// OpenBrowser opens rawURL in the system browser and blocks until an interrupt.
// stop runs after the signal. The caller still runs its own cleanup after this returns.
func OpenBrowser(rawURL string, stop func()) error {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return errors.New("缺少本地页面地址")
	}
	if err := openSystemBrowser(rawURL); err != nil {
		return err
	}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(ch)
	<-ch
	if stop != nil {
		stop()
	}
	return nil
}

func openSystemBrowser(rawURL string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL)
	case "darwin":
		cmd = exec.Command("open", rawURL)
	default:
		cmd = exec.Command("xdg-open", rawURL)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// OpenPanel launches a browser for an already running desktop host.
func OpenPanel(rawURL string) error { return openSystemBrowser(rawURL) }
