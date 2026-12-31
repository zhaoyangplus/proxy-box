//go:build webonly || (darwin && !cgo) || (linux && !cgo) || (gio && !windows)

package tray

// Manager is an empty tray. It does not swallow a window close, so the process exits.
type Manager struct{}

func NewManager(func(int, string), func() bool) *Manager { return &Manager{} }

func (m *Manager) SetMenu(func() []MenuItem)    {}
func (m *Manager) SetShutdown(func())           {}
func (m *Manager) Start(string)                 {}
func (m *Manager) AttachMainWindow(uintptr)     {}
func (m *Manager) ShowMainWindow()              {}
func (m *Manager) HideMainWindow()              {}
func (m *Manager) NotifyBalloon(string, string) {}
func (m *Manager) Cleanup()                     {}
