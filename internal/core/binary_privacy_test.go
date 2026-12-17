//go:build stealth

package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPrivacyEnsureNeverDownloads(t *testing.T) {
	// Catch even a raw proxy reachability probe, not just an HTTP request.
	proxy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer proxy.Close()
	oldSources := directSourceURLs
	directSourceURLs = func() []assetSource { panic("Privacy tried to select download sources") }
	t.Cleanup(func() { directSourceURLs = oldSources })
	restoreCurlLookup(t, func() (string, error) { panic("Privacy tried to run a downloader") })
	progress := func(int64, int64) { t.Error("Privacy reported a network download") }
	coreDir := t.TempDir()
	exeDir := t.TempDir()
	restoreExec(t, filepath.Join(exeDir, "ProxyBox-Privacy.exe"))
	for _, dir := range []string{coreDir, exeDir} {
		if err := os.WriteFile(filepath.Join(dir, BinaryFileName), hostPayload("old or tampered"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	got, err := EnsureBinary(t.Context(), coreDir, []string{"http://" + proxy.Addr().String()}, progress)
	if HasEmbeddedBinary() {
		if err != nil || got != filepath.Join(coreDir, BinaryFileName) || hashFile(t, got) != currentCore.BinarySHA256 {
			t.Fatalf("packaged launch did not install the pinned core: %q %v", got, err)
		}
		if _, err := ImportBinary(got, coreDir); !errors.Is(err, ErrEmbeddedBinaryManaged) {
			t.Fatalf("packaged import = %v", err)
		}
	} else {
		if got != "" || !errors.Is(err, ErrPrivacyCoreUnavailable) || !errors.Is(err, ErrHashMismatch) {
			t.Fatalf("source build accepted a bogus local core: %q %v", got, err)
		}
		if _, err := ImportBinary(filepath.Join(exeDir, BinaryFileName), coreDir); !errors.Is(err, ErrHashMismatch) {
			t.Fatalf("source build accepted an unverified import: %v", err)
		}
	}
	if err := proxy.(*net.TCPListener).SetDeadline(time.Now().Add(20 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if conn, err := proxy.Accept(); err == nil {
		conn.Close()
		t.Fatal("Privacy contacted a candidate proxy")
	} else if netErr, ok := err.(net.Error); !ok || !netErr.Timeout() {
		t.Fatal(err)
	}
}

func TestPrivacySourceResolvesVerifiedLocalCore(t *testing.T) {
	coreDir := t.TempDir()
	exeDir := t.TempDir()
	restoreExec(t, filepath.Join(exeDir, "host"))
	body := hostPayload("pinned test core")
	checksum := fmt.Sprintf("%x", sha256.Sum256(body))
	sibling := filepath.Join(exeDir, BinaryFileName)
	if err := os.WriteFile(sibling, body, 0755); err != nil {
		t.Fatal(err)
	}
	if got, err := ensureLocalPrivacyBinary(t.Context(), coreDir, checksum); err != nil || got != sibling {
		t.Fatalf("local lookup = %q, %v", got, err)
	}
	archive := filepath.Join(t.TempDir(), "core.zip")
	writeZip(t, archive, map[string]string{BinaryFileName: string(body)})
	dest, err := importBinaryWithHash(archive, coreDir, checksum)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := ensureLocalPrivacyBinary(t.Context(), coreDir, checksum); err != nil || got != dest {
		t.Fatalf("imported lookup = %q, %v", got, err)
	}
}

func TestEmbeddedMihomoRepairsButDoesNotRewriteVerifiedFile(t *testing.T) {
	body := hostPayload("pinned test core")
	checksum := fmt.Sprintf("%x", sha256.Sum256(body))
	payload := gzipFixture(t, body)
	coreDir := filepath.Join(t.TempDir(), "new core directory")
	dest := filepath.Join(coreDir, BinaryFileName)
	if got, err := ensureEmbeddedBinary(t.Context(), coreDir, payload, checksum); err != nil || got != dest {
		t.Fatalf("first extraction = %q, %v", got, err)
	}
	check := func() os.FileInfo {
		t.Helper()
		actual, err := os.ReadFile(dest)
		if err != nil || !bytes.Equal(actual, body) {
			t.Fatalf("incorrect core bytes: %v", err)
		}
		info, err := os.Stat(dest)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0755 {
			t.Fatalf("core mode = %o", info.Mode().Perm())
		}
		return info
	}
	before := check()
	if _, err := ensureEmbeddedBinary(t.Context(), coreDir, payload, checksum); err != nil {
		t.Fatal(err)
	}
	if after := check(); !os.SameFile(before, after) || before.Mode() != after.Mode() || before.ModTime() != after.ModTime() {
		t.Fatal("verified file was replaced or its metadata changed")
	}
	if err := os.WriteFile(dest, hostPayload("old core with the right header"), 0755); err != nil {
		t.Fatal(err)
	}
	if got, err := ensureEmbeddedBinary(t.Context(), coreDir, payload, checksum); err != nil || got != dest {
		t.Fatalf("repair = %q, %v", got, err)
	}
	check()
}

func TestEmbeddedMihomoCorruptionFailsClosed(t *testing.T) {
	coreDir := t.TempDir()
	dest := filepath.Join(coreDir, BinaryFileName)
	body := hostPayload("previous version")
	if err := os.WriteFile(dest, body, 0755); err != nil {
		t.Fatal(err)
	}
	checksum := fmt.Sprintf("%x", sha256.Sum256(hostPayload("expected")))
	payload := gzipFixture(t, hostPayload("wrong payload"))
	if got, err := ensureEmbeddedBinary(t.Context(), coreDir, payload, checksum); got != "" || !errors.Is(err, ErrHashMismatch) {
		t.Fatalf("wrong payload = %q, %v", got, err)
	}
	if got, err := ensureEmbeddedBinary(t.Context(), coreDir, payload[:len(payload)-3], checksum); got != "" || err == nil {
		t.Fatalf("truncated payload = %q, %v", got, err)
	}
	actual, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(actual, body) {
		t.Fatalf("failed install modified the previous file: %v", err)
	}
	if files, err := filepath.Glob(filepath.Join(coreDir, ".core-install-*")); err != nil || len(files) != 0 {
		t.Fatalf("partial files: %v (%v)", files, err)
	}
}

func TestEmbeddedMihomoDoesNotFollowCachedSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks generally requires special permissions on Windows")
	}
	body := hostPayload("pinned test core")
	checksum := fmt.Sprintf("%x", sha256.Sum256(body))
	coreDir := t.TempDir()
	target := filepath.Join(t.TempDir(), "outside-core")
	if err := os.WriteFile(target, body, 0755); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(coreDir, BinaryFileName)
	if err := os.Symlink(target, dest); err != nil {
		t.Fatal(err)
	}
	got, err := ensureEmbeddedBinary(t.Context(), coreDir, gzipFixture(t, body), checksum)
	if err != nil || got != dest {
		t.Fatalf("replace cached symlink: %q %v", got, err)
	}
	if info, err := os.Lstat(dest); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("installed core is not a regular file: %v %v", info, err)
	}
	if original, err := os.ReadFile(target); err != nil || !bytes.Equal(original, body) {
		t.Fatalf("symlink target was modified: %v", err)
	}
}

func TestEmbeddedMihomoConcurrentInstallAndCancel(t *testing.T) {
	coreDir := t.TempDir()
	body := hostPayload("pinned concurrent core")
	checksum := fmt.Sprintf("%x", sha256.Sum256(body))
	payload := gzipFixture(t, body)
	lock, err := lockMihomoInstall(t.Context(), coreDir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 80*time.Millisecond)
	defer cancel()
	_, err = ensureEmbeddedBinary(ctx, coreDir, payload, checksum)
	if closeErr := lock.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("installer ignored a held lock or its deadline: %v", err)
	}
	var wg sync.WaitGroup
	const callers = 6
	installed := make(chan os.FileInfo, callers)
	for range callers {
		wg.Go(func() {
			path, err := ensureEmbeddedBinary(t.Context(), coreDir, payload, checksum)
			if err != nil {
				t.Errorf("concurrent install: %v", err)
				return
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Error(err)
				return
			}
			installed <- info
		})
	}
	wg.Wait()
	close(installed)
	var first os.FileInfo
	for info := range installed {
		if first != nil && !os.SameFile(first, info) {
			t.Fatal("concurrent caller replaced the verified file")
		}
		first = info
	}
	if files, err := os.ReadDir(coreDir); err != nil || len(files) != 2 {
		t.Fatalf("expected one core and one lock file: %v (%v)", files, err)
	}
}

func gzipFixture(t *testing.T, body []byte) string {
	t.Helper()
	var buf strings.Builder
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}
