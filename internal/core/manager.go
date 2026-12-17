package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"proxy-box/internal/configstore"
)

const readyTimeout = 5 * time.Second

var (
	ErrAlreadyRunning     = errors.New("core already running")
	ErrNotRunning         = errors.New("core is not running")
	ErrTunServiceNotReady = errors.New("tun service is not ready")

	controllerHTTP = &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			Proxy: nil,
			DialContext: (&net.Dialer{
				Timeout:   2 * time.Second,
				KeepAlive: -1,
			}).DialContext,
			DisableKeepAlives: true,
		},
	}
)

type phase int

const (
	phaseStopped phase = iota
	phaseStarting
	phaseRunning
)

// Status is the last known state of the managed mihomo process.
type Status struct {
	Running    bool
	PID        int
	Ports      Ports
	Version    string
	Mode       string
	ConfigPath string
	BinaryPath string
}

// Manager owns config.yaml, the mihomo process, and its kill-on-close job.
type Manager struct {
	dir         string
	configMu    sync.Mutex // serializes mode switches, reloads, and the start of a new generation
	mu          sync.Mutex
	phase       phase
	generation  int
	run         *running
	params      ConfigParams
	providers   []ProviderSpec
	ports       Ports
	version     string
	configPath  string
	binaryPath  string
	onExit      func()
	tun         TunController
	viaTun      bool
	cancelWatch context.CancelFunc
}

// TunController starts and stops mihomo when TUN needs a privileged helper.
type TunController interface {
	Start(ctx context.Context, binaryPath, coreDir string, ownerPID int) error
	Stop(ctx context.Context) error
	Running(ctx context.Context) (bool, error)
}

// SetTunController installs the privileged helper used when TUN is enabled.
func (m *Manager) SetTunController(t TunController) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.tun = t
	m.mu.Unlock()
}

// NewManager prepares a manager for coreDir. The directory is created on Start.
func NewManager(coreDir string) *Manager {
	abs, err := filepath.Abs(coreDir)
	if err != nil {
		abs = coreDir
	}
	return &Manager{dir: abs}
}

