package core

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"proxy-box/internal/brand"
	"proxy-box/internal/platform"
)

const (
	ConfigFileName = "config.yaml"

	maxAssetBytes = 64 << 20
)

// LogFileName is the kernel log file beside config.yaml; empty disables log output.
var LogFileName = brand.Current().CoreLogName

var maxEXEBytes int64 = 96 << 20

var (
	ErrHashMismatch = errors.New("sha256 mismatch")
	ErrNoPE         = errors.New("file is not a PE executable")

	currentExecutable = os.Executable
	assetURL          = AssetURL
	assetMirrors      = []string{
		"https://gh-proxy.org/",
		"https://ghfast.top/",
		"https://gh-proxy.com/",
		"https://v6.gh-proxy.org/",
	}
	directSourceURLs    = defaultDirectSources
	lookupCurl          = defaultLookupCurl
	downloadStall       = 30 * time.Second
	downloadSlowWindow  = 12 * time.Second
	downloadMinSpeed    = int64(32 * 1024)
	downloadOverall     = 15 * time.Minute
	downloadAttempts    = 8
	downloadMirrorTries = 2
)

type assetSource struct {
	url            string
	attempts       int
	allowSlowAbort bool
	isMirror       bool
}

func defaultDirectSources() []assetSource {
	if !strings.HasPrefix(assetURL, "https://github.com/") {
		return []assetSource{{
			url:            assetURL,
			attempts:       downloadAttempts,
			allowSlowAbort: false,
		}}
	}
	return buildMirrorSources(assetURL, assetMirrors, os.Getenv("PROXYBOX_MIRROR"))
}

func buildMirrorSources(primary string, mirrors []string, envMirror string) []assetSource {
	var out []assetSource
	seen := map[string]bool{}
	add := func(src assetSource) {
		if src.url == "" {
			return
		}
		if src.allowSlowAbort && seen[src.url] {
			return
		}
		if src.allowSlowAbort {
			seen[src.url] = true
		}
		out = append(out, src)
	}
	if prefix := normalizeMirrorPrefix(envMirror); prefix != "" {
		add(assetSource{
			url:            prefix + primary,
			attempts:       downloadMirrorTries,
			allowSlowAbort: true,
			isMirror:       true,
		})
	}
	// Fast probe of the official GitHub URL first: instant when GitHub is reachable,
	// and hands off to mirrors within ~12s when blocked or throttled.
	add(assetSource{
		url:            primary,
		attempts:       1,
		allowSlowAbort: true,
		isMirror:       false,
	})
	for _, raw := range mirrors {
		prefix := normalizeMirrorPrefix(raw)
		if prefix == "" {
			continue
		}
		add(assetSource{
			url:            prefix + primary,
			attempts:       downloadMirrorTries,
			allowSlowAbort: true,
			isMirror:       true,
		})
	}
	// Final patient fallback without low-speed abort so very slow direct links can still complete.
	out = append(out, assetSource{
		url:            primary,
		attempts:       downloadAttempts,
		allowSlowAbort: false,
		isMirror:       false,
	})
	return out
}

func normalizeMirrorPrefix(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	if !strings.HasSuffix(s, "/") {
		s += "/"
	}
	return s
}

func defaultLookupCurl() (string, error) {
	name := "curl"
	if runtime.GOOS == "windows" {
		name = "curl.exe"
	}
	return exec.LookPath(name)
}

var downloadResumes atomic.Int64

// ProgressFunc reports bytes written. total is the response length, or AssetSize when the response omits it.
type ProgressFunc func(downloaded, total int64)

