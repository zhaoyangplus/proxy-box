//go:build windows

package sysproxy

import "sync"

var (
	liveOnce sync.Once
	live     *Client
	liveErr  error
)

func liveClient() (*Client, error) {
	liveOnce.Do(func() {
		path, err := BackupPath()
		if err != nil {
			liveErr = err
			return
		}
		live = New(windowsRegistry{}, internetSetOption, path)
	})
	return live, liveErr
}

// Check only reads the current user's proxy settings.
func Check(port int) Status {
	c, err := liveClient()
	if err != nil {
		return Unknown
	}
	return c.check(port)
}

// Set enables the live Windows system proxy.
func Set(host string, port int, bypass string) error {
	c, err := liveClient()
	if err != nil {
		return err
	}
	return c.Set(host, port, bypass)
}

// Restore puts back the live Windows system proxy.
func Restore() error {
	c, err := liveClient()
	if err != nil {
		return err
	}
	return c.Restore()
}

// RecoverIfStale heals a leftover live backup when the core is not running.
func RecoverIfStale(coreRunning bool) error {
	c, err := liveClient()
	if err != nil {
		return err
	}
	return c.RecoverIfStale(coreRunning)
}

// ActiveProxyURL returns the currently enabled Windows system proxy URL, or "".
func ActiveProxyURL() string {
	reg := windowsRegistry{}
	en, ok, err := reg.GetDWord(nameProxyEnable)
	if err != nil || !ok || en == 0 {
		return ""
	}
	server, ok, err := reg.GetString(nameProxyServer)
	if err != nil || !ok {
		return ""
	}
	return ParseWindowsProxyServer(server)
}
