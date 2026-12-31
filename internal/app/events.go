package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"proxy-box/internal/detector"
	"proxy-box/internal/speedtest"
	"proxy-box/internal/updater"
)

type coreEvent struct {
	Phase      string `json:"phase"`
	Downloaded int64  `json:"downloaded,omitempty"`
	Total      int64  `json:"total,omitempty"`
	Message    string `json:"message,omitempty"`
}

type sseEvent struct {
	Type       string                    `json:"type"`
	Hidden     bool                      `json:"hidden,omitempty"`
	Sequence   uint64                    `json:"sequence,omitempty"`
	Reason     string                    `json:"reason,omitempty"`
	ShouldDiag bool                      `json:"shouldDiag"`
	Snapshot   *detector.SystemSnapshot  `json:"snapshot,omitempty"`
	Update     *updater.DownloadProgress `json:"update,omitempty"`
	Core       *coreEvent                `json:"core,omitempty"`
	Speedtest  *speedtest.Progress       `json:"speedtest,omitempty"`
}

type sseHub struct {
	mu          sync.Mutex
	clients     map[chan []byte]struct{}
	wakeWatcher chan struct{}
}

func newSSEHub() *sseHub {
	return &sseHub{clients: make(map[chan []byte]struct{}), wakeWatcher: make(chan struct{}, 1)}
}

func (h *sseHub) hasClients() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients) > 0
}

func (h *sseHub) wake() {
	select {
	case h.wakeWatcher <- struct{}{}:
	default:
	}
}

const sseClientBuffer = 32

func (h *sseHub) subscribe() chan []byte {
	ch := make(chan []byte, sseClientBuffer)
	h.mu.Lock()
	h.clients[ch] = struct{}{}
	if len(h.clients) == 1 {
		h.wake()
	}
	h.mu.Unlock()
	return ch
}

func (h *sseHub) unsubscribe(ch chan []byte) {
	h.mu.Lock()
	delete(h.clients, ch)
	h.mu.Unlock()
	close(ch)
}

func (h *sseHub) broadcast(ev sseEvent) {
	data, err := json.Marshal(ev)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.clients {
		enqueueSSE(ch, data)
	}
}

// enqueueSSE keeps the newest frame. A full buffer drops the oldest frame.
func enqueueSSE(ch chan []byte, data []byte) {
	select {
	case ch <- data:
		return
	default:
	}
	select {
	case <-ch:
	default:
	}
	select {
	case ch <- data:
	default:
	}
}

func (a *appRuntime) broadcastCore(phase, message string, downloaded, total int64) {
	if a == nil || a.hub == nil {
		return
	}
	switch phase {
	case "running", "stopped", "error":
		a.hub.wake()
	}
	a.hub.broadcast(sseEvent{
		Type: "core",
		Core: &coreEvent{Phase: phase, Message: message, Downloaded: downloaded, Total: total},
	})
}

func handleEvents(hub *sseHub, rt *appRuntime) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		flusher, ok := rw.(http.Flusher)
		if !ok {
			http.Error(rw, "SSE unsupported", http.StatusInternalServerError)
			return
		}
		rw.Header().Set("Content-Type", "text/event-stream")
		rw.Header().Set("Cache-Control", "no-cache")
		rw.Header().Set("Connection", "keep-alive")

		ch := hub.subscribe()
		defer hub.unsubscribe(ch)

		ping := time.NewTicker(20 * time.Second)
		defer ping.Stop()

		_, _ = fmt.Fprintf(rw, ": connected\n\n")
		// A reconnect can occur after the user has hidden the native window.
		if rt != nil && rt.panel != nil {
			data, _ := json.Marshal(rt.panel.event())
			_, _ = fmt.Fprintf(rw, "data: %s\n\n", data)
		}
		flusher.Flush()

		for {
			select {
			case <-r.Context().Done():
				return
			case payload := <-ch:
				_, _ = fmt.Fprintf(rw, "data: %s\n\n", payload)
				flusher.Flush()
			case <-ping.C:
				_, _ = fmt.Fprintf(rw, ": ping\n\n")
				flusher.Flush()
			}
		}
	}
}