// EnsureBinary returns the mihomo binary for this OS and architecture.
// It checks beside the current executable, then coreDir, then platform.CoreDir,
// then each reachable proxy URL, then a direct download.
// A downloaded archive must match AssetSHA256, and the binary must match this platform.
func EnsureBinary(ctx context.Context, coreDir string, proxyURLs []string, onProgress ProgressFunc) (string, error) {
	if !haveCore {
		return "", fmt.Errorf("no mihomo asset for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	if p, ok := siblingBinary(); ok {
		return p, nil
	}
	if p, ok := validLocalBinary(filepath.Join(coreDir, BinaryFileName)); ok {
		return p, nil
	}
	if p, ok := platformCoreBinary(); ok {
		return p, nil
	}
	if err := os.MkdirAll(coreDir, 0755); err != nil {
		return "", err
	}
	downloadResumes.Store(0)
	var attempt []error
	for _, proxy := range proxyURLs {
		if strings.TrimSpace(proxy) == "" {
			continue
		}
		if !proxyReachable(ctx, proxy) {
			attempt = append(attempt, fmt.Errorf("%s: unreachable", proxy))
			continue
		}
		path, err := downloadAndInstall(ctx, coreDir, proxy, onProgress)
		if err == nil {
			return path, nil
		}
		if errors.Is(err, ErrHashMismatch) {
			return "", err
		}
		attempt = append(attempt, fmt.Errorf("%s: %w", proxy, err))
	}
	sources := directSourceURLs()
	zipPath := filepath.Join(coreDir, AssetName+".tmp")
	prevURL := ""
	for i, src := range sources {
		if ctx.Err() != nil {
			return "", errors.Join(append(attempt, ctx.Err())...)
		}
		if i > 0 && src.url != prevURL {
			_ = os.Remove(zipPath)
		}
		prevURL = src.url
		path, err := downloadAndInstallSource(ctx, coreDir, src, "", onProgress)
		if err == nil {
			return path, nil
		}
		attempt = append(attempt, fmt.Errorf("%s: %w", sourceLabel(src.url), err))
		if errors.Is(err, ErrHashMismatch) && !src.isMirror && len(sources) == 1 {
			return "", errors.Join(attempt...)
		}
	}
	return "", errors.Join(attempt...)
}

func sourceLabel(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	return u.Host
}

// ImportBinary copies a user-chosen binary into coreDir.
// Windows accepts .exe and .zip. Other systems accept a bare binary, .gz, and .zip, and chmod 0755.
func ImportBinary(srcPath, coreDir string) (string, error) {
	if err := os.MkdirAll(coreDir, 0755); err != nil {
		return "", err
	}
	dest := filepath.Join(coreDir, BinaryFileName)
	if err := importSource(srcPath, dest); err != nil {
		return "", err
	}
	abs, err := filepath.Abs(dest)
	if err != nil {
		return dest, nil
	}
	return abs, nil
}

func importSource(srcPath, dest string) error {
	switch strings.ToLower(filepath.Ext(srcPath)) {
	case ".zip":
		return extractZip(srcPath, dest)
	case ".gz":
		if runtime.GOOS == "windows" {
			return importExtError(srcPath)
		}
		return extractGz(srcPath, dest)
	default:
		if runtime.GOOS == "windows" && strings.ToLower(filepath.Ext(srcPath)) != ".exe" {
			return importExtError(srcPath)
		}
		return installFile(srcPath, dest)
	}
}

func importExtError(srcPath string) error {
	return fmt.Errorf("import %s: want .exe or .zip", filepath.Base(srcPath))
}

func installFile(src, dest string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	return installBinary(dest, f)
}

func siblingBinary() (string, bool) {
	exe, err := currentExecutable()
	if err != nil {
		return "", false
	}
	for _, path := range siblingCandidatePaths(runtime.GOOS, filepath.Dir(exe), BinaryFileName) {
		if found, ok := validLocalBinary(path); ok {
			return found, true
		}
	}
	return "", false
}

func siblingCandidatePaths(goos, exeDir, name string) []string {
	paths := []string{filepath.Join(exeDir, name)}
	if goos == "darwin" {
		paths = append(paths, filepath.Join(exeDir, "..", "Resources", name))
	}
	return paths
}

func platformCoreBinary() (string, bool) {
	dir, err := platform.CoreDir()
	if err != nil {
		return "", false
	}
	return validLocalBinary(filepath.Join(dir, BinaryFileName))
}

func validLocalBinary(path string) (string, bool) {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() || st.Size() < 2 {
		return "", false
	}
	if !binaryHeaderOK(path) {
		return "", false
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return path, true
	}
	return abs, true
}

func proxyReachable(ctx context.Context, proxyURL string) bool {
	u, err := parseProxy(proxyURL)
	if err != nil || u.Host == "" {
		return false
	}
	dialCtx, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(dialCtx, "tcp", u.Host)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func parseProxy(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("empty proxy")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	return url.Parse(raw)
}

func downloadAndInstall(ctx context.Context, coreDir, proxyURL string, onProgress ProgressFunc) (string, error) {
	return downloadAndInstallSource(ctx, coreDir, assetSource{
		url:            assetURL,
		attempts:       downloadAttempts,
		allowSlowAbort: false,
	}, proxyURL, onProgress)
}

func downloadAndInstallSource(ctx context.Context, coreDir string, src assetSource, proxyURL string, onProgress ProgressFunc) (string, error) {
	zipPath := filepath.Join(coreDir, AssetName+".tmp")
	if err := downloadAssetSource(ctx, zipPath, src, proxyURL, onProgress); err != nil {
		if errors.Is(err, ErrHashMismatch) || fileSize(zipPath) > maxAssetBytes {
			_ = os.Remove(zipPath)
		}
		return "", err
	}
	defer os.Remove(zipPath)
	dest := filepath.Join(coreDir, BinaryFileName)
	var extractErr error
	if currentCore.Archive == archiveGz {
		extractErr = extractGz(zipPath, dest)
	} else {
		extractErr = extractZip(zipPath, dest)
	}
	if extractErr != nil {
		return "", extractErr
	}
	return filepath.Abs(dest)
}

func downloadAssetSource(ctx context.Context, dest string, src assetSource, proxyURL string, onProgress ProgressFunc) error {
	if err := fetchURL(ctx, fetchSpec{
		dest:           dest,
		url:            src.url,
		proxyURL:       proxyURL,
		maxBytes:       maxAssetBytes,
		fallbackTotal:  AssetSize,
		attempts:       src.attempts,
		allowSlowAbort: src.allowSlowAbort,
	}, onProgress); err != nil {
		return err
	}
	return verifyAssetHash(dest)
}

// fetchSpec is one resumable HTTP download. fallbackTotal is reported until the response has a length.
type fetchSpec struct {
	dest           string
	url            string
	proxyURL       string
	maxBytes       int64
	fallbackTotal  int64
	attempts       int
	allowSlowAbort bool
}

func fetchAsset(ctx context.Context, dest, proxyURL string, onProgress ProgressFunc) error {
	return fetchURL(ctx, fetchSpec{
		dest:          dest,
		url:           assetURL,
		proxyURL:      proxyURL,
		maxBytes:      maxAssetBytes,
		fallbackTotal: AssetSize,
	}, onProgress)
}

func fetchURL(ctx context.Context, spec fetchSpec, onProgress ProgressFunc) error {
	ctx, cancel := context.WithTimeout(ctx, downloadOverall)
	defer cancel()
	var total atomic.Int64
	total.Store(spec.fallbackTotal)
	report := func() {
		if onProgress != nil {
			onProgress(fileSize(spec.dest), total.Load())
		}
	}
	attempts := spec.attempts
	if attempts <= 0 {
		attempts = downloadAttempts
	}
	curl, err := lookupCurl()
	// curl is preferred because its TLS stack finishes the release asset when net/http stops mid-body.
	if err != nil && !errors.Is(err, exec.ErrNotFound) {
		return err
	}
	report()
	if err == nil {
		return downloadWithRetry(ctx, spec.dest, spec.maxBytes, attempts, spec.allowSlowAbort, report, func(ctx context.Context, _ int64) error {
			return curlAttempt(ctx, curl, spec.dest, spec.proxyURL, spec.url)
		})
	}
	return downloadWithRetry(ctx, spec.dest, spec.maxBytes, attempts, spec.allowSlowAbort, report, func(ctx context.Context, have int64) error {
		return httpAttempt(ctx, spec, have, &total)
	})
}

func downloadWithRetry(ctx context.Context, dest string, maxBytes int64, attempts int, allowSlowAbort bool, report func(), once func(context.Context, int64) error) error {
	var last error
	for attempt := 1; attempt <= attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		have := fileSize(dest)
		if have > maxBytes {
			return fmt.Errorf("asset exceeds %d bytes", maxBytes)
		}
		if have > 0 {
			downloadResumes.Add(1)
		}
		err := watchAttempt(ctx, dest, maxBytes, allowSlowAbort, report, func(ctx context.Context) error {
			return once(ctx, have)
		})
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		last = err
	}
	if last == nil {
		return errors.New("download failed")
	}
	return last
}

func watchAttempt(ctx context.Context, dest string, maxBytes int64, allowSlowAbort bool, report func(), run func(context.Context) error) error {
	attemptCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- run(attemptCtx) }()
	pollBase := downloadStall
	if allowSlowAbort && downloadSlowWindow > 0 && downloadSlowWindow < pollBase {
		pollBase = downloadSlowWindow
	}
	tick := time.NewTicker(stallPoll(pollBase))
	defer tick.Stop()
	last := fileSize(dest)
	changed := time.Now()
	windowStart := changed
	windowBytes := last
	for {
		select {
		case err := <-done:
			report()
			return err
		case <-ctx.Done():
			cancel()
			<-done
			report()
			return ctx.Err()
		case <-tick.C:
			sz := fileSize(dest)
			if sz != last {
				last = sz
				changed = time.Now()
			}
			report()
			if sz > maxBytes {
				cancel()
				<-done
				return fmt.Errorf("asset exceeds %d bytes", maxBytes)
			}
			if time.Since(changed) >= downloadStall {
				cancel()
				<-done
				return fmt.Errorf("download stalled after %s", downloadStall)
			}
			if allowSlowAbort && downloadSlowWindow > 0 && downloadMinSpeed > 0 {
				if elapsed := time.Since(windowStart); elapsed >= downloadSlowWindow {
					delta := sz - windowBytes
					minDelta := int64(float64(downloadMinSpeed) * elapsed.Seconds())
					if delta < minDelta {
						cancel()
						<-done
						rate := int64(float64(delta) / elapsed.Seconds())
						return fmt.Errorf("download too slow (%d B/s < %d B/s)", rate, downloadMinSpeed)
					}
					windowStart = time.Now()
					windowBytes = sz
				}
			}
		}
	}
}

