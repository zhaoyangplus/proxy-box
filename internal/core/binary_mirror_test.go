package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBuildMirrorSourcesOrder(t *testing.T) {
	primary := "https://github.com/MetaCubeX/mihomo/releases/download/v1.19.34/mihomo.zip"
	sources := buildMirrorSources(primary, []string{"https://m1.example", "https://m2.example/"}, "https://custom.example")
	if len(sources) != 5 {
		t.Fatalf("len=%d sources=%+v", len(sources), sources)
	}
	want := []struct {
		url      string
		slow     bool
		isMirror bool
	}{
		{"https://custom.example/" + primary, true, true},
		{primary, true, false},
		{"https://m1.example/" + primary, true, true},
		{"https://m2.example/" + primary, true, true},
		{primary, false, false},
	}
	for i, w := range want {
		if sources[i].url != w.url || sources[i].allowSlowAbort != w.slow || sources[i].isMirror != w.isMirror {
			t.Fatalf("source[%d] = %+v, want %+v", i, sources[i], w)
		}
	}
}

func TestLookupAssetAllSixTargets(t *testing.T) {
	targets := [][2]string{
		{"windows", "amd64"},
		{"windows", "arm64"},
		{"darwin", "amd64"},
		{"darwin", "arm64"},
		{"linux", "amd64"},
		{"linux", "arm64"},
	}
	for _, tc := range targets {
		spec, ok := LookupAsset(tc[0], tc[1])
		if !ok {
			t.Fatalf("missing asset for %s/%s", tc[0], tc[1])
		}
		wantName := "mihomo"
		if tc[0] == "windows" {
			wantName += ".exe"
		}
		if spec.URL != releaseBase+spec.Name || len(spec.SHA256) != 64 || len(spec.BinarySHA256) != 64 || spec.Size <= 0 || spec.FileName != wantName {
			t.Fatalf("bad spec for %s/%s: %+v", tc[0], tc[1], spec)
		}
	}
	if _, ok := LookupAsset("plan9", "amd64"); ok {
		t.Fatal("unexpected plan9 asset")
	}
}

func TestEnsureBinaryMirrorFallbackOnSlowAndBadHash(t *testing.T) {
	restoreCurlLookup(t, func() (string, error) { return "", exec.ErrNotFound })
	restoreExec(t, filepath.Join(t.TempDir(), "ProxyBox.exe"))
	isolatePlatformCore(t)

	archiveBytes, binaryBody := makeHostArchive(t, "mirror-ok")
	pinTestArchive(t, archiveBytes, binaryBody)

	restoreLimits(t, 5*time.Second, 15*time.Second, 2)
	oldWin, oldMin := downloadSlowWindow, downloadMinSpeed
	downloadSlowWindow, downloadMinSpeed = 160*time.Millisecond, 64*1024
	t.Cleanup(func() {
		downloadSlowWindow, downloadMinSpeed = oldWin, oldMin
	})

	var slowHits, badHits, goodHits atomic.Int32
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slowHits.Add(1)
		w.WriteHeader(http.StatusOK)
		tick := time.NewTicker(40 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-tick.C:
				_, _ = w.Write([]byte("x"))
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
			}
		}
	}))
	defer slowSrv.Close()

	badMirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		badHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("<html>502 Bad Gateway</html>"))
	}))
	defer badMirror.Close()

	goodMirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goodHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(archiveBytes)
	}))
	defer goodMirror.Close()

	oldSources := directSourceURLs
	directSourceURLs = func() []assetSource {
		return []assetSource{
			{url: slowSrv.URL, attempts: 1, allowSlowAbort: true, isMirror: false},
			{url: badMirror.URL, attempts: 1, allowSlowAbort: true, isMirror: true},
			{url: goodMirror.URL, attempts: 1, allowSlowAbort: true, isMirror: true},
		}
	}
	t.Cleanup(func() { directSourceURLs = oldSources })

	dir := t.TempDir()
	got, err := ensureStandardBinary(context.Background(), dir, nil, nil)
	if err != nil {
		t.Fatalf("EnsureBinary failed: %v", err)
	}
	if slowHits.Load() < 1 || badHits.Load() < 1 || goodHits.Load() < 1 {
		t.Fatalf("hits slow=%d bad=%d good=%d", slowHits.Load(), badHits.Load(), goodHits.Load())
	}
	body, err := os.ReadFile(got)
	if err != nil || !bytes.Equal(body, binaryBody) {
		t.Fatalf("extracted body mismatch err=%v len=%d", err, len(body))
	}
	if leftover(t, dir, BinaryFileName) {
		t.Fatal("temp file left behind")
	}
}