// Start renders the config, launches mihomo hidden, and waits until /version answers.
// The returned ports are the ones actually bound. A second Start fails until Stop.
func (m *Manager) Start(ctx context.Context, binaryPath string, params ConfigParams, providers []ProviderSpec) (st Status, err error) {
	m.configMu.Lock()
	m.mu.Lock()
	if m.phase != phaseStopped {
		m.mu.Unlock()
		m.configMu.Unlock()
		return Status{}, ErrAlreadyRunning
	}
	gen := m.generation + 1
	m.generation = gen
	m.phase = phaseStarting
	m.mu.Unlock()
	m.configMu.Unlock()

	defer func() {
		if err == nil {
			return
		}
		m.mu.Lock()
		same := m.generation == gen
		var run *running
		var tun TunController
		via := false
		if same {
			run = m.run
			via = m.viaTun
			tun = m.tun
			m.run = nil
			m.viaTun = false
			m.phase = phaseStopped
		}
		m.mu.Unlock()
		if same {
			cleanupRun(run)
			if via && tun != nil {
				_ = tun.Stop(context.Background())
			}
		}
	}()

	if _, statErr := os.Stat(binaryPath); statErr != nil {
		return Status{}, statErr
	}
	if !binaryHeaderOK(binaryPath) {
		return Status{}, ErrNoPE
	}
	binaryPath, err = filepath.Abs(binaryPath)
	if err != nil {
		return Status{}, err
	}
	ports, err := AllocatePorts(params)
	if err != nil {
		return Status{}, err
	}
	params.MixedPort = ports.Mixed
	params.ControllerPort = ports.Controller
	params.AIDedicatedPort = ports.AIDedicated
	params.SpeedTestPort = ports.SpeedTest
	params.Mode, err = normalizeMode(params.Mode, true)
	if err != nil {
		return Status{}, err
	}
	body, err := Render(params, providers)
	if err != nil {
		return Status{}, err
	}
	if err = os.MkdirAll(m.dir, 0755); err != nil {
		return Status{}, err
	}
	configPath := filepath.Join(m.dir, ConfigFileName)
	initial := body
	providerKey := configstore.ProviderSecretKey()
	if providerKey != "" {
		// Start only the authenticated loopback controller. No proxy listener
		// should accept traffic before the encrypted providers are loaded.
		initial = protectedBootstrapConfig(ports.Controller, params.Secret)
	}
	if err = writeFileAtomic(configPath, []byte(initial)); err != nil {
		return Status{}, err
	}
	logPath := ""
	if LogFileName != "" {
		logPath = filepath.Join(m.dir, LogFileName)
	}
	var child *running
	var helper TunController
	if params.TunEnabled && !tunCapsReady(binaryPath) {
		m.mu.Lock()
		tun := m.tun
		m.mu.Unlock()
		if tun == nil {
			return Status{}, ErrTunServiceNotReady
		}
		if err = tun.Start(ctx, binaryPath, m.dir, os.Getpid()); err != nil {
			if errors.Is(err, ErrTunServiceNotReady) {
				return Status{}, err
			}
			return Status{}, fmt.Errorf("%w: %v", ErrTunServiceNotReady, err)
		}
		helper = tun
	} else {
		child, err = startChild(binaryPath, m.dir, logPath, []string{"-d", m.dir})
		if err != nil {
			return Status{}, err
		}
	}
	m.mu.Lock()
	if m.generation != gen {
		m.mu.Unlock()
		cleanupRun(child)
		if helper != nil {
			_ = helper.Stop(context.Background())
		}
		return Status{}, ErrAlreadyRunning
	}
	m.viaTun = helper != nil
	m.run = child
	m.params = cloneRoutingParams(params)
	m.providers = cloneProviders(providers)
	m.ports = ports
	m.configPath = configPath
	m.binaryPath = binaryPath
	m.version = ""
	m.mu.Unlock()

	readyCtx := ctx
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		readyCtx, cancel = context.WithTimeout(ctx, readyTimeout)
		defer cancel()
	}
	ver, waitErr := waitReady(readyCtx, ports.Controller, params.Secret)
	if waitErr == nil && providerKey != "" {
		waitErr = putProtectedConfig(readyCtx, params, providers, providerKey)
		if waitErr == nil {
			// The local detector reads ports and routing mode from this file.
			waitErr = writeFileAtomic(configPath, []byte(body))
		}
	}
	if waitErr == nil && params.FixedPorts {
		waitErr = ports.waitListeners(readyCtx)
	}
	if waitErr != nil {
		return Status{}, fmt.Errorf("mihomo not ready: %w\n%s", waitErr, logTail(logPath))
	}
	m.mu.Lock()
	if m.generation != gen || m.phase != phaseStarting {
		m.mu.Unlock()
		return Status{}, ErrAlreadyRunning
	}
	m.phase = phaseRunning
	m.version = ver
	st = m.snapshot()
	if child != nil {
		go m.watchDone(gen, child)
	} else {
		watchCtx, cancel := context.WithCancel(context.Background())
		m.cancelWatch = cancel
		go m.watchTun(watchCtx, gen, helper, ports.Controller, params.Secret)
	}
	m.mu.Unlock()
	return st, nil
}

// SetExitHook runs once when the child for the current generation exits by itself.
// Stop does not run it. A nil hook clears the previous one.
func (m *Manager) SetExitHook(fn func()) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.onExit = fn
	m.mu.Unlock()
}

// watchDone releases this generation's run after its child exits on its own.
func (m *Manager) watchDone(gen int, r *running) {
	if r == nil || r.done == nil {
		return
	}
	<-r.done
	m.exited(gen, r)
}

// An explicit negative status is authoritative. If IPC is unavailable,
// check the controller too before treating a transient failure as an exit.
func (m *Manager) watchTun(ctx context.Context, gen int, helper TunController, port int, secret string) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/version", port)
	misses := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		probe, cancel := context.WithTimeout(ctx, time.Second)
		running, err := helper.Running(probe)
		cancel()
		if err != nil {
			if _, err = fetchVersion(ctx, endpoint, secret); err == nil {
				misses = 0
				continue
			}
			misses++
			if misses < 3 {
				continue
			}
		} else if running {
			misses = 0
			continue
		}
		m.exited(gen, nil)
		return
	}
}

