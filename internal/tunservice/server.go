package tunservice

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"proxy-box/internal/brand"
)

const (
	DefaultWatchInterval = 5 * time.Second
	DefaultGrace         = 3 * time.Second
)

var tokenHeader = brand.Current().IPCAuthHeader

// Options configures a loopback IPC server.
type Options struct {
	Token           []byte
	AuthorizedRoots []string
	TrustedHashes   []string // In-process fixture trust; never read from IPC.
	WatchInterval   time.Duration
	Grace           time.Duration
	StateDir        string
}

// Server is the local TUN helper. It starts only a verified private copy of mihomo.
type Server struct {
	opt       Options
	ln        net.Listener
	http      *http.Server
	mu        sync.Mutex
	cmd       *exec.Cmd
	owner     int
	missed    time.Time
	done      chan struct{}
	closeOnce sync.Once
	launches  sync.WaitGroup
}

// Listen starts a 127.0.0.1 server.
func Listen(opt Options) (*Server, error) {
	if len(opt.Token) != 32 {
		return nil, errors.New("tun token must be 32 bytes")
	}
	if opt.WatchInterval <= 0 {
		opt.WatchInterval = DefaultWatchInterval
	}
	if opt.Grace <= 0 {
		opt.Grace = DefaultGrace
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &Server{opt: opt, ln: ln, done: make(chan struct{})}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/start", s.handleStart)
	mux.HandleFunc("/v1/stop", s.handleStop)
	mux.HandleFunc("/v1/status", s.handleStatus)
	s.http = &http.Server{Handler: mux, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}
	if opt.StateDir != "" {
		if err := WriteTokenFile(filepath.Join(opt.StateDir, "tun-addr"), []byte(ln.Addr().String())); err != nil {
			_ = ln.Close()
			return nil, err
		}
	}
	go s.http.Serve(ln)
	go s.watch()
	return s, nil
}

func (s *Server) Addr() string {
	if s == nil || s.ln == nil {
		return ""
	}
	return s.ln.Addr().String()
}

func (s *Server) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		s.mu.Lock()
		close(s.done)
		s.mu.Unlock()
	})
	s.killCore()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = s.http.Shutdown(ctx)
	// In particular the Windows service must not exit before Wait has reaped
	// the child and released/deleted the stage. No new launches can register.
	s.launches.Wait()
	return nil
}

func (s *Server) authorized(r *http.Request) bool {
	raw, err := hex.DecodeString(r.Header.Get(tokenHeader))
	if err != nil || len(raw) != len(s.opt.Token) {
		subtle.ConstantTimeCompare(s.opt.Token, s.opt.Token)
		return false
	}
	return subtle.ConstantTimeCompare(raw, s.opt.Token) == 1
}

func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !s.authorized(r) {
		http.Error(w, "denied", http.StatusUnauthorized)
		return
	}
	var req struct {
		BinaryPath string `json:"binaryPath"`
		CoreDir    string `json:"coreDir"`
		OwnerPID   int    `json:"ownerPID"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if req.OwnerPID <= 0 || !processAlive(req.OwnerPID) {
		http.Error(w, "owner is not running", http.StatusForbidden)
		return
	}
	coreDir, err := s.launchCoreDir(req.CoreDir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	s.mu.Lock()
	if s.closing() {
		s.mu.Unlock()
		http.Error(w, "helper is stopping", http.StatusServiceUnavailable)
		return
	}
	s.launches.Add(1)
	s.mu.Unlock()
	handedOff := false
	defer func() {
		if !handedOff {
			s.launches.Done()
		}
	}()
	stage, err := prepareCore(req.BinaryPath, coreDir, s.opt.AuthorizedRoots, s.opt.TrustedHashes)
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, ErrBadBinary) || errors.Is(err, ErrBadCoreDir) {
			status = http.StatusForbidden
		}
		http.Error(w, err.Error(), status)
		return
	}
	defer func() {
		if !handedOff {
			stage.cleanup()
		}
	}()
	cmd, logf, err := commandForCore(stage.path, coreDir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer func() {
		if !handedOff && logf != nil {
			_ = logf.Close()
		}
	}()

	s.mu.Lock()
	if s.closing() || r.Context().Err() != nil {
		s.mu.Unlock()
		http.Error(w, "launch cancelled", http.StatusServiceUnavailable)
		return
	}
	if err := cmd.Start(); err != nil {
		s.mu.Unlock()
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	old := s.cmd
	s.cmd = cmd
	s.owner = req.OwnerPID
	s.missed = time.Time{}
	s.mu.Unlock()
	handedOff = true
	go func() {
		defer s.launches.Done()
		_ = cmd.Wait()
		if logf != nil {
			_ = logf.Close()
		}
		stage.cleanup()
		s.mu.Lock()
		if s.cmd == cmd {
			s.cmd = nil
			s.owner = 0
			s.missed = time.Time{}
		}
		s.mu.Unlock()
	}()
	if old != nil && old.Process != nil {
		_ = old.Process.Kill()
	}
	writeJSON(w, map[string]any{"ok": true, "pid": cmd.Process.Pid})
}

func (s *Server) closing() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

// A resident service uses its configured core directory, not a different
// directory selected by an authenticated request. Do not compare string casing
// or symlink spelling; they can describe one directory on the same filesystem.
func (s *Server) launchCoreDir(requested string) (string, error) {
	if err := validateCoreDir(requested, s.opt.AuthorizedRoots); err != nil {
		return "", err
	}
	if s.opt.StateDir == "" {
		return requested, nil
	}
	configured, err := filepath.EvalSymlinks(s.opt.StateDir)
	if err != nil {
		return "", ErrBadCoreDir
	}
	state, err := os.Stat(configured)
	if err != nil || !state.IsDir() {
		return "", ErrBadCoreDir
	}
	got, err := os.Stat(requested)
	if err != nil || !os.SameFile(state, got) {
		return "", ErrBadCoreDir
	}
	return configured, nil
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !s.authorized(r) {
		http.Error(w, "denied", http.StatusUnauthorized)
		return
	}
	s.killCore()
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || !s.authorized(r) {
		http.Error(w, "denied", http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	running := s.cmd != nil && s.cmd.Process != nil
	pid := 0
	if s.cmd != nil && s.cmd.Process != nil {
		pid = s.cmd.Process.Pid
	}
	s.mu.Unlock()
	writeJSON(w, map[string]any{"running": running, "pid": pid})
}

func (s *Server) killCore() {
	s.mu.Lock()
	cmd := s.cmd
	s.cmd = nil
	s.owner = 0
	s.missed = time.Time{}
	s.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (s *Server) watch() {
	tick := time.NewTicker(s.opt.WatchInterval)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case now := <-tick.C:
			s.mu.Lock()
			owner := s.owner
			cmd := s.cmd
			missed := s.missed
			if owner > 0 && cmd != nil && !processAlive(owner) {
				if missed.IsZero() {
					s.missed = now
					missed = now
				}
				if now.Sub(missed) >= s.opt.Grace {
					s.mu.Unlock()
					s.killCore()
					continue
				}
			} else {
				s.missed = time.Time{}
			}
			s.mu.Unlock()
		}
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
