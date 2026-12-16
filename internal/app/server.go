package app

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"proxy-box/internal/brand"
	"proxy-box/internal/configstore"
	"proxy-box/internal/detector"
	"proxy-box/internal/singleinstance"
	"proxy-box/internal/updater"
	"proxy-box/internal/web"
)

type serverOptions struct {
	listen, origin, cert, key, passwordFile string
}

// Only a loopback listener can delegate transport security to a reverse proxy.
// Forwarded headers never decide which Host, Origin or cookie policy is trusted.
func (o serverOptions) browserOrigin() (*url.URL, error) {
	host, port, err := net.SplitHostPort(o.listen)
	ip := net.ParseIP(host)
	n, parseErr := strconv.Atoi(port)
	if err != nil || parseErr != nil || ip == nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
		return nil, errors.New("--listen must be an IP:port, for example 127.0.0.1:8787")
	}
	if (o.cert == "") != (o.key == "") {
		return nil, errors.New("supply both --tls-cert and --tls-key")
	}
	if !ip.IsLoopback() && o.cert == "" {
		return nil, errors.New("non-loopback management requires --tls-cert and --tls-key, or use a loopback listener behind an HTTPS reverse proxy")
	}
	if o.origin != "" {
		u, err := url.Parse(o.origin)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.HasSuffix(u.Host, ":") {
			return nil, errors.New("--origin must be an HTTPS origin without a path, for example https://box.example.com")
		}
		if p := u.Port(); p != "" {
			n, err := strconv.Atoi(p)
			if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != p {
				return nil, errors.New("invalid --origin port")
			}
		}
		u.Path = ""
		u.Host = strings.ToLower(u.Host)
		if u.Port() == "443" {
			u.Host = strings.TrimSuffix(u.Host, ":443")
		}
		return u, nil
	}
	if ip.IsUnspecified() {
		return nil, errors.New("set --origin to the browser's HTTPS origin when binding all interfaces")
	}
	scheme := "http"
	if o.cert != "" {
		scheme = "https"
	}
	addr := net.JoinHostPort(ip.String(), strconv.Itoa(n))
	if scheme == "https" && n == 443 || scheme == "http" && n == 80 {
		addr = strings.TrimSuffix(addr, ":"+port)
	}
	return &url.URL{Scheme: scheme, Host: addr}, nil
}

func serverPassword(path string) ([32]byte, error) {
	var empty [32]byte
	if path == "" {
		dir, err := configstore.BaseDir()
		if err != nil {
			return empty, err
		}
		path = filepath.Join(dir, "server-password")
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err == nil {
			token, err := web.NewSessionToken()
			if err == nil {
				_, err = fmt.Fprintln(f, token)
			}
			if err = errors.Join(err, f.Close()); err != nil {
				return empty, err
			}
		} else if !errors.Is(err, os.ErrExist) {
			return empty, err
		}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return empty, err
	}
	if !info.Mode().IsRegular() || info.Size() > 1024 || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		return empty, fmt.Errorf("use a regular private password file (chmod 600): %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return empty, err
	}
	password := strings.TrimRight(string(data), "\r\n")
	if len(password) < 16 || len(password) > 512 || strings.ContainsAny(password, "\r\n") {
		return empty, errors.New("provide a single administrator password of 16–512 bytes")
	}
	fmt.Fprintln(os.Stderr, "Administrator password file:", path)
	return sha256.Sum256([]byte(password)), nil
}

func runServer(o serverOptions, appVersion string) error {
	origin, err := o.browserOrigin()
	if err != nil {
		return err
	}
	var cert tls.Certificate
	if o.cert != "" {
		cert, err = tls.LoadX509KeyPair(o.cert, o.key)
		if err != nil {
			return err
		}
	}
	lock, err := singleinstance.Acquire(singleinstance.Options{Title: appWindowTitle})
	if err != nil {
		return err
	}
	defer lock.Release()
	ln, err := net.Listen("tcp", o.listen)
	if err != nil {
		return err
	}
	defer ln.Close()
	digest, err := serverPassword(o.passwordFile)
	if err != nil {
		return err
	}
	hub := newSSEHub()
	rt, err := newAppRuntime(hub)
	if err != nil {
		return err
	}
	rt.serverMode = true
	rt.detect = detector.DetectServer
	rt.proxyURLs = func() []string {
		var builtin string
		if st := rt.core.Status(); st.Running && st.Ports.Mixed > 0 {
			builtin = fmt.Sprintf("http://127.0.0.1:%d", st.Ports.Mixed)
		}
		return collectCandidateProxies(builtin, "", os.Getenv)
	}
	rt.restore, rt.restoreApps, rt.setProxy = nil, nil, nil
	mux := newWebMux(hub, rt, updater.New(appVersion), nil, nil)
	handler, err := web.NewServerHandler(origin, digest, mux)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	srv := &http.Server{
		Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second,
		IdleTimeout: 90 * time.Second, MaxHeaderBytes: 32 << 10,
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	if o.cert != "" {
		srv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	}
	sched := startSubScheduler(rt)
	defer rt.Shutdown()
	defer sched.Stop()
	bootDone := make(chan struct{})
	go func() {
		defer close(bootDone)
		boot, stop := context.WithTimeout(ctx, 3*time.Minute)
		defer stop()
		if _, _, err := rt.StartEnabled(boot); err != nil && ctx.Err() == nil {
			fmt.Fprintln(os.Stderr, "Core startup:", startFailure(err))
			rt.broadcastCore("error", startFailure(err), 0, 0)
		}
	}()
	go startLiveWatcher(ctx, hub, nil, rt)
	done := make(chan error, 1)
	go func() {
		if o.cert != "" {
			done <- srv.ServeTLS(ln, "", "")
		} else {
			done <- srv.Serve(ln)
		}
	}()
	fmt.Fprintf(os.Stderr, "%s %s · %s (listening on %s)\n", brand.Current().AppName, appVersion, origin, ln.Addr())
	select {
	case <-ctx.Done():
	case err = <-done:
		cancel()
	}
	timeout, stop := context.WithTimeout(context.Background(), 8*time.Second)
	defer stop()
	if srv.Shutdown(timeout) != nil {
		_ = srv.Close()
	}
	<-bootDone
	return err
}
