package app

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
)

func TestSubsRoundTripAndCoreNodeCount(t *testing.T) {
	useTempConfig(t)
	tmpData := t.TempDir()
	tmpHome := filepath.Join(tmpData, "home")
	t.Setenv("LOCALAPPDATA", tmpData)
	t.Setenv("XDG_DATA_HOME", tmpData)
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "proxies:\n  - {name: alpha, type: http, server: 127.0.0.1, port: 1}\n")
	}))
	defer subSrv.Close()

	var providerID string
	controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"providers":{"`+providerID+`":{"proxies":[{},{},{}]}}}`)
	}))
	defer controller.Close()
	port := mustPort(t, controller.URL)

	coreFake := &fakeCore{running: false}
	rt := testAppRuntime(t)
	rt.core = coreFake
	rt.proxyURLs = func() []string { return nil }

	rec := postJSON(rt.handleSubs, `{"id":"../etc/passwd","name":"bad","url":"ftp://example.com/sub"}`)
	if rec.Code == http.StatusOK {
		t.Fatalf("bad url accepted: %s", rec.Body.String())
	}

	rec = postJSON(rt.handleSubs, `{"id":"client-picked","name":"local","url":"`+subSrv.URL+`","enabled":true,"filter":"keep-me"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("create %s", rec.Body.String())
	}
	var created subResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Subscription.ID == "" || created.Subscription.ID == "client-picked" || !subIDRe.MatchString(created.Subscription.ID) {
		t.Fatalf("id = %s", created.Subscription.ID)
	}
	providerID = created.Subscription.ID

	rec = postJSON(rt.handleSubsUpdate, `{"id":"`+created.Subscription.ID+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update %s", rec.Body.String())
	}
	var updated subResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Subscription.NodeCount != 1 || coreFake.reloads != 0 {
		t.Fatalf("count %d reloads %d", updated.Subscription.NodeCount, coreFake.reloads)
	}

	coreFake.running = true
	coreFake.ports = core.Ports{Controller: port, Mixed: 27890, AIDedicated: 27892}
	coreFake.mode = core.ModeRule
	rec = postJSON(rt.handleSubsUpdate, `{"id":"`+created.Subscription.ID+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("second update %s", rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	// The provider is unchanged, but the newly started core can now report
	// its filtered count without reloading.
	if updated.Subscription.NodeCount != 3 || coreFake.reloads != 0 {
		t.Fatalf("count %d reloads %d", updated.Subscription.NodeCount, coreFake.reloads)
	}
	if strings.Contains(rec.Body.String(), configstoreSecret(t)) {
		t.Fatalf("secret in sub response %s", rec.Body.String())
	}

	rtUpdate := httptest.NewRequest(http.MethodPut, "/api/subs", bytes.NewBufferString(`{"id":"`+created.Subscription.ID+`","name":"renamed"}`))
	rec = httptest.NewRecorder()
	rt.updateSubFields(rec, rtUpdate)
	if rec.Code != http.StatusOK {
		t.Fatalf("put %s", rec.Body.String())
	}
	stored, err := configstore.LoadSubscriptions()
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 1 || stored[0].Name != "renamed" || stored[0].Filter != "keep-me" || stored[0].URL != subSrv.URL {
		t.Fatalf("stored = %+v", stored[0])
	}
}

func TestBatchSubUpdateContinuesAfterFailure(t *testing.T) {
	useTempConfig(t)
	tmpData := t.TempDir()
	tmpHome := filepath.Join(tmpData, "home")
	t.Setenv("LOCALAPPDATA", tmpData)
	t.Setenv("XDG_DATA_HOME", tmpData)
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "proxies:\n  - {name: alpha, type: http, server: 127.0.0.1, port: 1}\n")
	}))
	defer good.Close()
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	defer bad.Close()

	subs := []configstore.Subscription{
		{ID: "one", Name: "one", URL: good.URL, Enabled: true},
		{ID: "two", Name: "two", URL: bad.URL, Enabled: true},
		{ID: "three", Name: "three", URL: good.URL, Enabled: true},
	}
	if err := configstore.SaveSubscriptions(subs); err != nil {
		t.Fatal(err)
	}

	controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"providers":{"one":{"proxies":[{},{},{},{}]},"three":{"proxies":[{},{},{},{},{}]}}}`)
	}))
	defer controller.Close()

	coreFake := &fakeCore{
		running: true,
		mode:    core.ModeRule,
		ports:   core.Ports{Controller: mustPort(t, controller.URL)},
	}
	rt := testAppRuntime(t)
	rt.core = coreFake
	rt.proxyURLs = func() []string { return nil }

	rec := postJSON(rt.handleSubsUpdate, `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("batch %s", rec.Body.String())
	}
	var body subsUpdateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Subscriptions) != 3 || len(body.Results) != 3 {
		t.Fatalf("subs %d results %d", len(body.Subscriptions), len(body.Results))
	}
	byID := map[string]configstore.Subscription{}
	for _, sub := range body.Subscriptions {
		byID[sub.ID] = sub
	}
	if byID["one"].NodeCount != 4 || byID["one"].LastError != "" || byID["one"].UpdatedAt.IsZero() {
		t.Fatalf("one = %+v", byID["one"])
	}
	if byID["three"].NodeCount != 5 || byID["three"].LastError != "" || byID["three"].UpdatedAt.IsZero() {
		t.Fatalf("three = %+v", byID["three"])
	}
	if byID["two"].NodeCount != 0 || byID["two"].LastError != "订阅下载失败（HTTP 500）" || !byID["two"].UpdatedAt.IsZero() {
		t.Fatalf("two = %+v", byID["two"])
	}
	want := []subUpdateItem{
		{ID: "one", OK: true},
		{ID: "two", OK: false, Error: "订阅下载失败（HTTP 500）"},
		{ID: "three", OK: true},
	}
	for i, item := range want {
		got := body.Results[i]
		if got.ID != item.ID || got.OK != item.OK || got.Error != item.Error {
			t.Fatalf("result[%d] = %+v", i, got)
		}
	}
	if coreFake.reloads != 1 {
		t.Fatalf("reloads %d", coreFake.reloads)
	}
	stored, err := configstore.LoadSubscriptions()
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 3 || stored[0].LastError != "" || stored[1].LastError != "订阅下载失败（HTTP 500）" || stored[2].LastError != "" {
		t.Fatalf("stored errors = %q %q %q", stored[0].LastError, stored[1].LastError, stored[2].LastError)
	}
	dir := filepath.Join(rt.coreDir, "providers")
	for _, id := range []string{"one", "three"} {
		raw, err := os.ReadFile(filepath.Join(dir, id+".txt"))
		if err != nil || !strings.Contains(string(raw), "alpha") {
			t.Fatalf("%s provider file: %v %s", id, err, raw)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "two.txt")); !os.IsNotExist(err) {
		t.Fatalf("failed subscription wrote a provider file: %v", err)
	}
	if strings.Contains(rec.Body.String(), configstoreSecret(t)) || strings.Contains(rec.Body.String(), `"secret"`) {
		t.Fatalf("secret in batch response %s", rec.Body.String())
	}
}

