package app

import (
	"bytes"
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

func TestScheduledUnchangedRefreshPreservesEncryptedProvider(t *testing.T) {
	useTempConfig(t)
	const body = "proxies:\n  - {name: alpha, type: http, server: 127.0.0.1, port: 1}\n"
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Subscription-Userinfo", "download=42; total=500")
		io.WriteString(w, "\uFEFF"+body) // normalized bytes match the provider
	}))
	defer srv.Close()
	old := configstore.Subscription{
		ID: "sub", URL: srv.URL, Enabled: true, UpdateIntervalMin: 60,
		UpdatedAt: time.Now().Add(-2 * time.Hour), LastError: "previous error",
		NodeCount: 0, Filter: "nonmatching", Usage: &configstore.SubUsage{Download: 1},
	}
	if err := configstore.SaveSubscriptions([]configstore.Subscription{old}); err != nil {
		t.Fatal(err)
	}
	fc := &fakeCore{running: true}
	rt := &appRuntime{core: fc, coreDir: t.TempDir(), proxyURLs: func() []string { return nil }}
	path := filepath.Join(rt.coreDir, "providers", "sub.txt")
	if err := configstore.WriteProvider(path, []byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := configstore.ChangeSubscriptionProtection("enable", "local-test-password", rt.coreDir); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil || bytes.Equal(before, []byte(body)) {
		t.Fatalf("expected protected cache: %v", err)
	}
	s := startSubScheduler(rt)
	s.Stop()
	s.RunOnce(t.Context())
	s.RunOnce(t.Context()) // the successful check should postpone the next one
	got := mustSub(t, old.ID)
	if calls.Load() != 1 || fc.reloads != 0 || rt.routingEpoch.Load() != 0 || len(s.holds) != 0 {
		t.Fatalf("requests=%d reloads=%d epoch=%d holds=%v", calls.Load(), fc.reloads, rt.routingEpoch.Load(), s.holds)
	}
	if got.LastError != "" || !got.UpdatedAt.After(old.UpdatedAt) || got.NodeCount != old.NodeCount || got.Usage == nil || got.Usage.Download != 42 || got.Usage.Total != 500 {
		t.Fatalf("refresh metadata: %+v", got)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("unchanged encrypted cache was replaced: %v", err)
	}

	// A damaged local copy must be repaired even if the source is unchanged.
	if err := os.WriteFile(path, after[:len(after)/2], 0600); err != nil {
		t.Fatal(err)
	}
	rec := postJSON(rt.handleSubsUpdate, `{"id":"sub"}`)
	repaired, err := configstore.ReadProvider(path)
	if rec.Code != http.StatusOK || fc.reloads != 1 || err != nil || string(repaired) != body {
		t.Fatalf("repair: HTTP %d reloads=%d err=%v", rec.Code, fc.reloads, err)
	}
}

func TestManualBatchReloadsOnlyForProviderChanges(t *testing.T) {
	useTempConfig(t)
	const body = "proxies:\n  - {name: alpha, type: http, server: 127.0.0.1, port: 1}\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, body)
	}))
	defer srv.Close()
	subs := []configstore.Subscription{
		{ID: "same", URL: srv.URL, Enabled: true, NodeCount: 4, LastError: "previous error"},
		{ID: "changed", URL: srv.URL, Enabled: true},
		{ID: "missing", URL: srv.URL, Enabled: true},
	}
	if err := configstore.SaveSubscriptions(subs); err != nil {
		t.Fatal(err)
	}
	fc := &fakeCore{running: true}
	rt := &appRuntime{core: fc, coreDir: t.TempDir(), proxyURLs: func() []string { return nil }}
	path := func(id string) string { return filepath.Join(rt.coreDir, "providers", id+".txt") }
	if err := configstore.WriteProvider(path("same"), []byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := configstore.WriteProvider(path("changed"), []byte("proxies:\n  - name: old\n")); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		rec := postJSON(rt.handleSubsUpdate, "{}")
		if rec.Code != http.StatusOK || fc.reloads != 1 || rt.routingEpoch.Load() != 1 {
			t.Fatalf("batch %d: HTTP %d reloads=%d epoch=%d", i, rec.Code, fc.reloads, rt.routingEpoch.Load())
		}
		for _, sub := range subs {
			data, err := configstore.ReadProvider(path(sub.ID))
			got := mustSub(t, sub.ID)
			wantCount := 1
			if sub.ID == "same" {
				wantCount = sub.NodeCount
			}
			if err != nil || string(data) != body || got.LastError != "" || got.UpdatedAt.IsZero() || got.NodeCount != wantCount {
				t.Fatalf("batch %d: %s count=%d err=%v", i, sub.ID, got.NodeCount, err)
			}
		}
	}
}

func TestScheduledReloadFailureRestoresCacheAndRetries(t *testing.T) {
	useTempConfig(t)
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
	const body = "proxies:\n  - {name: new, type: http, server: 127.0.0.1, port: 1}\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, body)
	}))
	defer srv.Close()
	subs := []configstore.Subscription{
		{ID: "first", URL: srv.URL, Enabled: true, NodeCount: 3},
		{ID: "second", URL: srv.URL, Enabled: true},
		{ID: "unchanged", URL: srv.URL, Enabled: true, NodeCount: 5},
	}
	if err := configstore.SaveSubscriptions(subs); err != nil {
		t.Fatal(err)
	}
	rt := &appRuntime{core: &fakeCore{running: true, failReloads: 1}, coreDir: t.TempDir(), proxyURLs: func() []string { return nil }}
	path := filepath.Join(rt.coreDir, "providers", "first.txt")
	if err := configstore.WriteAtomic(path, []byte("old")); err != nil {
		t.Fatal(err)
	}
	samePath := filepath.Join(rt.coreDir, "providers", "unchanged.txt")
	if err := configstore.WriteProvider(samePath, []byte(body)); err != nil {
		t.Fatal(err)
	}
	rec := postJSON(rt.handleSubsUpdate, "{}")
	raw, err := os.ReadFile(path)
	_, missing := os.Stat(filepath.Join(rt.coreDir, "providers", "second.txt"))
	if err != nil || string(raw) != "old" || !os.IsNotExist(missing) || rec.Code == 200 || mustSub(t, "first").NodeCount != 3 || !mustSub(t, "second").UpdatedAt.IsZero() {
		t.Fatalf("failed batch: HTTP %d, cache=%s err=%v second=%v", rec.Code, raw, err, missing)
	}
	same := mustSub(t, "unchanged")
	raw, err = configstore.ReadProvider(samePath)
	if err != nil || string(raw) != body || same.NodeCount != 5 || same.LastError != "" {
		t.Fatalf("rollback affected unchanged provider: count=%d error=%q read=%v", same.NodeCount, same.LastError, err)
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
