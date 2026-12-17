package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"proxy-box/internal/configstore"
)

func TestScheduledReloadFailureRestoresCacheAndRetries(t *testing.T) {
	useTempConfig(t)
	if err := configstore.UpdateConfig(func(cfg *configstore.AppConfig) error {
		cfg.BackgroundNetwork.SubscriptionRefresh = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.WriteString(w, "proxies:\n  - {name: new, type: http, server: 127.0.0.1, port: 1}\n")
	}))
	defer srv.Close()
	now := time.Now().UTC()
	old := configstore.Subscription{ID: "sub", URL: srv.URL, Enabled: true, UpdateIntervalMin: 360, NodeCount: 7, UpdatedAt: now.Add(-8 * time.Hour), Usage: &configstore.SubUsage{}}
	if err := configstore.SaveSubscriptions([]configstore.Subscription{old}); err != nil {
		t.Fatal(err)
	}
	fc := &fakeCore{running: true, failReloads: 1}
	rt := &appRuntime{core: fc, coreDir: t.TempDir(), proxyURLs: func() []string { return nil }}
	path := filepath.Join(rt.coreDir, "providers", "sub.txt")
	if err := configstore.WriteAtomic(path, []byte("old")); err != nil {
		t.Fatal(err)
	}
	if err := configstore.ChangeSubscriptionProtection("enable", "local-test-password", rt.coreDir); err != nil {
		t.Fatal(err)
	}
	previous, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := startSubScheduler(rt)
	s.Stop() // drive ticks manually
	s.now = func() time.Time { return now }
	s.RunOnce(t.Context())
	got := mustSub(t, "sub")
	cache, err := os.ReadFile(path)
	if err != nil || string(cache) != string(previous) || got.NodeCount != 7 || !got.UpdatedAt.Equal(old.UpdatedAt) || got.Usage == nil || !strings.Contains(got.LastError, "重载失败") || s.holds["sub"].wait != backoffStart {
		t.Fatalf("failed reload: count=%d timestamp=%v hold=%v err=%v", got.NodeCount, got.UpdatedAt, s.holds["sub"], err)
	}
	s.RunOnce(t.Context())
	if calls.Load() != 1 {
		t.Fatalf("retried without backoff: %d", calls.Load())
	}
	now = now.Add(backoffStart)
	s.RunOnce(t.Context())
	got = mustSub(t, "sub")
	cache, err = configstore.ReadProvider(path)
	if err != nil || calls.Load() != 2 || !strings.Contains(string(cache), "name: new") || got.NodeCount != 1 || got.LastError != "" || len(s.holds) != 0 || !got.UpdatedAt.After(old.UpdatedAt) {
		t.Fatalf("retry: calls=%d count=%d holds=%d err=%v", calls.Load(), got.NodeCount, len(s.holds), err)
	}
}

func TestProviderCountsIgnoreStaleResponse(t *testing.T) {
	useTempConfig(t)
	fc := &fakeCore{running: true}
	rt := &appRuntime{core: fc}
	if err := configstore.SaveSubscriptions([]configstore.Subscription{{ID: "demo", NodeCount: 9, Enabled: true}}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rt.routingEpoch.Add(1) // another reload completed during this request
		io.WriteString(w, `{"providers":{"demo":{"proxies":[{"name":"previous"}]}}}`)
	}))
	defer srv.Close()
	fc.ports.Controller = mustPort(t, srv.URL)
	rt.noteProviderCounts(t.Context())
	if got := mustSub(t, "demo").NodeCount; got != 9 {
		t.Fatalf("stale count %d", got)
	}
}

func TestManualBatchReloadRollsBackEveryCache(t *testing.T) {
	useTempConfig(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "proxies:\n  - {name: new, type: http, server: 127.0.0.1, port: 1}\n")
	}))
	defer srv.Close()
	subs := []configstore.Subscription{{ID: "first", URL: srv.URL, Enabled: true, NodeCount: 3}, {ID: "second", URL: srv.URL, Enabled: true}}
	if err := configstore.SaveSubscriptions(subs); err != nil {
		t.Fatal(err)
	}
	rt := &appRuntime{core: &fakeCore{running: true, failReloads: 1}, coreDir: t.TempDir(), proxyURLs: func() []string { return nil }}
	path := filepath.Join(rt.coreDir, "providers", "first.txt")
	if err := configstore.WriteAtomic(path, []byte("old")); err != nil {
		t.Fatal(err)
	}
	rec := postJSON(rt.handleSubsUpdate, "{}")
	raw, err := os.ReadFile(path)
	_, missing := os.Stat(filepath.Join(rt.coreDir, "providers", "second.txt"))
	if err != nil || string(raw) != "old" || !os.IsNotExist(missing) || rec.Code == 200 || mustSub(t, "first").NodeCount != 3 || !mustSub(t, "second").UpdatedAt.IsZero() {
		t.Fatalf("failed batch: HTTP %d, cache=%s err=%v second=%v", rec.Code, raw, err, missing)
	}
}