func TestBatchUpdateSkipsReloadWhenEveryDownloadFails(t *testing.T) {
	useTempConfig(t)
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	t.Setenv("USERPROFILE", filepath.Join(root, "home"))
	t.Setenv("HOME", filepath.Join(root, "home"))
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "blocked", http.StatusForbidden)
	}))
	defer bad.Close()
	if err := configstore.SaveSubscriptions([]configstore.Subscription{
		{ID: "one", Name: "one", URL: bad.URL, Enabled: true},
		{ID: "two", Name: "two", URL: bad.URL, Enabled: true},
	}); err != nil {
		t.Fatal(err)
	}
	fc := &fakeCore{running: true, mode: core.ModeRule}
	rt := testAppRuntime(t)
	rt.core = fc
	rt.coreDir = t.TempDir()
	rt.proxyURLs = func() []string { return nil }
	rec := postJSON(rt.handleSubsUpdate, `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("batch %s", rec.Body.String())
	}
	if fc.reloads != 0 {
		t.Fatalf("reloads %d", fc.reloads)
	}
	var body subsUpdateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Results) != 2 || body.Results[0].OK || body.Results[1].OK {
		t.Fatalf("results %+v", body.Results)
	}
	if body.Results[0].Error != "订阅下载失败（HTTP 403）" {
		t.Fatalf("error %q", body.Results[0].Error)
	}
}

func TestSubscriptionUserAgentReachesOrigin(t *testing.T) {
	useTempConfig(t)
	t.Setenv("LOCALAPPDATA", t.TempDir())
	var mu sync.Mutex
	var uas []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		uas = append(uas, r.Header.Get("User-Agent"))
		mu.Unlock()
		_, _ = io.WriteString(w, "proxies:\n  - {name: alpha, type: http, server: 127.0.0.1, port: 1}\n")
	}))
	defer srv.Close()

	rt := testAppRuntime(t)
	rt.core = &fakeCore{}
	rt.proxyURLs = func() []string { return nil }

	rec := postJSON(rt.handleSubs, `{"name":"custom","url":"`+srv.URL+`","userAgent":" ProxyBoxTest/9 ","filter":"keep","updateIntervalMin":15}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("create custom %s", rec.Body.String())
	}
	var custom subResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &custom); err != nil {
		t.Fatal(err)
	}
	if custom.Subscription.UserAgent != "ProxyBoxTest/9" || custom.Subscription.Filter != "keep" || custom.Subscription.UpdateIntervalMin != 15 {
		t.Fatalf("created = %+v", custom.Subscription)
	}
	rec = postJSON(rt.handleSubsUpdate, `{"id":"`+custom.Subscription.ID+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update custom %s", rec.Body.String())
	}
	if got := lastUA(t, &mu, uas); got != "ProxyBoxTest/9" {
		t.Fatalf("custom ua %q", got)
	}

	rec = postJSON(rt.handleSubs, `{"name":"plain","url":"`+srv.URL+`","enabled":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("create plain %s", rec.Body.String())
	}
	var plain subResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &plain); err != nil {
		t.Fatal(err)
	}
	if plain.Subscription.UserAgent != "" {
		t.Fatalf("plain ua stored %q", plain.Subscription.UserAgent)
	}
	rec = postJSON(rt.handleSubsUpdate, `{"id":"`+plain.Subscription.ID+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update plain %s", rec.Body.String())
	}
	if got := lastUA(t, &mu, uas); got != "clash.meta" {
		t.Fatalf("empty ua %q", got)
	}

	put := httptest.NewRequest(http.MethodPut, "/api/subs", bytes.NewBufferString(`{"id":"`+custom.Subscription.ID+`","name":"renamed"}`))
	rec = httptest.NewRecorder()
	rt.updateSubFields(rec, put)
	if rec.Code != http.StatusOK {
		t.Fatalf("put name %s", rec.Body.String())
	}
	stored := mustSub(t, custom.Subscription.ID)
	if stored.Name != "renamed" || stored.UserAgent != "ProxyBoxTest/9" || stored.Filter != "keep" || stored.URL != srv.URL || stored.UpdateIntervalMin != 15 {
		t.Fatalf("name put changed other fields: %+v", stored)
	}

	put = httptest.NewRequest(http.MethodPut, "/api/subs", bytes.NewBufferString(`{"id":"`+custom.Subscription.ID+`","userAgent":"  "}`))
	rec = httptest.NewRecorder()
	rt.updateSubFields(rec, put)
	if rec.Code != http.StatusOK {
		t.Fatalf("put ua %s", rec.Body.String())
	}
	stored = mustSub(t, custom.Subscription.ID)
	if stored.UserAgent != "" || stored.Name != "renamed" || stored.Filter != "keep" || stored.UpdateIntervalMin != 15 {
		t.Fatalf("ua put = %+v", stored)
	}
	rec = postJSON(rt.handleSubsUpdate, `{"id":"`+custom.Subscription.ID+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update cleared %s", rec.Body.String())
	}
	if got := lastUA(t, &mu, uas); got != "clash.meta" {
		t.Fatalf("cleared ua %q", got)
	}
}

func lastUA(t *testing.T, mu *sync.Mutex, uas []string) string {
	t.Helper()
	mu.Lock()
	defer mu.Unlock()
	if len(uas) == 0 {
		t.Fatal("subscription server saw no request")
	}
	return uas[len(uas)-1]
}

func mustSub(t *testing.T, id string) configstore.Subscription {
	t.Helper()
	subs, err := configstore.LoadSubscriptions()
	if err != nil {
		t.Fatal(err)
	}
	idx := subIndex(subs, id)
	if idx < 0 {
		t.Fatalf("missing %s", id)
	}
	return subs[idx]
}