func (m *Manager) exited(gen int, r *running) {
	m.mu.Lock()
	if m.generation != gen || m.run != r || m.phase != phaseRunning {
		m.mu.Unlock()
		return
	}
	m.clearWatchLocked()
	m.run = nil
	m.phase = phaseStopped
	m.generation++
	hook := m.onExit
	m.mu.Unlock()
	cleanupRun(r)
	if hook != nil {
		hook()
	}
}

func (m *Manager) clearWatchLocked() {
	if m.cancelWatch != nil {
		m.cancelWatch()
		m.cancelWatch = nil
	}
	m.viaTun = false
}

// Stop kills the child and closes the job. It is safe to call more than once.
func (m *Manager) Stop() error {
	m.mu.Lock()
	run := m.run
	via := m.viaTun
	tun := m.tun
	m.run = nil
	m.clearWatchLocked()
	m.phase = phaseStopped
	m.generation++
	m.mu.Unlock()
	cleanupRun(run)
	if via && tun != nil {
		return tun.Stop(context.Background())
	}
	return nil
}

// Reload stores the keyless configuration and applies it by path or private payload.
func (m *Manager) Reload(ctx context.Context, params ConfigParams, providers []ProviderSpec) error {
	m.configMu.Lock()
	defer m.configMu.Unlock()
	return m.reload(ctx, params, providers)
}

// Caller holds configMu so a mode switch cannot race protection going live.
func (m *Manager) reload(ctx context.Context, params ConfigParams, providers []ProviderSpec) error {
	m.mu.Lock()
	if m.phase != phaseRunning || (m.run == nil && !m.viaTun) {
		m.mu.Unlock()
		return ErrNotRunning
	}
	params.MixedPort = m.ports.Mixed
	params.ControllerPort = m.ports.Controller
	params.AIDedicatedPort = m.ports.AIDedicated
	params.SpeedTestPort = m.ports.SpeedTest
	current := m.params
	if strings.TrimSpace(params.Mode) == "" {
		params.Mode = current.Mode
	}
	if params.Secret == "" {
		params.Secret = m.params.Secret
	}
	port := m.ports.Controller
	path := m.configPath
	m.mu.Unlock()

	mode, err := normalizeMode(params.Mode, true)
	if err != nil {
		return err
	}
	params.Mode = mode
	// Enter Rule before adding protection; remove protection in Rule before
	// leaving it. A combined reload must not bypass the same mode checks.
	if (mode != ModeRule && current.HasProxyOnlyRoutes()) ||
		(current.Mode != "" && current.Mode != ModeRule && params.HasProxyOnlyRoutes()) {
		return ErrProxyOnlyRequiresRule
	}
	body, err := Render(params, providers)
	if err != nil {
		return err
	}
	previous, err := os.ReadFile(path)
	missing := os.IsNotExist(err)
	if err != nil && !missing {
		return err
	}
	if err := writeFileAtomic(path, []byte(body)); err != nil {
		return err
	}
	if key := configstore.ProviderSecretKey(); key != "" {
		err = putProtectedConfig(ctx, params, providers, key)
	} else {
		err = putConfigPath(ctx, port, params.Secret, path)
	}
	if err != nil {
		if missing {
			return errors.Join(err, os.Remove(path))
		}
		return errors.Join(err, writeFileAtomic(path, previous))
	}
	m.mu.Lock()
	if m.phase == phaseRunning {
		m.params = cloneRoutingParams(params)
		m.providers = cloneProviders(providers)
	}
	m.mu.Unlock()
	return nil
}

// SwitchMode hot-switches rule, global, or direct and writes the same mode into config.yaml.
func (m *Manager) SwitchMode(ctx context.Context, mode string) error {
	mode, err := normalizeMode(mode, false)
	if err != nil {
		return err
	}
	m.configMu.Lock()
	defer m.configMu.Unlock()
	m.mu.Lock()
	if m.phase != phaseRunning || (m.run == nil && !m.viaTun) {
		m.mu.Unlock()
		return ErrNotRunning
	}
	params := m.params
	providers := cloneProviders(m.providers)
	port := m.ports.Controller
	path := m.configPath
	secret := m.params.Secret
	m.mu.Unlock()

	if mode != ModeRule && params.HasProxyOnlyRoutes() {
		return ErrProxyOnlyRequiresRule
	}
	// The dedicated listener switches between custom rules and a fixed proxy.
	reload := (len(params.AppRoutes) > 0 || len(params.SiteRoutes) > 0) && (mode == ModeRule) != (params.Mode == ModeRule)
	params.Mode = mode
	if reload {
		return m.reload(ctx, params, providers)
	}
	body, err := Render(params, providers)
	if err != nil {
		return err
	}
	if err := patchMode(ctx, port, secret, mode); err != nil {
		return err
	}
	// The controller already switched, even if persisting the file fails.
	m.mu.Lock()
	if m.phase == phaseRunning {
		m.params.Mode = mode
	}
	m.mu.Unlock()
	return writeFileAtomic(path, []byte(body))
}