func TestSubscriptionUpdateKeepsEditsAndDropsDeleted(t *testing.T) {
	useTempConfig(t)
	t.Setenv("LOCALAPPDATA", t.TempDir())

	release := make(chan struct{})
	var once sync.Once
	var mu sync.Mutex
	arrived := 0
	ready := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		arrived++
		if arrived == 2 {
			once.Do(func() { close(ready) })
		}
		mu.Unlock()
		<-release
		_, _ = io.WriteString(w, "proxies:\n  - {name: alpha, type: http, server: 127.0.0.1, port: 1}\n")
	}))
	defer srv.Close()
	t.Cleanup(func() { once.Do(func() { close(release) }) })

	subs := []configstore.Subscription{
		{ID: "keep", Name: "old", URL: srv.URL, UserAgent: "ua", Filter: "keep-me", Enabled: true},
		{ID: "gone", Name: "gone", URL: srv.URL, Enabled: true},
	}
	if err := configstore.SaveSubscriptions(subs); err != nil {
		t.Fatal(err)
	}
	rt := &appRuntime{
		core:      &fakeCore{},
		coreDir:   t.TempDir(),
		proxyURLs: func() []string { return nil },
	}

	errCh := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	for _, sub := range subs {
		sub := sub
		go func() {
			defer wg.Done()
			_, err := rt.updateSubscription(context.Background(), sub)
			errCh <- err
		}()
	}
	<-ready

	edit := httptest.NewRequest(http.MethodPut, "/api/subs", strings.NewReader(`{"id":"keep","name":"renamed","enabled":false}`))
	editRec := httptest.NewRecorder()
	rt.updateSubFields(editRec, edit)
	if editRec.Code != http.StatusOK {
		t.Fatalf("edit %s", editRec.Body.String())
	}
	del := httptest.NewRequest(http.MethodDelete, "/api/subs?id=gone", nil)
	delRec := httptest.NewRecorder()
	rt.deleteSub(delRec, del)
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete %s", delRec.Body.String())
	}

	close(release)
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatal(err)
		}
	}

	stored, err := configstore.LoadSubscriptions()
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 1 {
		t.Fatalf("stored = %+v", stored)
	}
	got := stored[0]
	if got.ID != "keep" || got.Name != "renamed" || got.Enabled || got.Filter != "keep-me" || got.UserAgent != "ua" || got.NodeCount != 1 || got.LastError != "" {
		t.Fatalf("stored = %+v", got)
	}
}

func TestEditSubscriptionURLPublishesOnlyFreshData(t *testing.T) {
	useTempConfig(t)
	fc := &fakeCore{running: true}
	rt := &appRuntime{core: fc, coreDir: t.TempDir(), proxyURLs: func() []string { return nil }}
	wait := make(chan struct{})
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/old":
			close(started)
			<-wait
		case "/fail":
			http.Error(w, "bad", 500)
			return
		}
		io.WriteString(w, "proxies:\n  - name: "+r.URL.Path+"\n")
	}))
	defer srv.Close()
	var once sync.Once
	release := func() { once.Do(func() { close(wait) }) }
	defer release()
	old := configstore.Subscription{ID: "item", URL: srv.URL + "/old", Enabled: true, NodeCount: 9}
	if err := configstore.SaveSubscriptions([]configstore.Subscription{old}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := rt.updateSubscription(t.Context(), old); done <- err }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("old download did not start")
	}
	edit := func(path string) int {
		req := httptest.NewRequest(http.MethodPut, "/api/subs", strings.NewReader(`{"id":"item","url":"`+srv.URL+path+`"}`))
		rec := httptest.NewRecorder()
		rt.handleSubs(rec, req)
		return rec.Code
	}
	if code := edit("/new"); code != 200 {
		t.Fatalf("edit returned %d", code)
	}
	release()
	if err := <-done; err == nil {
		t.Fatal("accepted stale result")
	}
	check := func() {
		t.Helper()
		sub := mustSub(t, "item")
		raw, err := os.ReadFile(filepath.Join(rt.coreDir, "providers", "item.txt"))
		if err != nil || sub.URL != srv.URL+"/new" || sub.NodeCount != 1 || sub.UpdatedAt.IsZero() || !strings.Contains(string(raw), "/new") {
			t.Fatalf("sub %+v file %s err %v", sub, raw, err)
		}
	}
	check()
	if edit("/fail") == 200 {
		t.Fatal("failed download succeeded")
	}
	check()
	fc.failReloads = 1
	if edit("/refused") == 200 {
		t.Fatal("failed reload succeeded")
	}
	check()
}
