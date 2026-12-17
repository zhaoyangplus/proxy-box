package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"proxy-box/internal/configstore"
)

func TestBatchRefreshKeepsSubscriptionProtection(t *testing.T) {
	useTempConfig(t)
	rt := testAppRuntime(t)
	rt.core = &fakeCore{}
	rt.coreDir = t.TempDir()
	rt.proxyURLs = func() []string { return nil }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("proxies:\n  - {name: sample, type: http, server: 127.0.0.1, port: 1}\n"))
	}))
	defer srv.Close()
	sub := configstore.Subscription{ID: "abc", Name: "sample", Enabled: true, URL: srv.URL + "/private-key", UserAgent: "private-agent"}
	if err := configstore.SaveSubscriptions([]configstore.Subscription{sub}); err != nil {
		t.Fatal(err)
	}
	if err := configstore.ChangeSubscriptionProtection("enable", "local-test-password", rt.coreDir); err != nil {
		t.Fatal(err)
	}
	rec := postJSON(rt.handleSubsUpdate, `{}`)
	var body subsUpdateResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &body) != nil || !body.Protected || body.Locked {
		t.Fatal("batch refresh lost the protection state")
	}
	if len(body.Results) != 1 || !body.Results[0].OK || len(body.Subscriptions) != 1 || body.Subscriptions[0].NodeCount != 1 {
		t.Fatal("expected the encrypted subscription to refresh")
	}
	if strings.Contains(rec.Body.String(), "private-") || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("batch refresh exposed a protected field or allowed caching")
	}
}

func TestSubscriptionProtectionRoundTrip(t *testing.T) {
	useTempConfig(t)
	dir, err := configstore.BaseDir()
	if err != nil {
		t.Fatal(err)
	}
	const password = "local-test-password"
	const link = "https://example.test/sub?token=test-private"
	source := configstore.Subscription{ID: "abc", URL: link, UserAgent: "private-agent", Name: "original", Enabled: true}
	if err := configstore.SaveSubscriptions([]configstore.Subscription{source}); err != nil {
		t.Fatal(err)
	}
	rt := &appRuntime{}
	request := func(action, pass string, ok bool) string {
		t.Helper()
		payload, _ := json.Marshal(map[string]string{"action": action, "password": pass, "id": "abc"})
		rec := postJSON(rt.handleSubscriptionProtection, string(payload))
		if (rec.Code == 200) != ok || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: %d", action, rec.Code)
		}
		return rec.Body.String()
	}
	get := func() subsResponse {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.handleSubs(rec, httptest.NewRequest(http.MethodGet, "/api/subs", nil))
		var body subsResponse
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &body) != nil || strings.Contains(rec.Body.String(), "test-private") || strings.Contains(rec.Body.String(), "private-agent") {
			t.Fatal("list leaked a protected field or failed")
		}
		return body
	}
	read := func() []byte {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, "subscriptions.json"))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte("test-private")) || bytes.Contains(raw, []byte(password)) || bytes.Contains(raw, []byte("private-agent")) {
			t.Fatal("encrypted file contains plaintext")
		}
		return raw
	}
	request("enable", "short", false)
	request("enable", password, true)
	before := read()
	if v := get(); !v.Protected || v.Locked || len(v.Subscriptions) != 1 {
		t.Fatal("wrong protection status")
	}
	rec := httptest.NewRecorder()
	rt.handleSubs(rec, httptest.NewRequest(http.MethodPut, "/api/subs", strings.NewReader(`{"id":"abc","name":"changed"}`)))
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "test-private") {
		t.Fatal("protected update failed")
	}
	saved := read()
	if bytes.Equal(before, saved) {
		t.Fatal("protected edit not persisted")
	}
	configstore.SetBaseDir(dir) // simulate the next process
	if v := get(); !v.Locked || len(v.Subscriptions) != 0 {
		t.Fatal("must be locked on restart")
	}
	if err := configstore.SaveSubscriptions(nil); !errors.Is(err, configstore.ErrSubscriptionsLocked) {
		t.Fatalf("locked write %v", err)
	}
	request("unlock", "incorrect", false)
	request("disable", "incorrect", false)
	if !bytes.Equal(read(), saved) {
		t.Fatal("bad password or write changed the file")
	}
	// An altered envelope must never be accepted or replaced by an empty list.
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(saved, &envelope); err != nil {
		t.Fatal(err)
	}
	var data []byte
	if err := json.Unmarshal(envelope["data"], &data); err != nil || len(data) == 0 {
		t.Fatal("empty ciphertext")
	}
	data[len(data)-1] ^= 1
	envelope["data"], _ = json.Marshal(data)
	changed, _ := json.Marshal(envelope)
	path := filepath.Join(dir, "subscriptions.json")
	if err := os.WriteFile(path, changed, 0600); err != nil {
		t.Fatal(err)
	}
	request("unlock", password, false)
	if !bytes.Equal(read(), changed) {
		t.Fatal("tampered file was overwritten")
	}
	if err := os.WriteFile(path, saved, 0600); err != nil {
		t.Fatal(err)
	}
	request("unlock", password, true)
	request("copy", "incorrect", false)
	if !strings.Contains(request("copy", password, true), "test-private") {
		t.Fatal("copy failed")
	}
	request("disable", password, true)
	restored, err := configstore.LoadSubscriptions()
	source.Name = "changed"
	if err != nil || len(restored) != 1 || restored[0] != source {
		t.Fatal("subscription fields did not round-trip")
	}
}