func TestEnsureBinaryFinalFallbackAllowsSlowTransfer(t *testing.T) {
	restoreCurlLookup(t, func() (string, error) { return "", exec.ErrNotFound })
	restoreExec(t, filepath.Join(t.TempDir(), "ProxyBox.exe"))
	isolatePlatformCore(t)

	archiveBytes, binaryBody := makeHostArchive(t, "patient-fallback")
	pinTestArchive(t, archiveBytes, binaryBody)

	restoreLimits(t, 5*time.Second, 15*time.Second, 1)
	oldWin, oldMin := downloadSlowWindow, downloadMinSpeed
	downloadSlowWindow, downloadMinSpeed = 80*time.Millisecond, 10<<20 // impossibly high threshold
	t.Cleanup(func() {
		downloadSlowWindow, downloadMinSpeed = oldWin, oldMin
	})

	slowOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		mid := len(archiveBytes) / 2
		_, _ = w.Write(archiveBytes[:mid])
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		time.Sleep(180 * time.Millisecond)
		_, _ = w.Write(archiveBytes[mid:])
	}))
	defer slowOK.Close()

	oldSources := directSourceURLs
	directSourceURLs = func() []assetSource {
		return []assetSource{
			{url: slowOK.URL, attempts: 1, allowSlowAbort: false, isMirror: false},
		}
	}
	t.Cleanup(func() { directSourceURLs = oldSources })

	dir := t.TempDir()
	got, err := ensureStandardBinary(context.Background(), dir, nil, nil)
	if err != nil {
		t.Fatalf("final fallback should not abort on low speed: %v", err)
	}
	body, err := os.ReadFile(got)
	if err != nil || !bytes.Equal(body, binaryBody) {
		t.Fatalf("extracted body mismatch err=%v", err)
	}
}

func TestCoreDownloadChecksExtractedBytesBeforeReplacing(t *testing.T) {
	restoreCurlLookup(t, func() (string, error) { return "", exec.ErrNotFound })
	dir := t.TempDir()
	dest := filepath.Join(dir, BinaryFileName)
	previous := hostPayload("previous-installed-version")
	if err := os.WriteFile(dest, previous, 0755); err != nil {
		t.Fatal(err)
	}
	archive, _ := makeHostArchive(t, "new-archive-with-unexpected-core")
	pinTestArchive(t, archive, hostPayload("expected-core"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive)
	}))
	defer srv.Close()
	if _, err := downloadAndInstallSource(t.Context(), dir, assetSource{url: srv.URL, attempts: 1}, "", nil); !errors.Is(err, ErrHashMismatch) {
		t.Fatalf("expected extracted executable checksum failure, got %v", err)
	}
	if data, err := os.ReadFile(dest); err != nil || !bytes.Equal(data, previous) {
		t.Fatalf("previous core changed: %v", err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || files[0].Name() != BinaryFileName {
		t.Fatalf("temporary files remain: %v, %v", files, err)
	}
}

func pinTestArchive(t *testing.T, archive, binary []byte) {
	t.Helper()
	oldArchive, oldBinary := AssetSHA256, assetBinarySHA
	a, b := sha256.Sum256(archive), sha256.Sum256(binary)
	AssetSHA256, assetBinarySHA = hex.EncodeToString(a[:]), hex.EncodeToString(b[:])
	t.Cleanup(func() { AssetSHA256, assetBinarySHA = oldArchive, oldBinary })
}

func makeHostArchive(t *testing.T, tag string) ([]byte, []byte) {
	t.Helper()
	bin := hostPayload(tag)
	if currentCore.Archive == archiveGz {
		var buf bytes.Buffer
		gw := gzip.NewWriter(&buf)
		if _, err := gw.Write(bin); err != nil {
			t.Fatal(err)
		}
		if err := gw.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes(), bin
	}
	tmp := filepath.Join(t.TempDir(), "test.zip")
	entry := "mihomo-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		entry += ".exe"
	}
	writeZip(t, tmp, map[string]string{entry: string(bin)})
	data, err := os.ReadFile(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(entry, ".exe") && runtime.GOOS == "windows" {
		t.Fatal("bad zip entry")
	}
	return data, bin
}
