package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type panelTestView struct {
	queue []func()
	pages []string
}

func (v *panelTestView) Dispatch(f func())   { v.queue = append(v.queue, f) }
func (v *panelTestView) Navigate(url string) { v.pages = append(v.pages, url) }
func (v *panelTestView) drain() {
	for _, f := range v.queue {
		f()
	}
	v.queue = nil
}

func TestTrayPanelLifecycle(t *testing.T) {
	h := newSSEHub()
	rt := &appRuntime{hub: h, visibilityChanged: make(chan struct{}, 1)}
	v := &panelTestView{}
	p := &trayPanel{rt: rt, view: v, url: "http://localhost/?t=local"}
	rt.panel = p
	mux := newWebMux(h, rt, nil, nil, nil)
	events := h.subscribe()
	defer h.unsubscribe(events)
	post := func(n int, tab string) int {
		r := httptest.NewRequest("POST", "/api/tray/park", strings.NewReader(fmt.Sprintf(`{"sequence":%d,"tab":%q}`, n, tab)))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code
	}
	p.hide()
	p.hide()
	var event sseEvent
	if err := json.Unmarshal(<-events, &event); err != nil || !event.Hidden || event.Sequence != 1 || !rt.trayHidden.Load() || len(events) != 0 {
		t.Fatal(event, err)
	}
	if post(1, "https://example.invalid") != 400 || post(1, "nodes") != 204 {
		t.Fatal("park validation")
	}
	p.restore(false)
	p.hide()
	v.drain()
	if post(1, "nodes") != 204 || len(v.queue) != 0 || len(v.pages) != 0 {
		t.Fatal("obsolete hide callback won")
	}
	post(3, "monitor")
	post(3, "monitor")
	v.drain()
	if len(v.pages) != 1 || v.pages[0] != "about:blank" {
		t.Fatal(v.pages)
	}
	p.restore(false)
	p.restore(false)
	if len(v.pages) != 2 || v.pages[1] != p.url+"#resume-monitor" || rt.trayHidden.Load() {
		t.Fatal(v.pages)
	}
	p.hide()
	post(5, "overview")
	v.drain()
	p.restore(true)
	if len(v.pages) != 4 || v.pages[3] != p.url+"#resume-update" {
		t.Fatal(v.pages)
	}
	rt.serverMode = true
	if _, pattern := newWebMux(h, rt, nil, nil, nil).Handler(httptest.NewRequest(http.MethodPost, "/api/tray/park", nil)); pattern != "/" {
		t.Fatalf("unexpected server route %q", pattern)
	}
}