func stallPoll(stall time.Duration) time.Duration {
	poll := stall / 4
	if poll < 10*time.Millisecond {
		poll = 10 * time.Millisecond
	}
	if poll > 100*time.Millisecond {
		poll = 100 * time.Millisecond
	}
	return poll
}

func curlAttempt(ctx context.Context, curl, dest, proxyURL, rawURL string) error {
	args := []string{"-sS", "-L", "--fail", "--connect-timeout", "10", "-C", "-", "-A", brand.Current().UserAgent, "-o", dest, "-x", proxyURL}
	if proxyURL != "" {
		args = append(args, "--noproxy", "")
	}
	args = append(args, rawURL)
	cmd := commandHidden(ctx, curl, args...)
	cmd.Stdout = io.Discard
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			return fmt.Errorf("curl: %w", err)
		}
		return fmt.Errorf("curl: %w: %s", err, msg)
	}
	return nil
}

func httpAttempt(ctx context.Context, spec fetchSpec, have int64, total *atomic.Int64) error {
	client, err := httpClient(spec.proxyURL)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, spec.url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", brand.Current().UserAgent)
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	restart := resp.StatusCode == http.StatusOK
	switch resp.StatusCode {
	case http.StatusOK:
		have = 0
	case http.StatusPartialContent:
	default:
		return fmt.Errorf("download http %d", resp.StatusCode)
	}
	total.Store(responseTotal(resp, have, spec.fallbackTotal))
	flag := os.O_CREATE | os.O_WRONLY
	if restart {
		flag |= os.O_TRUNC
	} else {
		flag |= os.O_APPEND
	}
	f, err := os.OpenFile(spec.dest, flag, 0644)
	if err != nil {
		return err
	}
	limit := spec.maxBytes - have
	n, copyErr := io.Copy(f, io.LimitReader(resp.Body, limit+1))
	syncErr := f.Sync()
	closeErr := f.Close()
	if n > limit {
		return fmt.Errorf("asset exceeds %d bytes", spec.maxBytes)
	}
	if copyErr != nil {
		return copyErr
	}
	return errors.Join(syncErr, closeErr)
}