// Status returns the latest snapshot. It does not call the controller.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshot()
}

func (m *Manager) snapshot() Status {
	st := Status{
		Running:    m.phase == phaseRunning,
		Ports:      m.ports,
		Version:    m.version,
		Mode:       m.params.Mode,
		ConfigPath: m.configPath,
		BinaryPath: m.binaryPath,
	}
	if st.Running && m.run != nil && m.run.cmd != nil && m.run.cmd.Process != nil {
		st.PID = m.run.cmd.Process.Pid
	}
	return st
}

func cloneProviders(in []ProviderSpec) []ProviderSpec {
	if len(in) == 0 {
		return nil
	}
	out := make([]ProviderSpec, len(in))
	copy(out, in)
	return out
}

func cloneRoutingParams(p ConfigParams) ConfigParams {
	p.AppRoutes = slices.Clone(p.AppRoutes)
	p.SiteRoutes = slices.Clone(p.SiteRoutes)
	return p
}

func waitReady(ctx context.Context, port int, secret string) (string, error) {
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/version", port)
	var last error
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		ver, err := fetchVersion(ctx, endpoint, secret)
		if err == nil && ver != "" {
			return ver, nil
		}
		last = err
		select {
		case <-ctx.Done():
			if last != nil {
				return "", last
			}
			return "", ctx.Err()
		case <-ticker.C:
		}
	}
}

func fetchVersion(ctx context.Context, endpoint, secret string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	body, status, err := controllerDo(cctx, http.MethodGet, endpoint, secret, nil)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("version http %d", status)
	}
	var resp struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", err
	}
	if resp.Version == "" {
		return "", fmt.Errorf("empty version")
	}
	return resp.Version, nil
}

func putProtectedConfig(ctx context.Context, params ConfigParams, providers []ProviderSpec, key string) error {
	if params.Secret == "" {
		return errors.New("加密订阅需要本机控制接口认证")
	}
	body, err := renderConfig(params, providers, key)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(map[string]string{"payload": body})
	if err != nil {
		return err
	}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/configs?force=true", params.ControllerPort)
	_, status, err := controllerDo(ctx, http.MethodPut, endpoint, params.Secret, payload)
	if err != nil {
		return err
	}
	// The controller's parse error can echo confidential YAML.
	if status < 200 || status >= 300 {
		return fmt.Errorf("内核未接受加密订阅配置 (HTTP %d)", status)
	}
	return nil
}

func putConfigPath(ctx context.Context, port int, secret, configPath string) error {
	payload, err := json.Marshal(map[string]string{"path": filepath.ToSlash(configPath)})
	if err != nil {
		return err
	}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/configs?force=true", port)
	body, status, err := controllerDo(ctx, http.MethodPut, endpoint, secret, payload)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("reload http %d: %s", status, bytes.TrimSpace(body))
	}
	return nil
}

func patchMode(ctx context.Context, port int, secret, mode string) error {
	payload, err := json.Marshal(map[string]string{"mode": mode})
	if err != nil {
		return err
	}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/configs", port)
	body, status, err := controllerDo(ctx, http.MethodPatch, endpoint, secret, payload)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("switch mode http %d: %s", status, bytes.TrimSpace(body))
	}
	return nil
}

func controllerDo(ctx context.Context, method, endpoint, secret string, payload []byte) ([]byte, int, error) {
	var r io.Reader
	if payload != nil {
		r = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, r)
	if err != nil {
		return nil, 0, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	resp, err := controllerHTTP.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return data, resp.StatusCode, err
}

func logTail(path string) string {
	if path == "" {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if len(b) > 4000 {
		b = b[len(b)-4000:]
	}
	return string(b)
}
