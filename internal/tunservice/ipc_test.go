package tunservice

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestIPCAuthAndPathGuards(t *testing.T) {
	root := t.TempDir()
	coreDir := filepath.Join(root, "core")
	if err := os.MkdirAll(coreDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := buildSleeper(t, coreDir)
	sum := fileSum(t, bin)
	token := bytes32(7)
	srv, err := Listen(Options{
		Token:           token,
		AuthorizedRoots: []string{root},
		TrustedHashes:   []string{sum},
		WatchInterval:   20 * time.Millisecond,
		Grace:           40 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	if err := ValidateLaunch(bin, coreDir, []string{root}, []string{sum}); err != nil {
		t.Fatalf("validate %v bin %s core %s root %s", err, bin, coreDir, root)
	}
	client := Client{BaseURL: srv.Addr(), Token: token}
	ctx := context.Background()
	if err := (Client{BaseURL: srv.Addr(), Token: bytes32(1)}).Start(ctx, bin, coreDir, os.Getpid()); err != ErrBadToken {
		t.Fatalf("bad token %v", err)
	}
	outside := buildSleeper(t, t.TempDir())
	if err := client.Start(ctx, outside, coreDir, os.Getpid()); err == nil {
		t.Fatal("outside binary accepted")
	}
	sep := string(filepath.Separator)
	if err := client.Start(ctx, coreDir+sep+".."+sep+"core"+sep+BinaryName(), coreDir, os.Getpid()); err == nil {
		t.Fatal("traversal accepted")
	}
	evil := filepath.Join(coreDir, "not-mihomo")
	if err := os.WriteFile(evil, []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := client.Start(ctx, evil, coreDir, os.Getpid()); err == nil {
		t.Fatal("wrong name accepted")
	}
	// When the child exits but the owner remains alive, the helper must
	// clear the finished command before the next launch.
	if err := client.Start(ctx, bin, coreDir, os.Getpid()); err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	child := srv.cmd
	srv.mu.Unlock()
	if child == nil {
		t.Fatal("missing child")
	}
	if child.Path == bin || child.Dir != filepath.Dir(child.Path) || child.Dir == coreDir || fileSum(t, child.Path) != sum {
		t.Fatalf("started core is not the approved staged image: %s (cwd %s)", child.Path, child.Dir)
	}
	if len(child.Args) != 5 || child.Args[1] != "-d" || child.Args[2] != coreDir || child.Args[3] != "-f" || child.Args[4] != filepath.Join(coreDir, "config.yaml") {
		t.Fatalf("staged launch did not retain the configured data location: %v", child.Args)
	}
	// A later launch of other bytes must not replace the running instance.
	original := filepath.Join(coreDir, "original")
	if err := os.Rename(bin, original); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("MZ\x00different fixture"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := client.Start(ctx, bin, coreDir, os.Getpid()); !errors.Is(err, ErrDenied) || !strings.Contains(err.Error(), ErrBadBinary.Error()) {
		t.Fatalf("different bytes not denied: %v", err)
	}
	if got := fileSum(t, child.Path); got != sum {
		t.Fatalf("running stage changed: %s want %s", got, sum)
	}
	if err := os.Remove(bin); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(original, bin); err != nil {
		t.Fatal(err)
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	for until := time.Now().Add(3 * time.Second); ; {
		running, err := client.Running(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !running {
			break
		}
		if time.Now().After(until) {
			t.Fatal("helper still reports exited child")
		}
		time.Sleep(20 * time.Millisecond)
	}
	assertStageRemoved(t, child.Path)
	owner := startOwner(t)
	if err := client.Start(ctx, bin, coreDir, owner.Process.Pid); err != nil {
		t.Fatalf("start %v", err)
	}
	srv.mu.Lock()
	child = srv.cmd
	srv.mu.Unlock()
	if child == nil {
		t.Fatal("missing watchdog child")
	}
	if err := owner.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = owner.Wait()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		running, err := client.Running(ctx)
		if err == nil && !running {
			if err := srv.Close(); err != nil {
				t.Fatal(err)
			}
			assertStageRemoved(t, child.Path)
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("watchdog left mihomo running")
}

func TestTokenFileIsOwnerOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	if err := WriteTokenFile(path, bytes32(3)); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %o", info.Mode().Perm())
	}
}

func assertStageRemoved(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stage left after process exit: %s: %v", path, err)
	}
}

// Re-execute the test binary as a benign sleeping fixture, so these tests also
// work with a cross-built test binary on a target without a Go toolchain.
func TestMain(m *testing.M) {
	if (len(os.Args) == 5 && os.Args[1] == "-d" && os.Args[3] == "-f") ||
		(len(os.Args) == 2 && os.Args[1] == "--tun-test-owner") {
		time.Sleep(time.Hour)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func buildSleeper(t *testing.T, coreDir string) string {
	t.Helper()
	src, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out := filepath.Join(coreDir, BinaryName())
	f, err := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(f, in)
	if err := errors.Join(err, f.Close()); err != nil {
		t.Fatal(err)
	}
	return out
}

func fileSum(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func bytes32(fill byte) []byte {
	buf := make([]byte, 32)
	for i := range buf {
		buf[i] = fill
	}
	return buf
}

func startOwner(t *testing.T) *exec.Cmd {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, "--tun-test-owner")
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	return cmd
}
