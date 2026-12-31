package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"proxy-box/internal/core"
	"proxy-box/internal/mihomo"
)

func TestSelectionHistory(t *testing.T) {
	rt := &appRuntime{serverMode: true}
	mux := newWebMux(nil, rt, nil, nil, nil)
	read := func(method string) []selectionRecord {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, "/api/nodes/history", nil))
		var items []selectionRecord
		if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(rec.Body.String(), "sensitive") || json.Unmarshal(rec.Body.Bytes(), &items) != nil || items == nil {
			t.Fatalf("unexpected history response %d %s", rec.Code, rec.Body.String())
		}
		return items
	}
	const daily = core.ProxyGroupName
	const ai = mihomo.AIGroupName
	rt.recordSelection(daily, &mihomo.OptimizeResult{SelectedNode: "A"}, nil)
	rt.recordSelection(ai, nil, context.Canceled)
	if got := read("GET"); len(got) != 0 {
		t.Fatal(got)
	}

	rt.setChannelHealth(ai, "B", 0, time.Now())
	err := errors.New("http://sensitive")
	rt.recordSelection(ai, nil, err)
	rt.recordSelection(daily, &mihomo.OptimizeResult{Switched: true, PreviousNode: "A", SelectedNode: "C", DelayMs: 31, Reason: "排名提升"}, nil)
	rt.recordSelection(ai, nil, err)
	got := read("GET")
	if len(got) != 2 || got[0].Count != 2 || got[0].Channel != "ai" || got[0].From != "B" || got[0].To != "" || got[0].Reason == "" || got[1].Channel != "daily" || got[1].From != "A" || got[1].To != "C" || got[1].DelayMs != 31 || got[1].Reason != "排名提升" || got[1].At.IsZero() {
		t.Fatalf("history %+v", got)
	}
	for i := 0; i < 102; i++ {
		rt.recordSelection(daily, &mihomo.OptimizeResult{Switched: true, SelectedNode: fmt.Sprint(i)}, nil)
	}
	got = read("GET")
	if len(got) != 100 || got[0].To != "101" || got[99].To != "2" {
		t.Fatalf("limit/order %+v", got)
	}
	if len(read("DELETE")) != 0 || len(read("GET")) != 0 || rt.channelHealthSnapshot(true)["ai"].Node != "B" {
		t.Fatal("clear should only affect history")
	}
}

func TestChannelHealthLifetime(t *testing.T) {
	useTempConfig(t)
	rt := &appRuntime{core: &fakeCore{running: true}}
	now := time.Now()
	rt.setChannelHealth(core.ProxyGroupName, "A", 27, now)
	rt.setChannelHealth(mihomo.AIGroupName, "B", 0, now)
	st, err := rt.coreStatusResponse()
	if err != nil || len(st.ChannelHealth) != 2 || st.ChannelHealth["daily"].DelayMs != 27 || st.ChannelHealth["ai"].Node != "B" || !st.ChannelHealth["ai"].CheckedAt.Equal(now) {
		t.Fatal(st, err)
	}
	delete(st.ChannelHealth, "daily")
	rt.setChannelHealth(mihomo.AIGroupName, "", 0, time.Time{})
	if len(rt.channelHealthSnapshot(false)) != 0 || rt.channelHealthSnapshot(true)["daily"].Node != "A" || len(rt.channelHealthSnapshot(true)) != 1 {
		t.Fatal("stop, snapshot or manual selection")
	}
	rt.routingEpoch.Add(1)
	rt.saveChannelHealth(core.ProxyGroupName, "stale", 9, now, 0)
	if len(rt.channelHealthSnapshot(true)) != 0 {
		t.Fatal("old measurements after reload")
	}
}

func TestConcurrentSelectionHistory(t *testing.T) {
	rt := &appRuntime{}
	var wg sync.WaitGroup
	for _, group := range []string{core.ProxyGroupName, mihomo.AIGroupName} {
		wg.Go(func() {
			for i := 0; i < 80; i++ {
				rt.setChannelHealth(group, "A", i, time.Now())
				rt.recordSelection(group, &mihomo.OptimizeResult{Switched: true, SelectedNode: "B"}, nil)
				rt.channelHealthSnapshot(true)
				rt.handleSelectionHistory(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/nodes/history", nil))
			}
		})
	}
	wg.Wait()
	if len(rt.selectionLog.history) != selectionHistoryLimit || len(rt.channelHealthSnapshot(true)) != 2 {
		t.Fatal("incomplete log")
	}
}
