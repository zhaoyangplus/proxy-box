package main

import (
	"reflect"
	"testing"
)

func TestCollectCandidateProxies(t *testing.T) {
	env := map[string]string{
		"HTTPS_PROXY": "http://127.0.0.1:7890/",
		"http_proxy":  "127.0.0.1:7890",
		"ALL_PROXY":   "socks5://127.0.0.1:1080",
	}
	got := collectCandidateProxies("http://127.0.0.1:7897", "http://127.0.0.1:7897", func(k string) string {
		return env[k]
	})
	want := []string{
		"http://127.0.0.1:7897",
		"http://127.0.0.1:7890/",
		"socks5://127.0.0.1:1080",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}
