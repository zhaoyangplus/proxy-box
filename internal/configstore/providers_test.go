package configstore

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestProviderProtectionMigratesV1AndSurvivesRestart(t *testing.T) {
	dir := useDir(t)
	const password = "sample-private-password"
	const old = "proxies:\n  - {name: one, password: example-old-credential}\n"
	const next = "proxies:\n  - {name: two, password: example-new-credential}\n"
	path := filepath.Join(dir, "subscriptions.json")
	cache := filepath.Join(dir, "core", "providers", "a.txt")
	change := func(action, pass string) error {
		return ChangeSubscriptionProtection(action, pass, filepath.Join(dir, "core"))
	}
	legacy, err := deriveKey(path, password, make([]byte, 16))
	if err != nil {
		t.Fatal(err)
	}
	envelope := subscriptionEnvelope{Format: legacyVaultFormat, Salt: legacy.salt, Data: legacy.cipher.Seal(nil, nil, []byte(`[{"id":"a","url":"https://example.test/private-link"}]`), []byte(legacyVaultFormat))}
	body, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(path, body); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(cache, []byte(old)); err != nil {
		t.Fatal(err)
	}
	assertProtected := func(want string) {
		t.Helper()
		for _, file := range []string{path, cache} {
			raw, err := os.ReadFile(file)
			if err != nil || bytes.Contains(raw, []byte("credential")) || bytes.Contains(raw, []byte("private-link")) || bytes.Contains(raw, []byte(password)) || bytes.Contains(raw, []byte("AGE-SECRET-KEY-")) {
				t.Fatalf("unsafe file: %s err=%v", file, err)
			}
		}
		if raw, err := ReadProvider(cache); err != nil || string(raw) != want {
			t.Fatalf("provider mismatch: %v", err)
		}
	}
	if err := change("unlock", password); err != nil {
		t.Fatal(err)
	}
	assertProtected(old)
	if err := WriteProvider(cache, []byte(next)); err != nil {
		t.Fatal(err)
	}
	assertProtected(next)
	if err := SaveSubscriptions([]Subscription{{ID: "a", Name: "renamed"}}); err != nil {
		t.Fatal(err)
	}
	SetBaseDir(dir)
	if _, err := ReadProvider(cache); !errors.Is(err, ErrSubscriptionsLocked) {
		t.Fatalf("locked read: %v", err)
	}
	if err := WriteProvider(cache, []byte(old)); !errors.Is(err, ErrSubscriptionsLocked) {
		t.Fatalf("locked write: %v", err)
	}
	if err := change("unlock", "incorrect-password"); err == nil || ProviderSecretKey() != "" {
		t.Fatal("wrong password unlocked the cache")
	}
	if err := change("unlock", password); err != nil {
		t.Fatal(err)
	}
	assertProtected(next)
	if err := change("disable", password); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(cache); err != nil || string(raw) != next || ProviderSecretKey() != "" {
		t.Fatalf("disable: %v", err)
	}
}

func TestProviderProtectionRollsBackPartialConversion(t *testing.T) {
	dir := useDir(t)
	if err := SaveSubscriptions([]Subscription{{ID: "a"}, {ID: "b"}}); err != nil {
		t.Fatal(err)
	}
	first, last := filepath.Join(dir, "providers", "a.txt"), filepath.Join(dir, "providers", "b.txt")
	if err := WriteAtomic(first, []byte("first")); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(last, []byte("-----BEGIN AGE ENCRYPTED FILE-----\ninvalid")); err != nil {
		t.Fatal(err)
	}
	if err := ChangeSubscriptionProtection("enable", "test-failure-password", dir); err == nil {
		t.Fatal("accepted corrupt cache")
	}
	if subs, err := LoadSubscriptions(); err != nil || len(subs) != 2 || SubscriptionProtectionEnabled() {
		t.Fatalf("vault rollback: %v", err)
	}
	if raw, err := os.ReadFile(first); err != nil || string(raw) != "first" {
		t.Fatalf("cache rollback: %v", err)
	}
}
