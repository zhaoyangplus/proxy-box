package app

import (
	"encoding/json"
	"net/http"
	"sync/atomic"

	"proxy-box/internal/web"
)

// The native window stays alive for the tray and single-instance activation.
// Only the web document is unloaded. Navigation and parkedTab are UI-thread
// operations. The HTTP handler can only request parking for this hide cycle.
type trayPanel struct {
	rt   *appRuntime
	view interface {
		Dispatch(func())
		Navigate(string)
	}
	url       string
	serial    atomic.Uint64 // odd while in the tray
	parkedTab string
}

func (p *trayPanel) event() sseEvent {
	n := p.serial.Load()
	return sseEvent{Type: "window", Sequence: n, Hidden: n%2 == 1}
}

func (p *trayPanel) setHidden(hidden bool) {
	p.serial.Add(1)
	p.rt.trayHidden.Store(hidden)
	select {
	case p.rt.visibilityChanged <- struct{}{}:
	default:
	}
	p.rt.hub.broadcast(p.event())
}

func (p *trayPanel) hide() {
	if !p.rt.trayHidden.Load() {
		p.setHidden(true)
	}
}

func (p *trayPanel) restore(openUpdate bool) {
	if p.rt.trayHidden.Load() {
		p.setHidden(false)
	}
	if tab := p.parkedTab; tab != "" {
		p.parkedTab = ""
		if openUpdate {
			tab = "update"
		}
		p.view.Navigate(p.url + "#resume-" + tab)
	} else if openUpdate {
		p.rt.hub.broadcast(sseEvent{Type: "open_update"})
	}
}

func (p *trayPanel) handlePark(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Tab      string
		Sequence uint64
	}
	if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&req) != nil {
		web.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的面板请求"})
		return
	}
	switch req.Tab {
	case "overview", "nodes", "subs", "tools", "monitor", "diag", "settings":
	default:
		web.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "未知页面"})
		return
	}
	if req.Sequence%2 == 1 && req.Sequence == p.serial.Load() {
		p.view.Dispatch(func() {
			if p.serial.Load() != req.Sequence || p.parkedTab != "" || p.url == "" {
				return
			}
			p.parkedTab = req.Tab
			p.view.Navigate("about:blank")
		})
	}
	w.WriteHeader(http.StatusNoContent)
}
