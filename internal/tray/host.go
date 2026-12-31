//go:build ((darwin && cgo && !webonly) || (linux && cgo && !webonly)) && !gio

package tray

import "sync"

// MenuHost stores the menu callback shared by the non-Windows trays.
type MenuHost struct {
	mu         sync.Mutex
	menuFn     func() []MenuItem
	menuArgs   map[int]string
	onAction   func(menuID int, arg string)
	onShutdown func()
}

func (h *MenuHost) SetMenu(fn func() []MenuItem) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.menuFn = fn
	h.mu.Unlock()
}

func (h *MenuHost) SetShutdown(fn func()) {
	if h == nil {
		return
	}
	h.onShutdown = fn
}

// Items rebuilds the menu and remembers Arg for each id.
func (h *MenuHost) Items() []MenuItem {
	items := StandardItems()
	if h == nil {
		return items
	}
	h.mu.Lock()
	fn := h.menuFn
	h.mu.Unlock()
	if fn != nil {
		if built := fn(); len(built) > 0 {
			items = built
		}
	}
	args := map[int]string{}
	collectMenuArgs(items, args)
	h.mu.Lock()
	h.menuArgs = args
	h.mu.Unlock()
	return items
}

// Invoke runs the click handler off the UI thread, matching the Win32 tray.
func (h *MenuHost) Invoke(id int) {
	if h == nil || h.onAction == nil {
		return
	}
	h.mu.Lock()
	arg := h.menuArgs[id]
	fn := h.onAction
	h.mu.Unlock()
	go fn(id, arg)
}