func responseTotal(resp *http.Response, already, fallback int64) int64 {
	if n, ok := contentRangeSize(resp.Header.Get("Content-Range")); ok {
		return n
	}
	if resp.ContentLength < 0 {
		return fallback
	}
	if resp.StatusCode == http.StatusPartialContent {
		return already + resp.ContentLength
	}
	return resp.ContentLength
}

func contentRangeSize(header string) (int64, bool) {
	_, size, ok := strings.Cut(header, "/")
	if !ok || size == "" || size == "*" {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(size), 10, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func fileSize(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return st.Size()
}

func verifyAssetHash(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	return hashMatches(h.Sum(nil))
}

func hashMatches(sum []byte) error {
	got := hex.EncodeToString(sum)
	if !strings.EqualFold(got, AssetSHA256) {
		return fmt.Errorf("%w: got %s", ErrHashMismatch, got)
	}
	return nil
}

func httpClient(proxyURL string) (*http.Client, error) {
	tr := &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		DisableCompression:    true,
		ForceAttemptHTTP2:     false,
		TLSNextProto:          map[string]func(string, *tls.Conn) http.RoundTripper{},
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
	}
	if proxyURL != "" {
		u, err := parseProxy(proxyURL)
		if err != nil {
			return nil, err
		}
		tr.Proxy = http.ProxyURL(u)
	}
	return &http.Client{Transport: tr}, nil
}

func extractZip(zipPath, dest string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	chosen, err := chooseMember(zr.File)
	if err != nil {
		return err
	}
	rc, err := chosen.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	return installBinary(dest, rc)
}

func extractGz(gzPath, dest string) error {
	f, err := os.Open(gzPath)
	if err != nil {
		return err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer zr.Close()
	return installBinary(dest, io.LimitReader(zr, maxEXEBytes+1))
}

func chooseMember(files []*zip.File) (*zip.File, error) {
	var chosen *zip.File
	n := 0
	for _, f := range files {
		if f.FileInfo().IsDir() {
			continue
		}
		base := filepath.Base(f.Name)
		if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(base), ".exe") {
			continue
		}
		n++
		lower := strings.ToLower(base)
		if strings.Contains(lower, "mihomo") || lower == strings.ToLower(brand.Current().CoreBinaryName) {
			return f, nil
		}
		if chosen == nil {
			chosen = f
		}
	}
	if chosen == nil {
		return nil, fmt.Errorf("zip contains no executable")
	}
	if n > 1 {
		return nil, fmt.Errorf("zip contains %d executables", n)
	}
	return chosen, nil
}

func installBinary(dest string, r io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return err
	}
	tmp := dest + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0755)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(f, io.LimitReader(r, maxEXEBytes+1))
	syncErr := f.Sync()
	closeErr := f.Close()
	if copyErr != nil || syncErr != nil || closeErr != nil {
		_ = os.Remove(tmp)
		return errors.Join(copyErr, syncErr, closeErr)
	}
	if n > maxEXEBytes {
		_ = os.Remove(tmp)
		return fmt.Errorf("executable exceeds %d bytes", maxEXEBytes)
	}
	if !binaryHeaderOK(tmp) {
		_ = os.Remove(tmp)
		return ErrNoPE
	}
	if err := moveReplace(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(dest, 0755); err != nil {
			return err
		}
	}
	return nil
}

func writeFileAtomic(dest string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return err
	}
	tmp := dest + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	syncErr := f.Sync()
	closeErr := f.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil {
		_ = os.Remove(tmp)
		return errors.Join(writeErr, syncErr, closeErr)
	}
	if err := moveReplace(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
